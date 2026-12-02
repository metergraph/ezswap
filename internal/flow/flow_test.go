package flow

import (
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/report/term"
)

func samplePlan() Plan {
	parts := []PartRow{
		{Name: "route-ticket", Source: "name", Cases: 48, Compared: "2 fields"},
		{Name: "draft-reply", Source: "name", Cases: 48, Compared: "free text", FreeText: true},
	}
	p := NewPlan("ezswap-out/traces.jsonl", "step 2 of 3", parts, Choice{Models: []string{"anthropic/claude-haiku-5.5", "openai/gpt-5.4-nano"}, Endpoint: "vercel", PerPart: 40})
	p.Width = 90
	p.Preview = Preview{Calls: 400, ExpectedUSD: 0.44, UpperUSD: 0.92, BudgetUSD: 5}
	return p
}

func keys(p Plan, ks ...string) (Plan, bool) {
	changed := false
	for _, k := range ks {
		var c bool
		p, c = ReducePlan(p, k)
		changed = changed || c
	}
	return p, changed
}

func TestPlanStartsOnTheModels(t *testing.T) {
	p := samplePlan()
	if r := p.rows()[p.Cursor]; r.kind != rowModel {
		t.Fatalf("cursor on %d", r.kind)
	}
	if len(p.Choice.Parts) != 2 || !p.Ready() {
		t.Fatalf("%+v ready %v", p.Choice, p.Ready())
	}
	frame := strings.Join(PlanFrame(p, term.PlainPaint(), false), "\n")
	for _, want := range []string{"step 2 of 3", "Analyze", "PARTS", "route-ticket", "40 of 48 cases", "2 fields", "MODELS TO TRY", "anthropic/claude-haiku-5.5", "Endpoint", "vercel", "Cases per part", "40", "Judge free text", "Run the map", "400 calls. Expected $0.44, at most $0.92. Budget $5.00."} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame lacks %q:\n%s", want, frame)
		}
	}
}

func TestPlanChoices(t *testing.T) {
	p := samplePlan()
	// Untick the first model.
	p, changed := keys(p, " ")
	if !changed || len(p.Choice.Models) != 1 || p.Choice.Models[0] != "openai/gpt-5.4-nano" {
		t.Fatalf("models %v changed %v", p.Choice.Models, changed)
	}
	// Untick both: not ready.
	p, _ = keys(p, "down", " ")
	if p.Ready() {
		t.Error("ready with no model")
	}
	// Add a model by name.
	p, changed = keys(p, "down", "enter", "o", "p", "e", "n", "a", "i", "/", "x", "backspace", "m", "enter")
	if !changed || p.Typing || p.AllModels[2] != "openai/m" || len(p.Choice.Models) != 1 {
		t.Fatalf("added %v chosen %v typing %v", p.AllModels, p.Choice.Models, p.Typing)
	}
	// Endpoint cycles; cases per part stay between 10 and 200.
	p, _ = keys(p, "down", "right")
	if p.Choice.Endpoint != "openai" {
		t.Errorf("endpoint %s", p.Choice.Endpoint)
	}
	p, _ = keys(p, "left", "left")
	if p.Choice.Endpoint != "openrouter" {
		t.Errorf("endpoint %s", p.Choice.Endpoint)
	}
	p, _ = keys(p, "down")
	for i := 0; i < 30; i++ {
		p, _ = keys(p, "right")
	}
	if p.Choice.PerPart != 200 {
		t.Errorf("per part %d", p.Choice.PerPart)
	}
	// The judge row exists while a free-text part is chosen.
	p, _ = keys(p, "down", " ")
	if !p.Choice.Judge {
		t.Error("judge not toggled")
	}
	p, _ = keys(p, "home", "down", " ")
	if len(p.Choice.Parts) != 1 {
		t.Fatalf("parts %v", p.Choice.Parts)
	}
	for _, r := range p.rows() {
		if r.kind == rowJudge {
			t.Error("judge row without a free-text part")
		}
	}
	// r runs from anywhere once ready; q cancels.
	if done, _ := keys(p, "r"); !done.Done {
		t.Error("r did not run")
	}
	p.Preview.Err = "Unknown model."
	if done, _ := keys(p, "r"); done.Done {
		t.Error("ran with an error in the estimate")
	}
	if c, _ := keys(p, "q"); !c.Cancel {
		t.Error("q did not cancel")
	}
}

func TestPlanFrameFitsAndCleans(t *testing.T) {
	p := samplePlan()
	p.AllModels = append(p.AllModels, "evil\x1b]0;pwned\x07/model")
	p.Preview.Unpriced = []string{"evil\x1b]0;pwned\x07/model"}
	for _, ascii := range []bool{false, true} {
		for _, l := range PlanFrame(p, term.PlainPaint(), ascii) {
			if term.Width(l) > 90 {
				t.Errorf("line wider than 90: %q", l)
			}
			if strings.Contains(l, "\x1b]") || strings.Contains(l, "\x07") {
				t.Fatal("an escape reached the frame")
			}
			if ascii {
				for _, r := range l {
					if r > 0x7e {
						t.Fatalf("ASCII frame holds %q", l)
					}
				}
			}
		}
	}
}

