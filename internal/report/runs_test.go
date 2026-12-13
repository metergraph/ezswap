package report

import (
	"encoding/json"
	"testing"

	"github.com/metergraph/ezswap/internal/types"
)

func act(t *testing.T, output string) *RunAct {
	t.Helper()
	return runAct(&output)
}

func TestCompareRunNamesTheDifference(t *testing.T) {
	recorded := *act(t, `{"tool":"lookup + page","arguments":{"page":{"rule":1,"note":"key was pasted"},"lookup":{"id":"A-1"}}}`)
	answer, reworded := *act(t, "All done."), act(t, "It is done.")
	half, low, high := 0.5, 0.1, 0.9
	for name, c := range map[string]struct {
		recorded RunAct
		reply    *RunAct
		judged   *float64
		kind     string
		note     string
	}{
		"same tools, another order, other wording": {recorded, act(t, `{"tool":"lookup + page","arguments":{"lookup":{"id":"A-1"},"page":{"note":"the key leaked","rule":1}}}`), nil, RunSame, "same"},
		"a decision changed":                       {recorded, act(t, `{"tool":"lookup + page","arguments":{"page":{"rule":2},"lookup":{"id":"A-1"}}}`), nil, RunArguments, "different rule"},
		"a tool is missing":                        {recorded, act(t, `{"tool":"lookup","arguments":{"lookup":{"id":"A-1"}}}`), nil, RunAction, "no page"},
		"another tool":                             {recorded, act(t, `{"tool":"escalate + lookup","arguments":{"escalate":{},"lookup":{"id":"A-1"}}}`), nil, RunAction, "no page; added escalate"},
		"answered instead":                         {recorded, &answer, nil, RunAction, "answered, no tool call"},
		"called a tool instead":                    {answer, &recorded, nil, RunAction, "called a tool, no answer"},
		"answers judged the same":                  {answer, reworded, &low, RunSame, "same answer, judged"},
		"answers judged different":                 {answer, reworded, &high, RunText, "answer judged different"},
		"an even verdict counts as different":      {answer, reworded, &half, RunText, "answer judged different"},
		"answers nobody judged":                    {answer, reworded, nil, RunUnjudged, "answer not compared"},
		"the same words need no judge":             {answer, &answer, nil, RunSame, "same answer"},
		"no reply":                                 {recorded, nil, nil, RunNone, "no reply"},
	} {
		kind, note := compareRun(c.recorded, c.reply, c.judged)
		if kind != c.kind || note != c.note {
			t.Errorf("%s: %s %q, want %s %q", name, kind, note, c.kind, c.note)
		}
	}
}

