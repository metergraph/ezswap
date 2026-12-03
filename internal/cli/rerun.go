package cli

// rerun runs the developer's own agent again, once per model, through the
// recorder, and lines the passes up task by task. A step replay asks a model
// about recorded turns one at a time; a rerun lets each model take its own
// path, so it can say how many turns a task took, what it cost and whether
// it ended in the same place.
//
// The agent's tools run for real on every pass. ezswap only swaps the model
// name in each request and keeps a copy.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/metergraph/ezswap/internal/adapters"
	"github.com/metergraph/ezswap/internal/mapview"
	"github.com/metergraph/ezswap/internal/pricing"
	"github.com/metergraph/ezswap/internal/record"
	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/page"
	"github.com/metergraph/ezswap/internal/report/term"
	"github.com/metergraph/ezswap/internal/rerunview"
	"github.com/metergraph/ezswap/internal/types"
)

var slugPattern = regexp.MustCompile(`[^a-z0-9.]+`)

func slug(text string) string {
	return strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(text), "-"), "-")
}

// rerunPass is one run of the command through the recorder.
type rerunPass struct {
	arm report.TrajArm
	// The model every call is sent to, as the upstream names it, or "" for
	// the app's own; and that model as the user named it.
	model, shown string
	dir          string
}

// rerunRefuses is options of the replaying commands that a rerun has no use
// for. It runs the agent: there is nothing to sample, price or cap.
var rerunRefuses = []string{
	"budget", "endpoint", "floor-endpoint", "api-key-env", "sample", "track", "temperature", "max-tokens",
	"reasoning-effort", "monthly-calls", "labels", "allow-no-search", "allow-unpriced", "no-price-lookup",
	"adapter", "concurrency", "per-part", "only", "name", "part-key", "ignore", "fresh", "map",
}

// sameModel says two names are one model: equal, or one is the other
// without its creator, as a provider's own API reports it.
func sameModel(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	bare := func(name string) string { return name[strings.LastIndex(name, "/")+1:] }
	return a == b || (bare(a) == bare(b) && (!strings.Contains(a, "/") || !strings.Contains(b, "/")))
}

// commonModel is the model most of a recording's calls ran on, or "".
func commonModel(calls []types.CapturedCall) string {
	count, best := map[string]int{}, ""
	for _, call := range calls {
		if call.Model == nil || *call.Model == "" {
			continue
		}
		count[*call.Model]++
		if count[*call.Model] > count[best] {
			best = *call.Model
		}
	}
	return best
}

// shellCommand is one line of command as the platform's shell runs it.
func shellCommand(line string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd", "/C", line}
	}
	return []string{"sh", "-c", line}
}

// directProviders are upstreams that serve one creator's models under bare
// names. A gateway takes the catalog's creator/model names as they are.
var directProviders = map[string]string{
	"api.openai.com":    "openai/",
	"api.anthropic.com": "anthropic/",
}

// upstreamModel is a model as the upstream names it. A provider's own API
// takes "gpt-5-mini", not "openai/gpt-5-mini", and cannot serve another
// creator's model: that is refused here, before a pass is spent finding out.
func upstreamModel(upstream, model string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(upstream))
	if err != nil {
		return model, nil
	}
	prefix, direct := directProviders[strings.ToLower(u.Hostname())]
	if !direct {
		return model, nil
	}
	creator, bare, named := strings.Cut(model, "/")
	switch {
	case !named:
		return model, nil
	case strings.EqualFold(creator+"/", prefix):
		return bare, nil
	}
	return "", usagef(u.Hostname() + " does not serve " + model + ". Send the agent's calls through a gateway that does, with --upstream.")
}

