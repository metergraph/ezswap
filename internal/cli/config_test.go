package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dir, text string) string {
	t.Helper()
	path := filepath.Join(dir, ConfigFile)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func inDir(dir string) func(*IO) { return func(o *IO) { o.Cwd = dir } }

func TestSettingsFileStandsInForFlags(t *testing.T) {
	file := writePartTraces(t, partSpec{name: "classify", count: 12})
	dir := t.TempDir()
	writeConfig(t, dir, "models:\n  - google/gemini-2.5-flash-lite\nper-part: 12\nbudget: 2.5\nsample: 7\n")
	out := cli(t, args("estimate", file, "--map"), inDir(dir), nil)
	if out.code != ExitOK {
		t.Fatalf("%d %s", out.code, out.stderr)
	}
	// sample is for run and estimate without --map: left for them, not refused.
	match(t, `Settings from \S*ezswap\.yaml: budget, models, per-part\.`, out.stdout)
	match(t, `12 cases per part`, out.stdout)
	match(t, `Budget \$2\.50`, out.stdout)

	// A flag wins over the file.
	flagged := cli(t, args("estimate", file, "--map", "--per-part", "10"), inDir(dir), nil)
	match(t, `Settings from \S*ezswap\.yaml: budget, models\.`, flagged.stdout)
	match(t, `10 cases per part`, flagged.stdout)

	// --no-config ignores it, so --models is needed again.
	if bare := cli(t, args("estimate", file, "--map", "--no-config"), inDir(dir), nil); bare.code != ExitUsage || strings.Contains(bare.stdout, "Settings from") {
		t.Errorf("--no-config: %d %s %s", bare.code, bare.stdout, bare.stderr)
	}
}

func TestSettingsFileByPathAndForMapRun(t *testing.T) {
	file := twoParts(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "elsewhere.yaml")
	os.WriteFile(path, []byte("models: google/gemini-2.5-flash-lite\nignore: [\"$.n\"]\nhtml: "+filepath.Join(dir, "page.html")+"\nout: "+filepath.Join(dir, "out")+"\n"), 0o644)
	out := cli(t, args("map", file, "--yes", "--config", path), inDir(t.TempDir()), nil)
	if out.code != ExitOK {
		t.Fatalf("%d %s", out.code, out.stderr)
	}
	match(t, `Settings from \S*elsewhere\.yaml: html, ignore, models, out\.`, out.stdout)
	match(t, `classify +within noise`, out.stdout)
	if _, err := os.Stat(filepath.Join(dir, "out", "run.json")); err != nil {
		t.Errorf("out from the file was not used: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "page.html")); err != nil {
		t.Errorf("html from the file was not used: %v", err)
	}
}

func TestSettingsFileRefusals(t *testing.T) {
	file := writePartTraces(t, partSpec{name: "classify", count: 12})
	for text, want := range map[string]string{
		"modles: x\n":         `"modles" is not a setting`,
		"yes: true\n":         `yes cannot be set in a settings file; confirm spending on the command line`,
		"json: true\n":        `json cannot be set`,
		"judge: please\n":     `judge takes true or false`,
		"per-part: [1, 2]\n":  `per-part takes a single value`,
		"models: [a, 3]\n":    `models takes a list of text`,
		"models: [unclosed\n": `is not valid YAML`,
		"fresh: true\n":       `record takes no settings file`,
	} {
		dir := t.TempDir()
		writeConfig(t, dir, text)
		out := cli(t, args("estimate", file, "--map", "--models", "google/gemini-2.5-flash-lite"), inDir(dir), nil)
		if out.code != ExitUsage || !strings.Contains(out.stderr, want) {
			t.Errorf("%q: %d, want %q in %s", text, out.code, want, out.stderr)
		}
	}
	// Other commands neither read the file nor take --config.
	dir := t.TempDir()
	writeConfig(t, dir, "modles: x\n")
	if out := cli(t, args("demo", "--map"), inDir(dir), nil); out.code != ExitOK {
		t.Errorf("demo read the file: %d %s", out.code, out.stderr)
	}
	if out := cli(t, args("demo", "--config", "x.yaml"), nil, nil); out.code != ExitUsage || !strings.Contains(out.stderr, "--config and --no-config are for estimate, map, run and rerun") {
		t.Errorf("demo --config: %d %s", out.code, out.stderr)
	}
	if out := cli(t, args("estimate", file, "--config", "missing.yaml"), inDir(dir), nil); out.code != ExitUsage || !strings.Contains(out.stderr, "Could not read") {
		t.Errorf("missing file: %d %s", out.code, out.stderr)
	}
}

// Every key a command takes from the file must be one its option check
// accepts, or a shared file would break the command it was not written for.
func TestSettingsKeysPassEachCommandsCheck(t *testing.T) {
	for _, c := range []struct {
		command string
		mapMode bool
	}{{"estimate", false}, {"estimate", true}, {"map", true}, {"run", false}} {
		for _, key := range configKeys(c.command, c.mapMode) {
			v := values{strings: map[string]string{}, lists: map[string][]string{}, bools: map[string]bool{}}
			switch options[key] {
			case boolOption:
				v.bools[key] = true
			case listOption:
				v.lists[key] = []string{"x"}
			default:
				v.strings[key] = "x"
			}
			if c.mapMode && c.command == "estimate" {
				v.bools["map"] = true
			}
			s := &session{v: v}
			if err := s.checkOptions(c.command, c.mapMode); err != nil {
				t.Errorf("%s (map %v) refuses %s from the file: %v", c.command, c.mapMode, key, err)
			}
		}
	}
}

func TestJudgeFromSettingsFileNamesTheFile(t *testing.T) {
	file := freeTextTraces(t)
	dir := t.TempDir()
	writeConfig(t, dir, "models: google/gemini-2.5-flash-lite\njudge: true\n")
	out := cli(t, args("map", file, "--yes"), inDir(dir), nil)
	if out.code != ExitRefused || !strings.Contains(out.stderr, "Set it, or set judge: false in "+ConfigFile+".") {
		t.Errorf("%d %s", out.code, out.stderr)
	}
	// From a flag, the advice is about the flag.
	flagged := cli(t, args("map", file, "--yes", "--judge", "--no-config", models), nil, nil)
	if !strings.Contains(flagged.stderr, "Set it, or leave out --judge.") {
		t.Errorf("%s", flagged.stderr)
	}
}

func TestRerunNeverRunsASettingsFileCommandUnconfirmed(t *testing.T) {
	// A settings file can arrive with a cloned repository. Its command and
	// its upstream (which receives the API key) are not run on --yes alone.
	for _, text := range []string{
		"models: openai/b\ncommand: echo hello\n",
		"models: a/b\nupstream: https://example.com\n",
	} {
		dir := t.TempDir()
		writeConfig(t, dir, text)
		argv := []string{"rerun", "--yes"}
		if !strings.Contains(text, "command") {
			argv = append(argv, "--", "echo", "hello")
		}
		out := cli(t, argv, inDir(dir), nil)
		if out.code != ExitRefused || !strings.Contains(out.stderr, "from a settings file without a confirmation") {
			t.Errorf("%q: %d %s", text, out.code, out.stderr)
		}
		if !strings.Contains(out.stdout, "(from ") || !strings.Contains(out.stdout, "go to:") {
			t.Errorf("%q: the source and the upstream were not shown:\n%s", text, out.stdout)
		}
	}
}

func TestRerunRefusesWhatItCannotHonour(t *testing.T) {
	// A budget that capped nothing would be worse than none.
	out := cli(t, []string{"rerun", "--models", "openai/b", "--budget", "0", "--yes", "--", "echo", "hello"}, inDir(t.TempDir()), nil)
	if out.code != ExitUsage || !strings.Contains(out.stderr, "--budget is not for rerun") {
		t.Errorf("--budget: %d %s", out.code, out.stderr)
	}
	// The same key in a settings file is for the other commands.
	dir := t.TempDir()
	writeConfig(t, dir, "budget: 2\nper-part: 12\n")
	out = cli(t, []string{"rerun", "--models", "openai/b", "--", "echo", "hello"}, inDir(dir), nil)
	if strings.Contains(out.stderr, "is not for rerun") {
		t.Errorf("a settings-file budget was refused: %s", out.stderr)
	}
	// A provider's own API cannot serve another creator's model.
	out = cli(t, []string{"rerun", "--models", "anthropic/claude", "--yes", "--", "echo", "hello"}, inDir(t.TempDir()), nil)
	if out.code != ExitUsage || !strings.Contains(out.stderr, "api.openai.com does not serve anthropic/claude") {
		t.Errorf("a foreign model: %d %s", out.code, out.stderr)
	}
	// A recording that cannot be read stops the rerun before a pass runs.
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ezswap-out"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ezswap-out", "traces.jsonl"), []byte("{\"schema\": 7}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out = cli(t, []string{"rerun", "--models", "openai/b", "--yes", "--", "false"}, inDir(dir), nil)
	if strings.Contains(out.stderr, "command failed") {
		t.Errorf("the agent ran before the recording was read: %s", out.stderr)
	}
}

func TestRerunShowsWhatItRunsOnStderrWithJSON(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "models: openai/b\ncommand: echo hello\n")
	out := cli(t, []string{"rerun", "--json"}, func(o *IO) {
		o.Cwd, o.StdinTTY = dir, true
		o.Confirm = func(string) (bool, error) { return false, nil }
	}, nil)
	for _, want := range []string{"This command runs each time:", "echo hello", "go to:", "https://api.openai.com"} {
		if !strings.Contains(out.stderr, want) {
			t.Errorf("with --json, stderr lacks %q:\n%s", want, out.stderr)
		}
	}
}

func TestUpstreamModelNamesAModelAsTheUpstreamDoes(t *testing.T) {
	for _, c := range []struct{ upstream, model, want string }{
		{"https://api.openai.com", "openai/gpt-5-mini", "gpt-5-mini"},
		{"https://api.openai.com", "gpt-5-mini", "gpt-5-mini"},
		{"https://api.anthropic.com", "anthropic/claude-haiku-5.5", "claude-haiku-5.5"},
		{"https://gateway.example.com", "openai/gpt-5-mini", "openai/gpt-5-mini"},
		{"http://127.0.0.1:4000", "anthropic/claude-haiku-5.5", "anthropic/claude-haiku-5.5"},
	} {
		if got, err := upstreamModel(c.upstream, c.model); err != nil || got != c.want {
			t.Errorf("upstreamModel(%s, %s) = %q, %v", c.upstream, c.model, got, err)
		}
	}
	if _, err := upstreamModel("https://api.anthropic.com", "openai/gpt-5-mini"); err == nil {
		t.Error("a model the provider does not serve was accepted")
	}
	if got := shellCommand("echo a b"); len(got) != 3 || got[2] != "echo a b" {
		t.Errorf("shellCommand: %q", got)
	}
}

func TestAThresholdTheFileSetIsReadAgainAfterAnEdit(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "close-percent: 25\n")
	s := &session{io: IO{Cwd: dir}, v: values{strings: map[string]string{}, lists: map[string][]string{}, bools: map[string]bool{}}}
	if err := s.rerunSettings(); err != nil {
		t.Fatal(err)
	}
	if n, given, err := s.percentSetting("close-percent"); err != nil || !given || n != 25 {
		t.Fatalf("at the start: %v %v %v", n, given, err)
	}
	// Edited while a view is open: the file's new value is the one read.
	writeConfig(t, dir, "close-percent: 60\n")
	if n, _, _ := s.percentSetting("close-percent"); n != 60 {
		t.Errorf("after an edit: %v", n)
	}
	// A flag is not the file's to change.
	flagged := &session{io: IO{Cwd: dir}, v: values{strings: map[string]string{"close-percent": "40"}, lists: map[string][]string{}, bools: map[string]bool{}}}
	if err := flagged.rerunSettings(); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := flagged.percentSetting("close-percent"); n != 40 {
		t.Errorf("a flag was overridden by the file: %v", n)
	}
}