func TestMenu(t *testing.T) {
	m := NewMenu("step 1 of 3", "Start", []string{"What would you like to do?"}, []Item{
		{Title: "Open a finished map", Disabled: "(no run.json here)"},
		{Title: "Record my app", Detail: "Start a local proxy."},
		{Title: "Map a trace file", Prompt: "Trace file:", Value: "ezswap-out/traces.jsonl"},
	})
	m.Width = 90
	if m.Cursor != 1 {
		t.Fatalf("cursor %d", m.Cursor)
	}
	if up := ReduceMenu(m, "up"); up.Cursor != 1 {
		t.Error("moved onto a disabled item")
	}
	m = ReduceMenu(m, "down")
	m = ReduceMenu(m, "enter")
	if !m.Editing || m.Value != "ezswap-out/traces.jsonl" || m.Chosen != -1 {
		t.Fatalf("%+v", m)
	}
	for _, k := range []string{"backspace", "backspace", "backspace", "backspace", "backspace", "x", "t"} {
		m = ReduceMenu(m, k)
	}
	m = ReduceMenu(m, "enter")
	if m.Chosen != 2 || m.Value != "ezswap-out/traces.xt" {
		t.Fatalf("chosen %d value %q", m.Chosen, m.Value)
	}
	n := NewMenu("", "Start", nil, m.Items)
	if n = ReduceMenu(n, "2"); n.Chosen != 1 {
		t.Errorf("a number did not choose: %d", n.Chosen)
	}
	if n = ReduceMenu(NewMenu("", "x", nil, m.Items), "1"); n.Chosen != -1 {
		t.Error("a number chose a disabled item")
	}
	m.Width = 90
	frame := strings.Join(MenuFrame(m, term.PlainPaint(), true), "\n")
	for _, want := range []string{"step 1 of 3", "Start", "1  Open a finished map  (no run.json here)", "> 3  Map a trace file"} {
		if !strings.Contains(frame, want) {
			t.Errorf("menu lacks %q:\n%s", want, frame)
		}
	}
}

func objectivePlan(pinned []string, tick bool) Plan {
	parts := []PartRow{{Name: "route-ticket", Cases: 48, Compared: "2 fields"}, {Name: "draft-reply", Cases: 48, Compared: "judged: free text", FreeText: true}}
	objectives := []Objective{
		{Key: "cost", Label: "Reduce cost", Detail: "models that cost less than prod/own", Models: []string{"a/small", "b/small"}},
		{Key: "quality", Label: "Improve quality", Detail: "models that cost more than prod/own", Models: []string{"a/large"}, Judge: true},
		{Key: "latest", Label: "Try the latest models", Detail: "the newest model from each provider", Models: []string{"b/new", "a/small"}},
	}
	p := NewPlan("ezswap-out/traces.jsonl", "step 2 of 3", parts, Choice{Models: pinned, Endpoint: "vercel", PerPart: 40}).
		WithObjectives(objectives, pinned, tick, "")
	p.Width = 100
	return p
}

func TestObjectiveChoosesTheModels(t *testing.T) {
	// No model of the person's own: each objective's suggestions are ticked.
	p := objectivePlan(nil, true)
	if p.Choice.Objective != "cost" || strings.Join(p.Choice.Models, " ") != "a/small b/small" || p.Choice.Judge {
		t.Fatalf("start: %+v", p.Choice)
	}
	if p.rows()[p.Cursor].kind != rowObjective {
		t.Errorf("the cursor does not start on the objective")
	}
	frame := strings.Join(PlanFrame(p, term.PlainPaint(), true), "\n")
	for _, want := range []string{"OBJECTIVE", "> < Reduce cost >  models that cost less than prod/own", "[x] a/small"} {
		if !strings.Contains(frame, want) {
			t.Errorf("plan lacks %q:\n%s", want, frame)
		}
	}
	p, changed := ReducePlan(p, "right")
	if !changed || p.Choice.Objective != "quality" || strings.Join(p.Choice.Models, " ") != "a/large" || !p.Choice.Judge {
		t.Fatalf("quality: changed %v %+v", changed, p.Choice)
	}
	// Leaving the objective that turned the judge on turns it off again.
	p, _ = ReducePlan(p, "right")
	if p.Choice.Objective != "latest" || strings.Join(p.Choice.Models, " ") != "b/new a/small" || p.Choice.Judge {
		t.Fatalf("latest: %+v", p.Choice)
	}
	p, _ = ReducePlan(p, "right")
	if p.Choice.Objective != "cost" {
		t.Errorf("right from the last objective went to %q", p.Choice.Objective)
	}
	if p, _ = ReducePlan(p, "left"); p.Choice.Objective != "latest" {
		t.Errorf("left from the first objective went to %q", p.Choice.Objective)
	}
}

