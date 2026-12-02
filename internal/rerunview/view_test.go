package rerunview

import (
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/term"
)

// data is two tasks on a recording, the same model again, and one other
// model that ends task b differently, in one more turn.
func data() *Data {
	f := func(v float64) *float64 { return &v }
	act := func(tools ...string) report.RunAct {
		a := report.RunAct{Calls: []report.RunCall{}}
		for _, tool := range tools {
			a.Calls = append(a.Calls, report.RunCall{Tool: tool, Arguments: []byte(`{"id":"A-1"}`)})
		}
		return a
	}
	run := func(same bool, missing []string, turns ...report.RunAct) *report.Trajectory {
		t := &report.Trajectory{Finished: true, Tokens: 1200, CostUSD: f(0.002), LatencyMs: 1500, Same: same, Missing: missing, Extra: []string{}}
		for _, a := range turns {
			t.Turns = append(t.Turns, report.TrajTurn{Act: a})
		}
		return t
	}
	answer := report.RunAct{Calls: []report.RunCall{}, Text: "Done."}
	arms := []report.TrajArm{{ID: "recorded", Label: "big", Baseline: true}, {ID: "again", Label: "big again", Again: true}, {ID: "t1", Label: "small"}}
	return &Data{HTMLPath: "rerun.html", Rerun: &report.Trajectories{
		Agent: "agent", EffectTools: []string{"page"}, Arms: arms,
		Tasks: []report.TrajTask{
			{ID: "a", Text: "Where is order A-1?", Runs: map[string]*report.Trajectory{
				"recorded": run(true, nil, act("lookup"), answer), "again": run(true, nil, act("lookup"), answer), "t1": run(true, nil, act("lookup"), answer)}},
			{ID: "b", Text: "My key leaked.", Runs: map[string]*report.Trajectory{
				"recorded": run(true, nil, act("page", "lookup"), answer), "again": run(true, nil, act("page", "lookup"), answer),
				"t1": run(false, []string{"page (rule 1)"}, act("lookup"), act("search"), answer)}},
		},
		Summary: []report.TrajSummary{
			{Arm: arms[0], Ran: 2, Turns: 2, Tokens: 1200, CostUSD: f(0.002), LatencyMs: 1500},
			{Arm: arms[1], Ran: 2, Same: 2, Turns: 2, Tokens: 1200, CostUSD: f(0.002), LatencyMs: 1500},
			{Arm: arms[2], Ran: 2, Same: 1, Turns: 2.5, Tokens: 900, CostUSD: f(0.0002), LatencyMs: 800},
		},
	}}
}

func frame(s State) string {
	return Render(s, Screen{Columns: 120, Rows: 34, Paint: term.PlainPaint()})
}

func press(s State, keys ...string) State {
	for _, k := range keys {
		s = Reduce(s, k)
	}
	return s
}

func TestPassesThenOneTasksPaths(t *testing.T) {
	s := NewState(data(), 120, 34)
	if s.View != ViewPasses || s.Pass != 2 {
		t.Fatalf("opens on view %d, pass %d", s.View, s.Pass)
	}
	text := frame(s)
	for _, want := range []string{
		"agent, run again on each model", "end state: page", "TASKS ENDING IN THE SAME STATE",
		"big (recorded)", "big again", "2 of 2", "small", "1 of 2", "2.5", "$0.0002",
		"small against the recording", "ended differently", "1 of 2 tasks", "took more turns", "never did", "page 1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("passes lack %q:\n%s", want, text)
		}
	}
	// Enter opens the first task the chosen pass ended differently.
	s = press(s, "enter")
	if s.View != ViewTask || s.Task != 1 {
		t.Fatalf("enter: view %d, task %d", s.View, s.Task)
	}
	text = frame(s)
	for _, want := range []string{
		"Task 2 of 2", "My key leaked.", "page + lookup → answer", "= same end state",
		"lookup → search → answer", "≠ never did page (rule 1)", "small   3 turns", "search  id A-1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("task lacks %q:\n%s", want, text)
		}
	}
	if s = press(s, "left"); s.Task != 0 || !strings.Contains(frame(s), "Where is order A-1?") {
		t.Errorf("left: task %d", s.Task)
	}
	if s = press(s, "n"); s.Task != 1 {
		t.Errorf("n goes to the next task that ended differently: %d", s.Task)
	}
	// Up chooses another pass in place; its turns are shown.
	if s = press(s, "up"); s.Pass != 1 || !strings.Contains(frame(s), "big again   2 turns") {
		t.Errorf("up: pass %d\n%s", s.Pass, frame(s))
	}
	if s = press(s, "escape"); s.View != ViewPasses || s.Quit {
		t.Errorf("escape from a task: view %d", s.View)
	}
	if s = press(s, "o"); !s.OpenPage {
		t.Error("o does not open the page")
	}
	if s = press(s, "escape"); !s.Quit {
		t.Error("escape on the passes does not quit")
	}
}