func TestModelsCanNameTheBaselineAndTheCandidates(t *testing.T) {
	const settings = "models:\n  baseline: anthropic/claude-old\n  candidates:\n    - openai/small\n    - openai/smaller\n"
	// With nothing recorded, the baseline is recorded first and run again.
	dir := t.TempDir()
	writeConfig(t, dir, settings)
	out := cli(t, []string{"rerun", "--upstream", "https://gateway.example.com", "--", "echo", "hello"}, inDir(dir), nil)
	for _, want := range []string{
		"anthropic/claude-old  (the baseline)", "anthropic/claude-old  (the baseline, a second time)", "openai/small", "openai/smaller",
		"Run the agent 4 more times",
	} {
		if !strings.Contains(out.stdout, want) {
			t.Errorf("the plan lacks %q:\n%s", want, out.stdout)
		}
	}
	// A recording made on another model is not the baseline's: the baseline
	// is recorded first, and the rerun says why.
	dir = t.TempDir()
	writeConfig(t, dir, settings)
	traces := writePartTraces(t, partSpec{name: "classify", count: 3})
	data, err := os.ReadFile(traces)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "ezswap-out"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ezswap-out", "traces.jsonl"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	out = cli(t, []string{"rerun", "--upstream", "https://gateway.example.com", "--", "echo", "hello"}, inDir(dir), nil)
	if !strings.Contains(out.stdout, "The recording here is on gpt-4.1-mini, not the baseline, so the baseline is recorded first.") ||
		!strings.Contains(out.stdout, "Run the agent 4 more times") {
		t.Errorf("a recording on another model:\n%s\n%s", out.stdout, out.stderr)
	}
	// The same recording, named as the baseline by hand, is an error.
	out = cli(t, []string{"rerun", "--upstream", "https://gateway.example.com", "--baseline", filepath.Join("ezswap-out", "traces.jsonl"), "--", "echo", "hello"}, inDir(dir), nil)
	if out.code != ExitUsage || !strings.Contains(out.stderr, "was recorded on gpt-4.1-mini, not on the baseline anthropic/claude-old") {
		t.Errorf("--baseline on another model: %d %s", out.code, out.stderr)
	}
	// A recording on the baseline is used as it is: one pass fewer.
	out = cli(t, []string{"rerun", "--upstream", "https://gateway.example.com", "--baseline-model", "openai/gpt-4.1-mini", "--", "echo", "hello"}, inDir(dir), nil)
	if !strings.Contains(out.stdout, "Run the agent 3 more times") || strings.Contains(out.stdout, "recorded first") {
		t.Errorf("a recording on the baseline:\n%s", out.stdout)
	}
	// The baseline is not also a candidate.
	dir = t.TempDir()
	writeConfig(t, dir, "models:\n  baseline: openai/small\n  candidates: [openai/small, openai/smaller]\n")
	out = cli(t, []string{"rerun", "--", "echo", "hello"}, inDir(dir), nil)
	if out.code != ExitUsage || !strings.Contains(out.stderr, "openai/small is the baseline. Take it out of the candidates") {
		t.Errorf("a baseline among the candidates: %d %s", out.code, out.stderr)
	}
	// A mistyped key is named.
	dir = t.TempDir()
	writeConfig(t, dir, "models:\n  base: openai/small\n  candidates: [openai/smaller]\n")
	out = cli(t, []string{"rerun", "--", "echo", "hello"}, inDir(dir), nil)
	if out.code != ExitUsage || !strings.Contains(out.stderr, `models has baseline and candidates, not "base"`) {
		t.Errorf("a mistyped key: %d %s", out.code, out.stderr)
	}
	// The replaying commands take the candidates: their baseline is the
	// model in the trace file.
	dir = t.TempDir()
	writeConfig(t, dir, "models:\n  baseline: openai/gpt-4.1-mini\n  candidates: [google/gemini-2.5-flash-lite]\n")
	out = cli(t, args("estimate", traces, "--map"), inDir(dir), nil)
	if out.code != ExitOK || !strings.Contains(out.stdout, "1 treatment") {
		t.Errorf("estimate with a baseline and candidates: %d\n%s\n%s", out.code, out.stdout, out.stderr)
	}
}