func TestBuildRunsLaysEachRunOutByTurn(t *testing.T) {
	str := func(s string) *string { return &s }
	step := func(id, trace string, turn, of int, output string) types.Case {
		return types.Case{
			ID: id, TraceID: str(trace), Model: str("anthropic/claude-sonnet-5.5"), Part: str("agent"),
			Messages:   []types.Message{{Role: "user", Content: "Where is A-1?"}},
			Production: types.CaseOutput{Output: str(output)},
			Step:       &types.AgentStep{Turn: turn, Of: of},
		}
	}
	lookup := `{"tool":"lookup","arguments":{"lookup":{"id":"A-1"}}}`
	run := &types.RunFile{
		Settings:   types.RunSettings{NoiseFloor: true},
		Treatments: []types.Treatment{{ID: "t1", Model: "openai/gpt-5-mini"}},
		Cases: []types.Case{
			// Out of order, and turn 2 of run-b was not replayed.
			step("b3", "run-b", 3, 3, "Done."),
			step("a2", "run-a", 2, 2, "It shipped."),
			step("a1", "run-a", 1, 2, lookup),
			step("b1", "run-b", 1, 3, lookup),
			{ID: "plain", TraceID: str("other")},
		},
		Replays: []types.Replay{
			{CaseID: "a1", Arm: "t1", Status: "ok", Output: str(`{"tool":"refund","arguments":{"refund":{"id":"A-1"}}}`)},
			{CaseID: "a1", Arm: types.ArmFloorA1, Status: "ok", Output: str(lookup)},
			{CaseID: "a2", Arm: "t1", Status: "failed"},
		},
		Judge: &types.JudgeRecord{Judgements: []types.Judgement{{CaseID: "a2", Arm: types.ArmFloorA1, Against: types.JudgedAgainstRecording, PDifferent: 0.2}}},
	}
	runs := BuildRuns(run)
	if runs == nil || runs.Production != "claude-sonnet-5.5" || len(runs.Runs) != 2 || len(runs.Arms) != 2 || !runs.Arms[1].Rerun || runs.Arms[0].Label != "gpt-5-mini" {
		t.Fatalf("%+v", runs)
	}
	a, b := runs.Runs[0], runs.Runs[1]
	if a.ID != "run-a" || a.Text != "Where is A-1?" || a.Of != 2 || len(a.Turns) != 2 || a.Turns[0].N != 1 {
		t.Fatalf("run a: %+v", a)
	}
	if got := a.Turns[0].Arms["t1"]; got.Kind != RunAction || got.Note != "no lookup; added refund" {
		t.Errorf("the treatment at turn 1: %+v", got)
	}
	if got := a.Turns[0].Arms[types.ArmFloorA1]; got.Kind != RunSame {
		t.Errorf("the rerun at turn 1: %+v", got)
	}
	if got := a.Turns[1].Arms["t1"]; got.Kind != RunNone || got.Act != nil {
		t.Errorf("a failed call: %+v", got)
	}
	if b.Of != 3 || len(b.Turns) != 2 || b.Turns[0].N != 1 || b.Turns[1].N != 3 {
		t.Errorf("run b keeps its turn numbers: %+v", b)
	}
	if _, err := json.Marshal(runs); err != nil {
		t.Fatal(err)
	}
	if BuildRuns(&types.RunFile{Cases: []types.Case{{ID: "plain"}}}) != nil {
		t.Error("a run with no agent step has no runs")
	}
}

func TestIncompleteRunsCannotWin(t *testing.T) {
	r := &AgentRuns{Arms: []RunArm{{ID: "missing"}, {ID: "changed"}, {ID: "match"}}, Runs: []AgentRun{
		{Turns: []RunTurn{{Arms: map[string]RunReply{"missing": {Kind: RunNone}, "changed": {Kind: RunAction}, "match": {Kind: RunSame}}}}},
		{Turns: []RunTurn{{Arms: map[string]RunReply{"changed": {Kind: RunAction}, "match": {Kind: RunSame}}}}},
	}}
	m, _ := SummarizeRuns(r, false)
	if m[0].On() != 2 || m[1].Arm.ID != "changed" || m[2].On() != 0 || m[2].Incomplete != 2 {
		t.Fatalf("%+v", m)
	}
}

func TestAgentMapPathsFilterAndLabels(t *testing.T) {
	n := 10
	trace := "trace"
	a, b := "Support", "Billing"
	before := `{"tool":"lookup","arguments":{"lookup":{"id":"A","note":"old message"}}}`
	after := `{"tool":"lookup","arguments":{"lookup":{"id":"B","note":"new message"}}}`
	st := &types.AgentStep{Turn: 1, Of: 1, Action: "lookup"}
	r := &types.RunFile{
		Settings:   types.RunSettings{PerPart: &n, IgnoredFields: []string{"$.arguments.lookup.id"}},
		Treatments: []types.Treatment{{ID: "t1", Model: "x", Label: "x fast"}, {ID: "t2", Model: "x", Label: "x slow"}},
		Cases: []types.Case{
			{ID: "c1", TraceID: &trace, System: &a, Step: st, PartKey: "step:a", PartName: "support", Production: types.CaseOutput{Output: &before}},
			{ID: "c2", TraceID: &trace, System: &b, Step: st, PartKey: "step:b", PartName: "billing", Production: types.CaseOutput{Output: &before}},
		},
		Replays: []types.Replay{{CaseID: "c1", Arm: "t1", Status: "ok", Output: &after}},
	}
	all := BuildRuns(r)
	if len(all.Runs) != 2 || all.Arms[0].Label != "x fast" || all.Arms[1].Label != "x slow" {
		t.Fatalf("%+v", all)
	}
	for _, track := range []bool{false, true} {
		want := RunSame
		if track {
			r.Settings.TrackedFields = []string{"$.arguments.lookup.note"}
			want = RunArguments
		}
		m, err := BuildMap(r, MapOptions{Only: []string{"support"}})
		if err != nil {
			t.Fatal(err)
		}
		filtered := BuildMapRuns(r, m)
		if len(filtered.Runs) != 1 || filtered.Runs[0].Turns[0].CaseID != "c1" {
			t.Fatal(filtered)
		}
		if got := filtered.Runs[0].Turns[0].Arms["t1"]; got.Kind != want {
			t.Errorf("track %v, paths %v: %+v", track, m.Parts[0].Paths, got)
		}
	}
}

