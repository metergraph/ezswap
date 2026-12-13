package mapview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/types"
)

// agentData is a map of 12 two-turn runs of one agent on two models. The
// recording looks up an order, then answers. "careless" refunds where the
// recording looked up in every run, and calls a tool where it answered in
// runs 0 to 5; "careful" always does what the recording did.
func agentData(t *testing.T) *Data {
	t.Helper()
	str := func(s string) *string { return &s }
	cost := func(v float64) *float64 { return &v }
	lookup := `{"tool":"lookup","arguments":{"lookup":{"id":"A-1"}}}`
	refund := `{"tool":"refund","arguments":{"refund":{"id":"A-1","amount":20}}}`
	run := &types.RunFile{
		Schema:     types.RunSchema,
		Input:      types.RunInput{File: "traces.jsonl"},
		Settings:   types.RunSettings{NoiseFloor: true, Sample: 12, PerPart: func() *int { n := 12; return &n }()},
		Treatments: []types.Treatment{{ID: "t1", Label: "example/careless", Model: "example/careless"}, {ID: "t2", Label: "example/careful", Model: "example/careful"}},
	}
	for i := 0; i < 12; i++ {
		trace := fmt.Sprintf("run-%02d", i)
		step := func(turn int, action, output string) types.Case {
			return types.Case{
				ID: fmt.Sprintf("%s-%d", trace, turn), TraceID: str(trace), Model: str("example/production"), Part: str("agent"),
				Messages:   []types.Message{{Role: "user", Content: "Where is order A-1?"}},
				Production: types.CaseOutput{Output: str(output)},
				PartKey:    "name:" + action + " @agent", PartName: action + " @agent",
				Step: &types.AgentStep{Turn: turn, Of: 2, Action: action, ToolNames: []string{"lookup", "refund"}},
			}
		}
		first, second := step(1, "lookup", lookup), step(2, "answer", "It shipped on Monday.")
		run.Cases = append(run.Cases, first, second)
		reply := func(id, arm, output string, usd float64) types.Replay {
			return types.Replay{CaseID: id, Arm: arm, Status: "ok", Output: str(output), CostUSD: cost(usd)}
		}
		late := "It shipped on Monday."
		if i < 6 {
			late = lookup
		}
		run.Replays = append(run.Replays,
			reply(first.ID, "t1", refund, 0.001), reply(second.ID, "t1", late, 0.001),
			reply(first.ID, "t2", lookup, 0.004), reply(second.ID, "t2", "It shipped on Monday.", 0.004),
			reply(first.ID, types.ArmFloorA1, lookup, 0.01), reply(second.ID, types.ArmFloorA1, "It shipped on Monday.", 0.01),
			reply(first.ID, types.ArmFloorA2, lookup, 0.01), reply(second.ID, types.ArmFloorA2, "It shipped on Monday.", 0.01),
		)
	}
	m, err := report.BuildMap(run, report.MapOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return NewData(run, m, Options{Name: "run.json"})
}

func TestAnAgentOpensOnItsModelsBestFirst(t *testing.T) {
	d := agentData(t)
	s := NewState(d, 120, 34)
	if s.View != ViewAgent {
		t.Fatalf("view %d", s.View)
	}
	text := frame(s)
	for _, want := range []string{
		"Which model makes agent's decisions?", "RUNS DONE THE SAME WAY AS PRODUCTION",
		"careful", "careless", "-60%", "-90%", "production again", "12 of 12", "0 of 12",
		"careful, by what production did", "every turn", "24 of 24",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "careful") > strings.Index(text, "careless") {
		t.Error("the model that keeps more runs on the path is not first")
	}
	// The other model, by decision: no lookup the same, half the answers.
	s = press(s, "down")
	text = frame(s)
	for _, want := range []string{"careless, by what production did", "6 of 24", "0 of 12", "6 of 12"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q:\n%s", want, text)
		}
	}
}

func TestAnAgentsRunsAndTheGrid(t *testing.T) {
	s := press(NewState(agentData(t), 120, 34), "down", "enter")
	// Opens on the first run with two turns different.
	if s.View != ViewRun || s.Run != 0 {
		t.Fatalf("view %d, run %d", s.View, s.Run)
	}
	text := frame(s)
	for _, want := range []string{"careless on run 1 of 12", "run-00", "0 of 2 turns the same", "Where is order A-1?", "refund  id A-1, amount 20", "lookup  id A-1"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q:\n%s", want, text)
		}
	}
	if s = press(s, "left"); s.Run != 11 {
		t.Errorf("left from the first run: %d", s.Run)
	}
	if text := frame(s); !strings.Contains(text, "1 of 2 turns the same") || !strings.Contains(text, "= the same") {
		t.Errorf("a run with one turn different:\n%s", text)
	}
	if s = press(s, "n"); s.Run != 0 {
		t.Errorf("the next run that differs wraps: %d", s.Run)
	}
	s = press(s, "escape")
	if s.View != ViewAgent || s.Quit {
		t.Fatalf("escape from a run: view %d", s.View)
	}
	// The grid is one key away, and escape comes back from it.
	s = press(s, "g")
	if s.View != ViewGrid || !strings.Contains(frame(s), "esc models") {
		t.Fatalf("g: view %d", s.View)
	}
	if s = press(s, "escape"); s.View != ViewAgent || s.Quit {
		t.Fatalf("escape from the grid: view %d quit %v", s.View, s.Quit)
	}
	if s = press(s, "q"); !s.Quit {
		t.Error("q does not quit")
	}
}

func TestAPlainMapStillOpensOnTheGrid(t *testing.T) {
	s := NewState(demoData(t), 100, 30)
	if s.View != ViewGrid || s.Data.Runs != nil {
		t.Fatalf("view %d", s.View)
	}
	if s = press(s, "escape"); !s.Quit {
		t.Error("escape on a plain map's grid does not quit")
	}
}

func TestExplorerShowsIncompleteRuns(t *testing.T) {
	d := agentData(t)
	d.Runs.Runs[0].Turns[0].Arms["t2"] = report.RunReply{Kind: report.RunNone, Note: "no reply"}
	text := frame(NewState(d, 120, 34))
	if !strings.Contains(text, "11 of 12") || !strings.Contains(text, "1 incomplete") {
		t.Error(text)
	}
}
