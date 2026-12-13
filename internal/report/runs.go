package report

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/metergraph/ezswap/internal/parts"
	"github.com/metergraph/ezswap/internal/types"
)

// An agent's runs, turn by turn, for the page's branching view: what was
// recorded at each turn, and what every model did at that turn given the
// recorded history up to it.
//
// Each turn is replayed on its own, so a run here is not a path a model
// took. It is the recorded path, with the turns marked where a model would
// have left it.

// Kinds of difference between a reply and the recorded action.
const (
	// The same tools with the same decisions, or an answer judged the same.
	RunSame = "same"
	// The same tools, with a different argument that is a decision.
	RunArguments = "args"
	// Different tools, or an answer where a tool was called, or the reverse.
	RunAction = "action"
	// An answer a judge called different from the recorded answer.
	RunText = "text"
	// An answer no judge compared.
	RunUnjudged = "unjudged"
	// No reply: the call failed or was not sent.
	RunNone = "none"
)

// RunCall is one tool call: the tool and its arguments as JSON.
type RunCall struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

// RunAct is what a model did at a turn: the tools it called, or its text.
type RunAct struct {
	Calls []RunCall `json:"calls"`
	Text  string    `json:"text"`
}

// RunReply is one model's action at a turn, compared with the recording.
type RunReply struct {
	Act  *RunAct `json:"act"`
	Kind string  `json:"kind"`
	// The difference in a few words, or "same action".
	Note string `json:"note"`
	// What the call cost, when known.
	CostUSD *float64 `json:"costUsd,omitempty"`
}

// RunTurn is one recorded turn and every model's action at it.
type RunTurn struct {
	N        int                 `json:"n"`
	CaseID   string              `json:"caseId"`
	Recorded RunAct              `json:"recorded"`
	Arms     map[string]RunReply `json:"arms"`
}

// AgentRun is one recorded run of an agent.
type AgentRun struct {
	ID string `json:"id"`
	// The first thing the user said.
	Text string `json:"text"`
	// How many turns the run recorded. Turns holds the ones replayed.
	Of    int       `json:"of"`
	Turns []RunTurn `json:"turns"`
}

// RunArm is one line of the view: a treatment, or production's own rerun.
type RunArm struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Model string `json:"model"`
	// The arm is production's model run again: the noise to read against.
	Rerun bool `json:"rerun"`
}

// AgentRuns is every sampled run of the agents in a map.
type AgentRuns struct {
	// Production's model, as recorded.
	Production string `json:"production"`
	// The agent's name, when every run is of one named agent.
	Agent string     `json:"agent,omitempty"`
	Arms  []RunArm   `json:"arms"`
	Runs  []AgentRun `json:"runs"`
}

// shortModel is a model id without its creator: "claude-haiku-5.5".
func shortModel(model string) string {
	if i := strings.LastIndex(model, "/"); i >= 0 {
		return model[i+1:]
	}
	return model
}

// Old maps did not save the response kind. Only those need JSON inference.
func stepAct(output *string, fromTool *bool) *RunAct {
	if output != nil && fromTool != nil && !*fromTool {
		return &RunAct{Calls: []RunCall{}, Text: *output}
	}
	return runAct(output)
}