func TestStepKindSurvivesRunFile(t *testing.T) {
	output := `{"tool":"lookup","arguments":{"lookup":{"id":"A"}}}`
	trace := "run"
	text, tool := false, true
	r := types.RunFile{Treatments: []types.Treatment{{ID: "t1"}, {ID: "t2"}},
		Cases:   []types.Case{{ID: "c", TraceID: &trace, Step: &types.AgentStep{FromToolCall: &text, Turn: 1}, Production: types.CaseOutput{Output: &output}}},
		Replays: []types.Replay{{CaseID: "c", Arm: "t1", Status: "ok", FromToolCall: &text, Output: &output}, {CaseID: "c", Arm: "t2", Status: "ok", FromToolCall: &tool, Output: &output}}}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var saved types.RunFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	turn := BuildRuns(&saved).Runs[0].Turns[0]
	if turn.Recorded.Text != output || turn.Arms["t1"].Act.Text != output || turn.Arms["t2"].Kind != RunAction {
		t.Fatal(turn)
	}
}

func TestRepeatedCallsMatchOnComparedArguments(t *testing.T) {
	trace := "trace"
	before := `{"tool":"lookup + lookup","arguments":{"lookup":{"description":"z text","id":"A"},"lookup#2":{"description":"a text","id":"B"}}}`
	after := `{"tool":"lookup + lookup","arguments":{"lookup":{"description":"a text","id":"B"},"lookup#2":{"description":"0 text","id":"A"}}}`
	n := 10
	r := &types.RunFile{Settings: types.RunSettings{PerPart: &n, NoiseFloor: true}, Treatments: []types.Treatment{{ID: "t"}},
		Cases:   []types.Case{{ID: "c", TraceID: &trace, PartKey: "step:x", PartName: "lookup", Step: &types.AgentStep{Turn: 1, Of: 1, Action: "lookup"}, Production: types.CaseOutput{Output: &before}}},
		Replays: []types.Replay{{CaseID: "c", Arm: "t", Status: "ok", Output: &after}, {CaseID: "c", Arm: types.ArmFloorA1, Status: "ok", Output: &after}, {CaseID: "c", Arm: types.ArmFloorA2, Status: "ok", Output: &before}}}
	check := func(want int) {
		t.Helper()
		m, err := BuildMap(r, MapOptions{})
		if err != nil {
			t.Fatal(err)
		}
		part := m.Parts[0]
		grid := part.Treatments[0]
		reply := BuildMapRuns(r, m).Runs[0].Turns[0].Arms["t"]
		if grid.Changed != want || grid.Rerun != want || grid.Itself != want || (reply.Kind == RunSame) != (want == 0) {
			t.Fatalf("paths %v, changed %d rerun %d itself %d, reply %+v", part.Paths, grid.Changed, grid.Rerun, grid.Itself, reply)
		}
	}
	check(0)
	r.Settings.TrackedFields = []string{"$.arguments.lookup.description"}
	check(1)
	r.Settings.TrackedFields = nil
	after = `{"tool":"lookup + lookup","arguments":{"lookup":{"description":"a text","id":"B"},"lookup#2":{"description":"0 text","id":"B"}}}`
	check(1)
}