func (s *session) rerun(command []string) (outcome, error) {
	if err := s.rerunSettings(); err != nil {
		return outcome{}, err
	}
	shell := false
	// An option rerun cannot honour is refused, never ignored: a --budget
	// that capped nothing would be worse than none. A settings file may
	// hold these for the other commands.
	for _, name := range rerunRefuses {
		if s.given(name) && !s.configured(name) {
			why := "is not for rerun."
			if name == "budget" {
				why = "is not for rerun: a rerun spends what your agent spends, and ezswap cannot cap it."
			}
			return outcome{}, usagef("--" + name + " " + why)
		}
	}
	if len(command) > 0 {
		// A command on the command line is the developer's own.
		delete(s.fromSettings, "command")
	}
	if text, given := s.v.str("command"); len(command) == 0 && given && strings.TrimSpace(text) != "" {
		// A command from the settings file, or typed into the guided
		// workflow, is one line: the shell splits it.
		command, shell = shellCommand(text), true
	}
	if len(command) == 0 {
		return outcome{}, usagef("rerun needs the command that runs your agent, after --. For example: ezswap rerun --models openai/gpt-5-mini -- python agent.py")
	}
	modelText, _ := s.v.str("models")
	models := commaList([]string{modelText})
	if len(models) == 0 {
		return outcome{}, usagef("rerun needs --models: the models to run the agent on.")
	}
	upstream, given := s.v.str("upstream")
	if !given {
		upstream = defaultUpstream
	}
	portText, portGiven := s.v.str("port")
	port, err := intOption(portText, portGiven, "port", 0, 65535, defaultRecordPort)
	if err != nil {
		return outcome{}, err
	}
	out, given := s.v.str("out")
	if !given {
		out = "ezswap-out"
	}
	// Relative to the folder ezswap was run in.
	if !filepath.IsAbs(out) {
		out = filepath.Join(s.io.Cwd, out)
	}
	if err := record.Validate(record.Options{Upstream: upstream, Port: port}); err != nil {
		return outcome{}, &cliError{ExitError, "rerun_failed", sentence(err.Error())}
	}
	baseline, named := s.v.str("baseline")
	if !named {
		baseline = filepath.Join(out, "traces.jsonl")
	} else if !filepath.IsAbs(baseline) {
		baseline = filepath.Join(s.io.Cwd, baseline)
	}
	root := filepath.Join(out, "rerun")
	haveBaseline := false
	if info, err := os.Stat(baseline); err == nil && info.Size() > 0 {
		haveBaseline = true
	} else if named {
		return outcome{}, usagef("Could not read " + s.shownPath(baseline) + ".")
	}
	// A recording that cannot be read is found before anything is spent.
	var recorded []types.CapturedCall
	if haveBaseline {
		calls, err := adapters.ReadTraces(baseline, adapters.ReadTracesOptions{})
		if err != nil {
			return outcome{}, &cliError{ExitError, "rerun_failed", "Could not read " + s.shownPath(baseline) + ": " + sentence(err.Error())}
		}
		if len(calls) == 0 {
			return outcome{}, &cliError{ExitError, "rerun_failed", s.shownPath(baseline) + " holds no model call that could be read, so there is nothing to compare a rerun with."}
		}
		recorded = calls
	}
	// The baseline model, when one is named: the model the others are read
	// against. Its passes are sent to it whatever model the agent asks for,
	// and a recording made on another model is not the baseline's.
	baselineModel, _ := s.v.str("baseline-model")
	baselineModel = strings.TrimSpace(baselineModel)
	sentBaseline, otherRecording := "", ""
	if baselineModel != "" {
		if sentBaseline, err = upstreamModel(upstream, baselineModel); err != nil {
			return outcome{}, err
		}
		for _, model := range models {
			if sameModel(model, baselineModel) {
				return outcome{}, usagef(model + " is the baseline. Take it out of the candidates: the baseline is run a second time already.")
			}
		}
		if on := commonModel(recorded); haveBaseline && on != "" && !sameModel(on, baselineModel) {
			if named {
				return outcome{}, usagef(s.shownPath(baseline) + " was recorded on " + on + ", not on the baseline " + baselineModel + ".")
			}
			haveBaseline, recorded, otherRecording = false, nil, on
		}
	}
	baselineArm := func(id string) rerunPass {
		p := rerunPass{arm: report.TrajArm{ID: id, Label: id, Again: id == "again"}, dir: filepath.Join(root, id)}
		if baselineModel != "" {
			short := baselineModel[strings.LastIndex(baselineModel, "/")+1:]
			p.arm.Model, p.arm.Label, p.model, p.shown = baselineModel, short, sentBaseline, baselineModel
			if p.arm.Again {
				p.arm.Label = short + " again"
			}
		}
		return p
	}
	var passes []rerunPass
	if !haveBaseline {
		// Nothing recorded on the baseline yet: the first pass is the recording.
		passes = append(passes, baselineArm("recorded"))
	}
	if !s.v.bool("no-noise-floor") {
		passes = append(passes, baselineArm("again"))
	}
	for i, model := range models {
		short := model[strings.LastIndex(model, "/")+1:]
		sent, err := upstreamModel(upstream, model)
		if err != nil {
			return outcome{}, err
		}
		// The arm's id is in the folder's name: two models can share a slug.
		id := fmt.Sprintf("t%d", i+1)
		passes = append(passes, rerunPass{
			arm:   report.TrajArm{ID: id, Label: short, Model: model},
			model: sent, shown: model, dir: filepath.Join(root, id+"-"+slug(model)),
		})
	}

	judgeKey := ""
	if s.v.bool("judge") {
		// Asked for before anything runs: a missing key should not cost a rerun.
		if judgeKey, err = s.judgeKey("rerun"); err != nil {
			return outcome{}, err
		}
	}

	shownCommand := strings.Join(command, " ")
	if shell {
		shownCommand = command[len(command)-1]
	}
	source := func(name string) string {
		if file := s.fromSettings[name]; file != "" {
			return "  (from " + file + ")"
		}
		return ""
	}
	// What is about to run is always shown before the question. With --json,
	// stdout is for the result, so it goes to stderr.
	tell := s.say
	if s.asJSON {
		tell = func(text string) { fmt.Fprintln(s.io.Stderr, text) }
	}
	tell(fmt.Sprintf("Run the agent %s, through the recorder:", plural(len(passes), "more time")))
	if otherRecording != "" {
		tell("The recording here is on " + term.CleanLine(otherRecording) + ", not the baseline, so the baseline is recorded first.")
	}
	for _, p := range passes {
		name := term.CleanLine(p.shown)
		if name == "" {
			name = "its own model"
		}
		switch {
		case baselineModel == "":
		case p.arm.ID == "recorded":
			name += "  (the baseline)"
		case p.arm.Again:
			name += "  (the baseline, a second time)"
		}
		tell("  " + name)
	}
	tell("")
	tell("This command runs each time:" + source("command"))
	tell("  " + term.CleanLine(shownCommand))
	// The upstream receives the agent's API key: always say where that is.
	tell("Its model calls, with their API key, go to:" + source("upstream"))
	tell("  " + term.CleanLine(upstreamHost(upstream)))
	tell("")
	tell("Each pass spends what your agent spends, and its tools run for real.")
	// A command or an upstream that came from a settings file was not typed
	// by the person running this: --yes does not stand in for reading it.
	fromFile := len(s.fromSettings) > 0
	if fromFile || !s.v.bool("yes") {
		if !s.io.StdinTTY {
			if fromFile {
				return outcome{}, &cliError{ExitRefused, "confirmation_required", "Refusing to run a command or use an upstream from a settings file without a confirmation. Without a terminal, pass the command after -- and the upstream with --upstream."}
			}
			return outcome{}, &cliError{ExitRefused, "confirmation_required", "Refusing to run the agent without a confirmation. Pass --yes to run without a terminal."}
		}
		yes, err := s.ask("Run it? [y/N] ")
		if err != nil {
			return outcome{}, err
		}
		if !yes {
			return outcome{}, &cliError{ExitRefused, "not_confirmed", "Nothing was run."}
		}
	}

	ctx := s.io.Signal
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	// Read the thresholds before anything is spent: a bad one stops here.
	if _, err := s.thresholds(&report.Trajectories{}); err != nil {
		return outcome{}, err
	}
	// How many calls a pass is expected to make, for its progress bar: the
	// recording's count, or the first pass's when there is no recording.
	expect := len(recorded)
	for _, p := range passes {
		made, err := s.rerunPassOnce(ctx, p, command, upstream, port, expect)
		if err != nil {
			return outcome{}, err
		}
		if expect == 0 {
			expect = made
		}
	}

	prices, _ := pricing.LoadPricing(pricing.LoadPricingOptions{Now: s.io.Now})
	price := func(model string, usage *types.Usage) *float64 {
		if prices == nil || usage == nil || usage.InputTokens == nil || usage.OutputTokens == nil {
			return nil
		}
		return prices.Price(types.PriceQuery{Model: model, InputTokens: *usage.InputTokens, OutputTokens: *usage.OutputTokens, CachedInputTokens: usage.CachedInputTokens})
	}
	read := func(file string) ([]types.CapturedCall, error) {
		calls, err := adapters.ReadTraces(file, adapters.ReadTracesOptions{})
		if err != nil {
			return nil, &cliError{ExitError, "rerun_failed", "Could not read " + s.shownPath(file) + ": " + sentence(err.Error())}
		}
		return calls, nil
	}
	var all []report.ArmCalls
	if haveBaseline {
		all = append(all, report.ArmCalls{Arm: report.TrajArm{ID: "recorded", Label: "recorded"}, Calls: recorded})
	}
	for _, p := range passes {
		calls, err := read(filepath.Join(p.dir, "traces.jsonl"))
		if err != nil {
			return outcome{}, err
		}
		all = append(all, report.ArmCalls{Arm: p.arm, Calls: calls})
	}
	// The recording names its model in its calls; so does the pass on it.
	for i := range all {
		if all[i].Arm.Model == "" {
			for _, call := range all[i].Calls {
				if call.Model != nil {
					all[i].Arm.Model = *call.Model
					break
				}
			}
			short := all[i].Arm.Model[strings.LastIndex(all[i].Arm.Model, "/")+1:]
			if all[i].Arm.Again {
				all[i].Arm.Label = short + " again"
			} else if short != "" {
				all[i].Arm.Label = short
			}
		}
	}
	t := report.BuildTrajectories(all, commaList(s.v.list("effects")), price)
	now := time.Now
	if s.io.Now != nil {
		now = s.io.Now
	}
	t.CreatedAt, t.Tool = now().UTC().Format(time.RFC3339), "ezswap "+Version
	if _, err := s.thresholds(t); err != nil {
		return outcome{}, err
	}
	if judgeKey != "" {
		s.judgeRerun(ctx, t, judgeKey)
	}
	runPath := filepath.Join(out, "rerun.json")
	htmlPath, err := s.writeRerun(runPath, t)
	if err != nil {
		return outcome{}, err
	}
	s.say("")
	s.say(explainRerun(t, s.display().ascii))
	s.say("")
	s.say("Wrote " + s.shownPath(runPath))
	if htmlPath != "" {
		s.say("Wrote " + s.shownPath(htmlPath) + ". Open it in a browser. " + page.Warning)
	}
	if code, err := s.exploreRerun(t, htmlPath); err != nil || code != ExitOK {
		return outcome{code, object{{"command", "rerun"}, {"file", runPath}}}, err
	}
	return outcome{ExitOK, object{{"command", "rerun"}, {"file", runPath}}}, nil
}

