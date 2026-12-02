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
	d := &Data{HTMLPath: "rerun.html", Rerun: &report.Trajectories{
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
	// The judge read the other model's two answers: one says the same.
	same, other := 0.1, 0.9
	d.Rerun.Tasks[0].Runs["t1"].AnswerPDifferent = &same
	d.Rerun.Tasks[1].Runs["t1"].AnswerPDifferent = &other
	report.Derive(d.Rerun)
	return d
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
		"agent, run again on each model", "end state: page", "1 Path    2 Performance    3 Finish",
		"Does it take the same path?", "TURN 1", "TURN 2", "SAME END STATE", "the recorded path",
		"big (recorded)", "big again", "2 of 2", "small", "1 of 2",
		"small against the recording", "stayed on the path, same end  1 of 2 tasks", "ended differently             1 of 2 tasks",
		"1 did less", "never did", "page 1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the path panel lacks %q:\n%s", want, text)
		}
	}
	// The other model leaves the path of task b at its first turn.
	if got := s.Data.Rerun.OnPathAt("t1", 1); got != 1 {
		t.Errorf("tasks on the path after turn 1: %d", got)
	}
	// The panel is drawn a turn at a time: nothing, then each turn, then the end.
	hidden := s
	hidden.Shown = 0
	if text := frame(hidden); strings.Contains(text, "1 of 2") || strings.Contains(text, "against the recording") {
		t.Errorf("an unrevealed path panel shows its end:\n%s", text)
	}
	if !hidden.Revealing() || press(hidden, "tick", "tick", "tick").Revealing() {
		t.Error("three ticks reveal two turns and the end")
	}
	if press(s, "r").Shown != 0 {
		t.Error("r does not start the reveal again")
	}
	text = frame(press(s, "2"))
	for _, want := range []string{"Where does each model land?", "SAME END STATE", "100% ┤", "● small", "cost saved per task", "top right is best", "The box: at least 50% saved, and at least 75% of tasks ended the same.", "┊",
		"What does a task take?", "TURNS", "P95", "2.5", "$0.0002", "cost −90%", "more turns on 1 of 2"} {
		if !strings.Contains(text, want) {
			t.Errorf("the performance panel lacks %q:\n%s", want, text)
		}
	}
	// Too short for the chart: the table, and the chosen pass in full.
	short := Render(Resize(press(s, "2"), 120, 22), Screen{Columns: 120, Rows: 22, Paint: term.PlainPaint()})
	if strings.Contains(short, "Where does each model land?") || !strings.Contains(short, "cost                          −90%") {
		t.Errorf("a short screen:\n%s", short)
	}
	text = frame(press(s, "tab", "tab"))
	for _, want := range []string{"Does it finish, and say the same thing?", "ENDED WITH AN ANSWER", "ANSWER SAYS THE SAME", "answer says something else    1 of 2 judged", "To ask something else, set judge-question in ezswap.yaml."} {
		if !strings.Contains(text, want) {
			t.Errorf("the finish panel lacks %q:\n%s", want, text)
		}
	}
	if press(s, "3", "tab").Panel != PanelPath {
		t.Error("tab does not wrap to the first panel")
	}
	// Enter opens the first task the chosen pass ended differently.
	s = press(s, "enter")
	if s.View != ViewTask || s.Task != 1 {
		t.Fatalf("enter: view %d, task %d", s.View, s.Task)
	}
	text = frame(s)
	for _, want := range []string{
		"Task 2 of 2", "My key leaked.", "TURN 1", "TURN 3", "TURNS  TOKENS", "= same end state",
		"≠ never did page (rule 1)", "small   3 turns", "search  id A-1",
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

func TestVerdictMarksAndSentences(t *testing.T) {
	c := ctx{p: term.PlainPaint(), w: 100}
	for _, tc := range []struct {
		sum  report.TrajSummary
		want string
	}{
		{report.TrajSummary{Arm: report.TrajArm{Baseline: true}}, " "},
		{report.TrajSummary{Arm: report.TrajArm{Again: true}}, "○"},
		{report.TrajSummary{Kind: report.VerdictClose}, "●"},
		{report.TrajSummary{Kind: report.VerdictSwitch}, "✓"},
		{report.TrajSummary{Kind: report.VerdictDiffers}, "✕"},
		{report.TrajSummary{}, "?"},
	} {
		if got := verdictMark(c, tc.sum); got != tc.want {
			t.Errorf("verdictMark(%+v) = %q, want %q", tc.sum.Arm, got, tc.want)
		}
	}
	got := sentences("Same outcome: done, decided? Tone and length do not matter. No stop")
	if len(got) != 3 || got[0] != "Same outcome: done, decided?" || got[2] != "No stop" {
		t.Errorf("sentences: %q", got)
	}
}

func TestTOpensTheTasks(t *testing.T) {
	s := NewState(data(), 120, 34)
	if got := press(s, "t"); got.View != ViewTask {
		t.Errorf("t: view %d", got.View)
	}
	if !strings.Contains(frame(s), "t tasks") {
		t.Error("the footer does not name the key")
	}
}

func TestCEditsTheSettingsFile(t *testing.T) {
	d := data()
	s := NewState(d, 120, 34)
	if press(s, "c").EditConfig || strings.Contains(frame(s), "c config") {
		t.Error("with no settings file, c does nothing and is not offered")
	}
	d.ConfigPath = "ezswap.yaml"
	if !press(s, "c").EditConfig || !strings.Contains(frame(s), "c config") {
		t.Error("c does not ask for the editor")
	}
	// What the reload read is shown until the next key.
	d.Reload = func() string { return "Read ezswap.yaml again: close-percent 30." }
	m := Model{State: s, Paint: term.PlainPaint()}
	next, _ := m.Update(editedMsg{})
	m = next.(Model)
	if !strings.Contains(m.Frame(), "close-percent 30") {
		t.Errorf("the notice is not shown:\n%s", m.Frame())
	}
	if strings.Contains(frame(press(m.State, "down")), "close-percent 30") {
		t.Error("the notice outlives the next key")
	}
}