// runAct reads a step's output: the compared form of a tool call, or text.
func runAct(output *string) *RunAct {
	if output == nil {
		return nil
	}
	var action struct {
		Tool      *string         `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal([]byte(*output), &action) != nil || action.Tool == nil || len(action.Arguments) == 0 {
		return &RunAct{Calls: []RunCall{}, Text: *output}
	}
	// Keep the order the calls were written in.
	decoder := json.NewDecoder(strings.NewReader(string(action.Arguments)))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return &RunAct{Calls: []RunCall{}, Text: *output}
	}
	act := &RunAct{Calls: []RunCall{}}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			break
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			break
		}
		name, _ := key.(string)
		act.Calls = append(act.Calls, RunCall{Tool: name, Arguments: raw})
	}
	return act
}

// toolOf is a call's tool without the "#2" that marks a repeat.
func toolOf(call RunCall) string {
	name, _, _ := strings.Cut(call.Tool, "#")
	return name
}

// decisions is a call's arguments without the ones written as prose: text
// with a space in it is wording, not a decision.
func decisions(raw json.RawMessage) map[string]string {
	var arguments map[string]json.RawMessage
	if json.Unmarshal(raw, &arguments) != nil {
		return map[string]string{"": string(raw)}
	}
	out := map[string]string{}
	for key, value := range arguments {
		var text string
		if json.Unmarshal(value, &text) == nil && strings.ContainsAny(strings.TrimSpace(text), " \t\n") {
			continue
		}
		var compact any
		_ = json.Unmarshal(value, &compact)
		normal, _ := json.Marshal(compact)
		out[key] = string(normal)
	}
	return out
}

// compareRun says how a reply differs from the recorded action. judged is
// the judge's probability that two answers differ, or nil.
func compareRun(recorded RunAct, reply *RunAct, judged *float64) (string, string) {
	if reply == nil {
		return RunNone, "no reply"
	}
	tools := func(act RunAct) []string {
		names := make([]string, len(act.Calls))
		for i, call := range act.Calls {
			names[i] = toolOf(call)
		}
		sort.Strings(names)
		return names
	}
	was, now := tools(recorded), tools(*reply)
	switch {
	case len(was) == 0 && len(now) == 0:
		if strings.TrimSpace(recorded.Text) == strings.TrimSpace(reply.Text) {
			return RunSame, "same answer"
		}
		if judged == nil {
			return RunUnjudged, "answer not compared"
		}
		if *judged < 0.5 {
			return RunSame, "same answer, judged"
		}
		return RunText, "answer judged different"
	case len(now) == 0:
		return RunAction, "answered, no tool call"
	case len(was) == 0:
		return RunAction, "called a tool, no answer"
	}
	if strings.Join(was, "\x00") != strings.Join(now, "\x00") {
		var notes []string
		if missing := without(was, now); len(missing) > 0 {
			notes = append(notes, "no "+strings.Join(missing, ", "))
		}
		if extra := without(now, was); len(extra) > 0 {
			notes = append(notes, "added "+strings.Join(extra, ", "))
		}
		if len(notes) == 0 {
			notes = append(notes, "a different number of calls")
		}
		return RunAction, strings.Join(notes, "; ")
	}
	other := map[string]map[string]string{}
	for _, call := range reply.Calls {
		other[call.Tool] = decisions(call.Arguments)
	}
	var changed []string
	for _, call := range recorded.Calls {
		mine, theirs := decisions(call.Arguments), other[call.Tool]
		keys := make([]string, 0, len(mine))
		for key := range mine {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if theirs[key] != mine[key] {
				changed = append(changed, key)
			}
		}
		for key := range theirs {
			if _, ok := mine[key]; !ok {
				changed = append(changed, key)
			}
		}
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return RunArguments, "different " + strings.Join(compactStrings(changed), ", ")
	}
	return RunSame, "same"
}

// without is the items of a that b lacks, counting repeats.
func without(a, b []string) []string {
	left := map[string]int{}
	for _, item := range b {
		left[item]++
	}
	var out []string
	for _, item := range a {
		if left[item] > 0 {
			left[item]--
			continue
		}
		out = append(out, item)
	}
	return out
}

func compactStrings(sorted []string) []string {
	var out []string
	for i, item := range sorted {
		if i == 0 || item != sorted[i-1] {
			out = append(out, item)
		}
	}
	return out
}

// BuildRuns is the runs of the agents in a map run, or nil when it holds
// no agent step with a turn number.
func BuildRuns(run *types.RunFile) *AgentRuns {
	m, _ := BuildMap(run, MapOptions{})
	return BuildMapRuns(run, m)
}

// BuildMapRuns reuses the grid's selected parts and comparison paths.
func BuildMapRuns(run *types.RunFile, m *Map) *AgentRuns {
	paths := map[string][]string{}
	if m != nil {
		for _, part := range m.Parts {
			for _, key := range part.Keys {
				paths[key] = part.Paths
			}
		}
	}
	replays := map[string]map[string]*types.Replay{}
	for i := range run.Replays {
		r := &run.Replays[i]
		if replays[r.CaseID] == nil {
			replays[r.CaseID] = map[string]*types.Replay{}
		}
		replays[r.CaseID][r.Arm] = r
	}
	judged := map[string]map[string]float64{}
	if run.Judge != nil {
		for _, j := range run.Judge.Judgements {
			if j.Against != types.JudgedAgainstRecording {
				continue
			}
			if judged[j.CaseID] == nil {
				judged[j.CaseID] = map[string]float64{}
			}
			judged[j.CaseID][j.Arm] = j.PDifferent
		}
	}
	out := &AgentRuns{}
	for _, t := range run.Treatments {
		label := t.Label
		if label == "" {
			label = shortModel(t.Model)
		}
		out.Arms = append(out.Arms, RunArm{ID: t.ID, Label: label, Model: t.Model})
	}
	byRun := map[string]*AgentRun{}
	var order []string
	for _, kase := range run.Cases {
		if kase.Step == nil || kase.Step.Turn == 0 || kase.NotReplayable != nil || kase.TraceID == nil {
			continue
		}
		fields, visible := paths[kase.PartKey]
		if m != nil && !visible {
			continue
		}
		if out.Production == "" && kase.Model != nil {
			out.Production = *kase.Model
		}
		name := ""
		if kase.Part != nil {
			name = *kase.Part
		}
		if len(order) == 0 {
			out.Agent = name
		} else if out.Agent != name {
			out.Agent = ""
		}
		key := *kase.TraceID + "\x00" + parts.AgentKey(kase)
		current := byRun[key]
		if current == nil {
			current = &AgentRun{ID: *kase.TraceID, Of: kase.Step.Of}
			for _, message := range kase.Messages {
				if message.Role == "user" {
					current.Text = message.Content
					break
				}
			}
			byRun[key] = current
			order = append(order, key)
		}
		recorded := stepAct(kase.Production.Output, kase.Step.FromToolCall)
		if recorded == nil {
			continue
		}
		turn := RunTurn{N: kase.Step.Turn, CaseID: kase.ID, Recorded: *recorded, Arms: map[string]RunReply{}}
		arms := append([]RunArm{}, out.Arms...)
		if run.Settings.NoiseFloor {
			arms = append(arms, RunArm{ID: types.ArmFloorA1})
		}
		for _, arm := range arms {
			var act *RunAct
			var cost *float64
			if r := replays[kase.ID][arm.ID]; r != nil && r.Status == "ok" {
				act = stepAct(r.Output, r.FromToolCall)
				cost = r.CostUSD
			}
			var verdict *float64
			if p, ok := judged[kase.ID][arm.ID]; ok {
				verdict = &p
			}
			kind, note := compareRun(*recorded, act, verdict)
			// Compare tool arguments on exactly the paths the filtered grid
			// counted, including its per-part prose, track and ignore rules.
			if visible && len(recorded.Calls) > 0 && act != nil && len(act.Calls) > 0 && kind != RunAction {
				before := read(kase.Production.Output)
				after := readReplay(kase, before, replays[kase.ID][arm.ID], fields)
				var changed []string
				for _, path := range fields {
					if before.answers(path) && differs(before, after, path) {
						changed = append(changed, path)
					}
				}
				kind, note = RunSame, "same"
				if len(changed) > 0 {
					kind, note = RunArguments, "different "+strings.Join(changed, ", ")
				}
			}
			turn.Arms[arm.ID] = RunReply{Act: act, Kind: kind, Note: note, CostUSD: cost}
		}
		current.Turns = append(current.Turns, turn)
	}
	if len(order) == 0 {
		return nil
	}
	if run.Settings.NoiseFloor {
		out.Arms = append(out.Arms, RunArm{ID: types.ArmFloorA1, Label: shortModel(out.Production) + " rerun", Model: out.Production, Rerun: true})
	}
	for _, key := range order {
		current := byRun[key]
		sort.SliceStable(current.Turns, func(a, b int) bool { return current.Turns[a].N < current.Turns[b].N })
		out.Runs = append(out.Runs, *current)
	}
	sort.SliceStable(out.Runs, func(a, b int) bool { return out.Runs[a].ID < out.Runs[b].ID })
	out.Production = shortModel(out.Production)
	return out
}