// exploreRerun opens the interactive view of a rerun on a terminal.
func (s *session) exploreRerun(t *report.Trajectories, htmlPath string) (int, error) {
	if s.asJSON || !s.interactive() {
		return ExitOK, nil
	}
	d := s.display()
	columns, rows := s.io.Columns, s.io.Rows
	if columns <= 0 {
		columns = 100
	}
	if rows <= 0 {
		rows = 30
	}
	data := &rerunview.Data{Rerun: t, HTMLPath: htmlPath, ASCII: d.ascii, Step: s.step}
	// c edits the settings file. The share counted as close is read again
	// afterwards, so its marks and sentences change in place.
	if !s.v.bool("no-config") {
		data.ConfigPath = filepath.Join(s.io.Cwd, ConfigFile)
		if path, named := s.v.str("config"); named {
			data.ConfigPath = path
		}
		data.Reload = func() string {
			shown := s.shownPath(data.ConfigPath)
			set, err := s.thresholds(t)
			switch {
			case err != nil:
				return shown + ": a threshold is not a percentage from 0 to 100. Nothing changed."
			case set == "":
				return "Read " + shown + ". It sets no threshold."
			}
			return "Read " + shown + ": " + set + ". Other settings apply next rerun."
		}
	}
	options := rerunview.RunOptions{
		Input: s.io.Stdin, Output: s.io.Stdout, Env: s.environ(), Profile: d.profile,
		Columns: columns, Rows: rows, Signals: true,
	}
	if htmlPath == "" {
		// No page was written beside the result: o writes a fresh one into
		// a new private folder, as the map explorer does, never into the
		// result's folder.
		data.HTMLPath = "rerun.html" // shown only
		options.Open = func(string) error {
			text, err := page.RerunPage(t)
			if err != nil {
				return err
			}
			fresh, err := privateFile("rerun.html", text)
			if err != nil {
				return err
			}
			return mapview.OpenInBrowser(fresh)
		}
	}
	_, err := rerunview.Run(context.Background(), data, options)
	return ExitOK, err
}