func TestObjectiveKeepsThePersonsModels(t *testing.T) {
	// Models from the settings file stay ticked; suggestions are offered
	// unticked, and one already pinned is not listed twice.
	p := objectivePlan([]string{"a/small", "own/model"}, false)
	if strings.Join(p.AllModels, " ") != "a/small own/model b/small" || strings.Join(p.Choice.Models, " ") != "a/small own/model" {
		t.Fatalf("start: all %v chosen %v", p.AllModels, p.Choice.Models)
	}
	// Untick one, type one in, then change the objective: both are kept
	// as the person left them.
	p.Cursor = p.firstRow(rowModel)
	p, _ = ReducePlan(p, " ")
	p.Cursor = p.firstRow(rowAddModel)
	p, _ = ReducePlan(p, "enter")
	for _, k := range []string{"z", "/", "m", "enter"} {
		p, _ = ReducePlan(p, k)
	}
	p.Cursor = p.firstRow(rowObjective)
	p, _ = ReducePlan(p, "right")
	if strings.Join(p.AllModels, " ") != "a/small own/model z/m a/large" || strings.Join(p.Choice.Models, " ") != "own/model z/m" {
		t.Fatalf("after quality: all %v chosen %v", p.AllModels, p.Choice.Models)
	}
	// A judge the person turned on stays on when the objective changes.
	p.Cursor = p.firstRow(rowJudge)
	p, _ = ReducePlan(p, " ")
	p, _ = ReducePlan(p, " ")
	p.Cursor = p.firstRow(rowObjective)
	p, _ = ReducePlan(p, "right")
	if !p.Choice.Judge {
		t.Errorf("the judge the person turned on was turned off")
	}
}

func TestObjectiveJudgeFollowsTheChosenParts(t *testing.T) {
	// Deselect the free-text part, choose the objective that judges, then
	// select the part again: the judge comes on with it.
	p := objectivePlan(nil, true)
	freeText := p.firstRow(rowPart) + 1
	p.Cursor = freeText
	p, _ = ReducePlan(p, " ")
	p.Cursor = p.firstRow(rowObjective)
	p, _ = ReducePlan(p, "right")
	if p.Choice.Objective != "quality" || p.Choice.Judge {
		t.Fatalf("no free-text part chosen, yet: %+v", p.Choice)
	}
	p.Cursor = freeText
	p, changed := ReducePlan(p, " ")
	if !p.Choice.Judge || !changed {
		t.Fatalf("the free-text part came back without the judge: changed %v %+v", changed, p.Choice)
	}
	// Deselecting it again turns the objective's judge off.
	if p, _ = ReducePlan(p, " "); p.Choice.Judge {
		t.Errorf("the judge stayed on with no free-text part")
	}
	// A judge the person turned off stays off when the part comes back.
	p, _ = ReducePlan(p, " ")
	p.Cursor = p.firstRow(rowJudge)
	p, _ = ReducePlan(p, " ")
	p.Cursor = freeText
	p, _ = keys(p, " ", " ")
	if p.Choice.Judge {
		t.Errorf("the judge the person turned off came back on")
	}
}

func TestPlanWithoutObjectivesHasNoObjectiveRow(t *testing.T) {
	p := NewPlan("t.jsonl", "", []PartRow{{Name: "p", Cases: 20}}, Choice{Models: []string{"a/one"}}).WithObjectives(nil, nil, false, "")
	if p.firstRow(rowObjective) != 0 || p.rows()[0].kind == rowObjective {
		t.Errorf("an objective row without objectives")
	}
	if strings.Contains(strings.Join(PlanFrame(p, term.PlainPaint(), true), "\n"), "OBJECTIVE") {
		t.Errorf("OBJECTIVE shown without objectives")
	}
}

func TestMenuWrapsAValueTooLongForTheLine(t *testing.T) {
	long := "uv run --quiet --no-project --with openai python agent.py --base-url http://127.0.0.1:8787/v1 --model anthropic/claude-sonnet-5.5 --workers 6"
	m := NewMenu("", "Start", nil, []Item{{Title: "Rerun", Prompt: "Command that runs your agent:", Value: long}})
	m.Width = 80
	m = ReduceMenu(m, "enter")
	text := strings.Join(MenuFrame(m, term.PlainPaint(), false), "\n")
	if strings.Contains(text, "…") || !strings.Contains(text, "--workers 6") || !strings.Contains(text, "anthropic/claude-sonnet-5.5") {
		t.Errorf("the command is cut off:\n%s", text)
	}
	// A short value stays on the prompt's line.
	short := NewMenu("", "Start", nil, []Item{{Title: "Open", Prompt: "Run file:", Value: "run.json"}})
	short.Width = 80
	if text := strings.Join(MenuFrame(ReduceMenu(short, "enter"), term.PlainPaint(), false), "\n"); !strings.Contains(text, "Run file: run.json") {
		t.Errorf("a short value moved:\n%s", text)
	}
}