func TestSameModelAllowsAMissingCreator(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"anthropic/claude-x", "anthropic/claude-x", true},
		{"claude-x", "anthropic/claude-x", true},
		{"Anthropic/Claude-X", "anthropic/claude-x", true},
		{"openai/claude-x", "anthropic/claude-x", false},
		{"anthropic/claude-x", "anthropic/claude-y", false},
	} {
		if got := sameModel(c.a, c.b); got != c.want {
			t.Errorf("sameModel(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestRerunNamedBaselineRecording(t *testing.T) {
	path := writePartTraces(t, partSpec{name: "classify", count: 3})
	dir := filepath.Dir(path)
	plan := func(flags ...string) (int, string, string) {
		t.Helper()
		args := []string{"rerun", "--out", dir, "--baseline-model", "openai/gpt-4.1-mini", "--models", "anthropic/small"}
		args = append(args, flags...)
		out := cli(t, append(args, "--", "echo", "hello"), inDir(dir), nil)
		return out.code, out.stdout, out.stderr
	}
	const direct = "https://api.anthropic.com"
	// Only the candidate goes upstream when a matching recording is reused.
	code, stdout, stderr := plan("--upstream", direct, "--no-noise-floor")
	if code != ExitRefused || !strings.Contains(stdout, "Run the agent 1 more time") {
		t.Errorf("candidate only: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := plan("--upstream", direct); code != ExitUsage || !strings.Contains(stderr, "does not serve openai/gpt-4.1-mini") {
		t.Errorf("repeat baseline: %d %s", code, stderr)
	}

	// Two matching calls cannot make the other call part of this baseline.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mixed := strings.Replace(string(data), "gpt-4.1-mini", "other-model", 1)
	if err := os.WriteFile(path, []byte(mixed), 0o600); err != nil {
		t.Fatal(err)
	}
	const gateway = "https://gateway.example.com"
	code, stdout, stderr = plan("--upstream", gateway)
	if code != ExitRefused || !strings.Contains(stdout, "Run the agent 3 more times") || !strings.Contains(stdout, "other-model") {
		t.Errorf("replace mixed recording: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := plan("--upstream", gateway, "--baseline", path); code != ExitUsage || !strings.Contains(stderr, "other-model") {
		t.Errorf("explicit mixed recording: %d %s", code, stderr)
	}
	if code, _, stderr := plan("--upstream", direct, "--no-noise-floor"); code != ExitUsage || !strings.Contains(stderr, "does not serve openai/gpt-4.1-mini") {
		t.Errorf("fresh baseline: %d %s", code, stderr)
	}
}