// rerunSettings merges the settings file into the options and notes which
// of the settings that run code or receive credentials came from it.
func (s *session) rerunSettings() error {
	taken, shown, err := s.applyConfig("rerun")
	if err != nil {
		return err
	}
	// The command line's entry point reads the file before a command runs:
	// what it took counts too.
	if shown == "" {
		shown = s.configPath
	}
	for _, name := range append(append([]string{}, s.fromConfig...), taken...) {
		if s.fileSet == nil {
			s.fileSet = map[string]bool{}
		}
		s.fileSet[name] = true
		if name == "command" || name == "upstream" {
			if s.fromSettings == nil {
				s.fromSettings = map[string]string{}
			}
			s.fromSettings[name] = shown
		}
	}
	return nil
}

// upstreamHost is an upstream as shown: its scheme and host, never a path
// or query, which may hold a credential.
func upstreamHost(upstream string) string {
	u, err := url.Parse(strings.TrimSpace(upstream))
	if err != nil || u.Host == "" {
		return "(not a URL)"
	}
	return u.Scheme + "://" + u.Host
}

// percentSetting is a percentage option such as --close-percent: from the
// command line, or from the rerun settings of the settings file here.
func (s *session) percentSetting(name string) (float64, bool, error) {
	text, given := s.v.str(name)
	if !given || s.fileSet[name] {
		// Not a flag: read the file as it is now. A value the file set
		// when the command started may have been edited since.
		fresh := s.v.clone()
		delete(fresh.strings, name)
		peek := s.quiet(fresh)
		peek.io.Cwd = s.io.Cwd
		_, _, _ = peek.applyConfig("rerun")
		text, given = peek.v.str(name)
	}
	if !given {
		return 0, false, nil
	}
	n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(text), "%"), 64)
	if err != nil || n < 0 || n > 100 {
		return 0, false, usagef("--" + name + " is a percentage from 0 to 100, such as 25.")
	}
	return n, true, nil
}

// thresholds reads --close-percent and --min-saving-percent into a rerun
// and works its verdicts out again. It returns what it set, for a message.
func (s *session) thresholds(t *report.Trajectories) (string, error) {
	closeShare, closeGiven, err := s.percentSetting("close-percent")
	if err != nil {
		return "", err
	}
	saving, savingGiven, err := s.percentSetting("min-saving-percent")
	if err != nil {
		return "", err
	}
	var set []string
	if closeGiven {
		t.ClosePercent = &closeShare
		set = append(set, "close-percent "+strconv.FormatFloat(closeShare, 'f', -1, 64))
	}
	if savingGiven {
		t.MinSavingPercent = &saving
		set = append(set, "min-saving-percent "+strconv.FormatFloat(saving, 'f', -1, 64))
	}
	if len(set) > 0 {
		report.Derive(t)
	}
	return strings.Join(set, ", "), nil
}

// rerunPassOnce starts the recorder, runs the command once and stops it.
// On a terminal it draws the pass as it goes: a bar that fills as the calls
// come in, against the expect calls a pass should make (0: not known).
func (s *session) rerunPassOnce(ctx context.Context, p rerunPass, command []string, upstream string, port int, expect int) (int, error) {
	name := p.shown
	if name == "" {
		name = "the agent's own model"
	}
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return 0, &cliError{ExitError, "rerun_failed", "Could not create " + s.shownPath(p.dir) + "."}
	}
	// Each pass starts from an empty file: an earlier rerun's calls are not
	// this one's.
	_ = os.Remove(filepath.Join(p.dir, "traces.jsonl"))
	live, stop := context.WithCancel(ctx)
	defer stop()
	ready := make(chan string, 1)
	var calls atomic.Int64
	done := make(chan error, 1)
	go func() {
		_, err := record.Run(live, record.Options{
			Upstream: upstream, Port: port, OutDir: p.dir, Model: p.model,
			Ready:  func(address string) { ready <- address },
			Events: func(e record.Event) { calls.Add(1) },
		})
		done <- err
	}()
	var address string
	select {
	case address = <-ready:
	case err := <-done:
		if err == nil {
			err = context.Canceled
		}
		return 0, &cliError{ExitError, "rerun_failed", "The recorder did not start: " + sentence(err.Error())}
	}
	started := time.Now()
	label := term.CleanLine(name)
	line := func(finished bool) string {
		made := int(calls.Load())
		bar := ""
		if expect > 0 && s.io.StderrTTY && !s.asJSON {
			filled := min(made, expect-1)
			if finished {
				filled = expect
			}
			bar = progressBar(filled, expect, 20, s.display().ascii) + "  "
		}
		return fmt.Sprintf("  %-34s %s%s in %s", label, bar, plural(made, "call"), time.Since(started).Round(time.Second))
	}
	drawn := make(chan struct{})
	if s.io.StderrTTY && !s.asJSON {
		go func() {
			defer close(drawn)
			tick := time.NewTicker(150 * time.Millisecond)
			defer tick.Stop()
			for {
				fmt.Fprint(s.io.Stderr, "\r"+line(false)+"\x1b[K")
				select {
				case <-live.Done():
					fmt.Fprint(s.io.Stderr, "\r\x1b[K")
					return
				case <-tick.C:
				}
			}
		}()
	} else {
		close(drawn)
	}
	cmd := exec.CommandContext(live, command[0], command[1:]...)
	cmd.Dir = s.io.Cwd
	cmd.Env = append(os.Environ(), "EZSWAP_MODEL="+p.model, "EZSWAP_BASE_URL=http://"+address+"/v1")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	// A stop reaches the agent and whatever it started, and does not wait
	// for a survivor to close the output it inherited.
	ownProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()
	stop()
	recordErr := <-done
	<-drawn
	if runErr != nil {
		tail := strings.Split(strings.TrimSpace(output.String()), "\n")
		if len(tail) > 6 {
			tail = tail[len(tail)-6:]
		}
		return 0, &cliError{ExitError, "rerun_failed", "The agent's command failed on " + name + ": " + sentence(runErr.Error()) + "\n" + strings.Join(tail, "\n")}
	}
	// A recorder that failed, say on a full disk, leaves a recording that
	// stops part way: the pass is not one to compare.
	if recordErr != nil && !errors.Is(recordErr, context.Canceled) {
		return 0, &cliError{ExitError, "rerun_failed", "The recorder failed on " + name + ": " + sentence(recordErr.Error())}
	}
	s.say(line(true))
	return int(calls.Load()), nil
}

// progressBar is done of total as a bar width cells wide.
func progressBar(done, total, width int, ascii bool) string {
	full, empty := "█", "░"
	if ascii {
		full, empty = "#", "-"
	}
	filled := 0
	if total > 0 {
		filled = max(0, min(width, done*width/total))
	}
	return strings.Repeat(full, filled) + strings.Repeat(empty, width-filled)
}

// explainRerun is the rerun as a table: one row per pass.
func explainRerun(t *report.Trajectories, ascii bool) string {
	tasks := len(t.Tasks)
	rows := [][]string{{"", "SAME END STATE", "TURNS", "TOKENS", "COST", "TIME"}}
	for _, s := range t.Summary {
		same := fmt.Sprintf("%d of %d", s.Same, tasks)
		if s.Arm.Baseline {
			same = ""
		}
		cost := ""
		if s.CostUSD != nil {
			cost = usd(*s.CostUSD)
		}
		// Labels come from model names in trace files: cleaned before they
		// reach the terminal.
		name := term.CleanLine(s.Arm.Label)
		if s.Arm.Baseline {
			name += " (recorded)"
		}
		rows = append(rows, []string{name, same, fmt.Sprintf("%.1f", s.Turns), fmt.Sprintf("%.0f", s.Tokens), cost, fmt.Sprintf("%.1fs", s.LatencyMs/1000)})
	}
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len([]rune(cell)))
		}
	}
	var lines []string
	head := "A task ends in the same state when the same tool calls were made."
	if len(t.EffectTools) > 0 {
		head = "A task ends in the same state when the same calls were made to: " + term.CleanLine(strings.Join(t.EffectTools, ", ")) + "."
	}
	lines = append(lines, fmt.Sprintf("%s, per task. %s", plural(tasks, "task"), head), "")
	for _, row := range rows {
		line := fmt.Sprintf("%-*s", widths[0], row[0])
		for i := 1; i < len(row); i++ {
			line += "  " + fmt.Sprintf("%*s", widths[i], row[i])
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	_ = ascii
	lines = append(lines, "")
	for _, s := range t.Summary {
		if s.Verdict != "" {
			lines = append(lines, term.CleanLine(s.Arm.Label)+": "+term.CleanLine(s.Verdict))
		}
	}
	return strings.Join(lines, "\n")
}

// readRerunFile reads a rerun file, or returns nil when the file is not one.
func readRerunFile(path string) *report.Trajectories {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var t report.Trajectories
	if json.Unmarshal(data, &t) != nil || t.Schema != report.TrajectorySchema {
		return nil
	}
	report.RerunVerdicts(&t)
	return &t
}

// reportRerun prints a rerun again, with --html writes its page, and on a
// terminal opens the view.
func (s *session) reportRerun(t *report.Trajectories, file string) (outcome, error) {
	// The share counted as close is read when the result is opened, so the
	// settings file can change it without another rerun.
	if _, err := s.thresholds(t); err != nil {
		return outcome{}, err
	}
	htmlPath := ""
	if !s.interactive() || s.asJSON {
		s.say(explainRerun(t, s.display().ascii))
	}
	// The page the rerun wrote beside its file, when it is still there.
	if beside := filepath.Join(filepath.Dir(file), "rerun.html"); exists(beside) {
		htmlPath = beside
	}
	if path, given := s.v.str("html"); given {
		htmlPath = path
		html, err := page.RerunPage(t)
		if err != nil {
			return outcome{}, err
		}
		if err := os.WriteFile(path, html, 0o600); err != nil {
			return outcome{}, &cliError{ExitError, "report_failed", "Could not write " + s.shownPath(path) + "."}
		}
		s.say("")
		s.say("Wrote " + s.shownPath(path) + ". Open it in a browser. " + page.Warning)
	}
	if code, err := s.exploreRerun(t, htmlPath); err != nil || code != ExitOK {
		return outcome{code, object{{"command", "report"}, {"file", file}}}, err
	}
	return outcome{ExitOK, object{{"command", "report"}, {"file", file}}}, nil
}
