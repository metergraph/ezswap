package report

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/types"
)

// agentCall is one recorded call of a task: the tools it called (a name and
// its arguments as JSON), or an answer.
func agentCall(trace, model string, in, out, cost, ms float64, answer string, tools ...[2]string) types.CapturedCall {
	str := func(s string) *string { return &s }
	f := func(v float64) *float64 { return &v }
	call := types.CapturedCall{
		ID: trace + "-" + answer, TraceID: str(trace), Model: str(model), Part: str("agent"), Source: "raw",
		Request: map[string]any{"messages": []any{map[string]any{"role": "user", "content": "Task " + trace}},
			"tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "lookup", "parameters": map[string]any{"type": "object"}}}}},
		Response: types.CapturedResponse{Usage: &types.Usage{InputTokens: f(in), OutputTokens: f(out)}, CostUSD: f(cost), LatencyMs: f(ms)},
		Missing:  []string{},
	}
	if len(tools) == 0 {
		call.Response.Text = str(answer)
		return call
	}
	for _, tool := range tools {
		call.Response.ToolCalls = append(call.Response.ToolCalls, map[string]any{"name": tool[0], "arguments": tool[1]})
	}
	return call
}

func TestTrajectoriesCompareEachPassWithTheRecording(t *testing.T) {
	recorded := []types.CapturedCall{
		agentCall("a", "prod", 100, 10, 0.01, 1000, "", [2]string{"lookup", `{"id":"A"}`}, [2]string{"page", `{"rule":1,"note":"key was pasted"}`}),
		agentCall("a", "prod", 200, 20, 0.02, 2000, "Done."),
		agentCall("b", "prod", 100, 10, 0.01, 1000, "", [2]string{"lookup", `{"id":"B"}`}),
		agentCall("b", "prod", 100, 10, 0.01, 1000, "Found it."),
	}
	// The other model takes one more turn on task a and gets to the same
	// page call, worded differently. On task b it refunds, which the
	// recording never did. It never ran task c, and task d is its own.
	other := []types.CapturedCall{
		agentCall("a", "small", 50, 5, 0.001, 300, "", [2]string{"lookup", `{"id":"A"}`}),
		agentCall("a", "small", 60, 5, 0.001, 300, "", [2]string{"page", `{"note":"leaked key","rule":1}`}),
		agentCall("a", "small", 70, 5, 0.001, 300, "All set."),
		agentCall("b", "small", 50, 5, 0.001, 300, "", [2]string{"refund", `{"id":"B","amount":20}`}),
		agentCall("b", "small", 50, 5, 0.001, 300, "Refunded."),
		agentCall("d", "small", 50, 5, 0.001, 300, "Hello."),
	}
	passes := []ArmCalls{
		{Arm: TrajArm{ID: "recorded", Label: "prod", Model: "prod"}, Calls: recorded},
		{Arm: TrajArm{ID: "t1", Label: "small", Model: "small"}, Calls: other},
	}
	// Only page and refund change anything: a lookup is not an end state.
	got := BuildTrajectories(passes, []string{"page", "refund"}, nil)
	if got.Agent != "agent" || len(got.Tasks) != 2 || len(got.Arms) != 2 || !got.Arms[0].Baseline || got.Arms[1].Baseline {
		t.Fatalf("%+v", got)
	}
	a, b := got.Tasks[0], got.Tasks[1]
	if a.ID != "a" || a.Text != "Task a" || len(a.Runs) != 2 {
		t.Fatalf("task a: %+v", a)
	}
	base, run := a.Runs["recorded"], a.Runs["t1"]
	if len(base.Turns) != 2 || !base.Finished || base.Tokens != 330 || *base.CostUSD != 0.03 || base.LatencyMs != 3000 {
		t.Errorf("the recording of a: %+v", base)
	}
	if len(base.Effects) != 1 || base.Effects[0] != "page (rule 1)" {
		t.Errorf("the recording's end state: %v", base.Effects)
	}
	if len(run.Turns) != 3 || !run.Same || len(run.Missing)+len(run.Extra) != 0 {
		t.Errorf("one more turn, the same end state: %+v", run)
	}
	if other := b.Runs["t1"]; other.Same || len(other.Missing) != 0 || len(other.Extra) != 1 || other.Extra[0] != "refund (amount 20, id B)" {
		t.Errorf("task b ends with a refund the recording never made: %+v", other)
	}
	// Task a leaves the recorded path at turn 1 (no page) and comes back to
	// the same end; task b leaves at turn 1 and ends with something more.
	if run.Diverged != 1 || base.Diverged != 0 || run.Ending != EndAnswer {
		t.Errorf("where a left the path: %d, the recording %d, ending %q", run.Diverged, base.Diverged, run.Ending)
	}
	if s := got.Summary[1]; s.OnPath != 0 || s.Returned != 1 || s.Added != 1 || s.Missed != 0 || s.Changed != 0 || s.MoreTurns != 1 || s.Endings[EndAnswer] != 2 {
		t.Errorf("the other model's path: %+v", s)
	}
	if got.OnPathAt("t1", 1) != 0 || got.MaxTurns() != 3 {
		t.Errorf("on the path after turn 1: %d, longest run %d", got.OnPathAt("t1", 1), got.MaxTurns())
	}
	// Two answers to compare; a verdict on one is counted, and the pair is
	// not asked for again.
	pairs := AnswerPairs(got)
	if len(pairs) != 2 || pairs[0].Baseline != "Done." || pairs[0].Answer != "All set." || pairs[0].Request != "Task a" {
		t.Fatalf("answers for the judge: %+v", pairs)
	}
	same := 0.2
	got.Tasks[pairs[0].Task].Runs[pairs[0].Arm].AnswerPDifferent = &same
	Derive(got)
	if s := got.Summary[1]; s.Judged != 1 || s.AnswersSame != 1 || len(AnswerPairs(got)) != 1 {
		t.Errorf("after one verdict: %+v", s)
	}
	sum := got.Summary[1]
	if sum.Ran != 2 || sum.Same != 1 || sum.Finished != 2 || sum.Turns != 2.5 || sum.Tokens != (195+110)/2.0 || *sum.CostUSD != 0.0025 || sum.LatencyMs != 750 {
		t.Errorf("the other model across both tasks: %+v", sum)
	}
	if got.Summary[0].Turns != 2 || got.Summary[0].Ran != 2 {
		t.Errorf("the recording: %+v", got.Summary[0])
	}
	// With no effect tools named, every tool call counts, so the extra
	// lookup-free path on b and nothing else differs on a.
	all := BuildTrajectories(passes, nil, nil)
	if !all.Tasks[0].Runs["t1"].Same || all.Tasks[1].Runs["t1"].Same {
		t.Errorf("every tool as an effect: %+v %+v", all.Tasks[0].Runs["t1"], all.Tasks[1].Runs["t1"])
	}
	if missing := all.Tasks[1].Runs["t1"].Missing; len(missing) != 1 || missing[0] != "lookup (id B)" {
		t.Errorf("the lookup the other model never made: %v", missing)
	}
}

func TestARunThatStopsBeforeAnAnswerIsNotACleanEnding(t *testing.T) {
	cut := agentCall("a", "small", 50, 5, 0.001, 300, "Half an ans")
	reason := "length"
	cut.Response.FinishReason = &reason
	passes := []ArmCalls{
		{Arm: TrajArm{ID: "recorded"}, Calls: []types.CapturedCall{agentCall("a", "prod", 1, 1, 0, 1, "Done."), agentCall("b", "prod", 1, 1, 0, 1, "Done.")}},
		{Arm: TrajArm{ID: "t1"}, Calls: []types.CapturedCall{cut, agentCall("b", "small", 1, 1, 0, 1, "", [2]string{"lookup", `{"id":"B"}`})}},
	}
	got := BuildTrajectories(passes, nil, nil)
	if e := got.Summary[1].Endings; e[EndCut] != 1 || e[EndNoAnswer] != 1 || e[EndAnswer] != 0 {
		t.Errorf("endings: %v", e)
	}
	if got.Summary[0].Endings[EndAnswer] != 2 {
		t.Errorf("the recording's endings: %v", got.Summary[0].Endings)
	}
}

func TestRerunVerdictCloseUsesTheSetShare(t *testing.T) {
	// 12 tasks. The recorded model run again ends all the same; the other
	// pass ends 6 differently: beyond noise, and half its tasks.
	tr := &Trajectories{Arms: []TrajArm{{ID: "recorded", Baseline: true}, {ID: "again", Again: true}, {ID: "t1", Label: "small"}}}
	for i := 0; i < 12; i++ {
		tr.Tasks = append(tr.Tasks, TrajTask{ID: fmt.Sprint(i), Runs: map[string]*Trajectory{
			"recorded": {Same: true, Finished: true}, "again": {Same: true, Finished: true}, "t1": {Same: i >= 6, Finished: true},
		}})
	}
	tr.Summary = []TrajSummary{{Arm: tr.Arms[0], Ran: 12, Same: 12}, {Arm: tr.Arms[1], Ran: 12, Same: 12}, {Arm: tr.Arms[2], Ran: 12, Same: 6}}
	kind := func(percent *float64) string {
		tr.ClosePercent = percent
		rerunVerdicts(tr)
		return tr.Summary[2].Kind
	}
	half, none := 50.0, 0.0
	if got := kind(nil); got != VerdictDiffers {
		t.Errorf("at the default 25%%, 6 of 12 is %q", got)
	}
	if got := kind(&half); got != VerdictClose || !strings.Contains(tr.Summary[2].Verdict, "within the 50% counted as close") {
		t.Errorf("at 50%%, 6 of 12 is %q: %s", got, tr.Summary[2].Verdict)
	}
	if got := kind(&none); got != VerdictDiffers {
		t.Errorf("at 0%%, nothing is close: %q", got)
	}
}

func TestTargetAndSaved(t *testing.T) {
	cost := func(v float64) *float64 { return &v }
	tr := &Trajectories{Summary: []TrajSummary{{Arm: TrajArm{Baseline: true}, CostUSD: cost(0.01)}, {CostUSD: cost(0.002)}, {}}}
	if saving, same := tr.Target(); saving != 50 || same != 75 {
		t.Errorf("default target: %v, %v", saving, same)
	}
	tr.MinSavingPercent, tr.ClosePercent = cost(80), cost(10)
	if saving, same := tr.Target(); saving != 80 || same != 90 {
		t.Errorf("set target: %v, %v", saving, same)
	}
	if saved, ok := tr.Saved(tr.Summary[1]); !ok || math.Abs(saved-80) > 1e-9 {
		t.Errorf("saved: %v, %v", saved, ok)
	}
	if _, ok := tr.Saved(tr.Summary[2]); ok {
		t.Error("a pass with no cost has no saving")
	}
}

func TestSameEndStateNeedsBothRunsToFinish(t *testing.T) {
	str := func(s string) *string { return &s }
	lookup := [2]string{"lookup", `{"id":"A"}`}
	// Both stop part way through the tool loop, with the same calls made.
	recorded := []types.CapturedCall{agentCall("a", "prod", 1, 1, 0, 1, "", lookup)}
	other := []types.CapturedCall{agentCall("a", "small", 1, 1, 0, 1, "", lookup)}
	got := BuildTrajectories([]ArmCalls{{Arm: TrajArm{ID: "recorded"}, Calls: recorded}, {Arm: TrajArm{ID: "t1"}, Calls: other}}, nil, nil)
	if run := got.Tasks[0].Runs["t1"]; run.Same || run.Finished {
		t.Errorf("two unfinished runs are not the same end state: %+v", run)
	}
	// A reply cut off at the output limit is not an answer.
	cut := agentCall("a", "small", 1, 1, 0, 1, "Half a rep")
	cut.Response.FinishReason = str("length")
	full := agentCall("a", "prod", 1, 1, 0, 1, "A whole reply.")
	got = BuildTrajectories([]ArmCalls{{Arm: TrajArm{ID: "recorded"}, Calls: []types.CapturedCall{full}}, {Arm: TrajArm{ID: "t1"}, Calls: []types.CapturedCall{cut}}}, nil, nil)
	if run := got.Tasks[0].Runs["t1"]; run.Same || run.Finished || run.Ending != EndCut {
		t.Errorf("a cut-off reply counted as finished: %+v", run)
	}
}

func TestEffectsKeepTheirJSONTypes(t *testing.T) {
	call := func(arguments string) RunCall { return RunCall{Tool: "refund", Arguments: json.RawMessage(arguments)} }
	for _, pair := range [][2]string{
		{`{"id":"123"}`, `{"id":123}`},
		{`{"owner":null}`, `{"owner":""}`},
		{`{"ok":"true"}`, `{"ok":true}`},
	} {
		if a, b := effectOf(call(pair[0])), effectOf(call(pair[1])); a == b {
			t.Errorf("%s and %s are one effect: %q", pair[0], pair[1], a)
		}
	}
	if got := effectOf(call(`{"team":"billing","amount":20}`)); got != "refund (amount 20, team billing)" {
		t.Errorf("an ordinary string lost its plain form: %q", got)
	}
}

func TestTasksWithoutATraceIDAreKeyedByTheFirstUserInput(t *testing.T) {
	// OpenAI Responses requests carry "input", which the step reader does
	// not read: two tasks must still be two tasks.
	responses := func(text string) types.CapturedCall {
		call := agentCall("x", "prod", 1, 1, 0, 1, "Done.")
		call.TraceID = nil
		call.Request = map[string]any{"input": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}}}},
			"tools": []any{map[string]any{"type": "function", "name": "lookup"}}}
		return call
	}
	got := BuildTrajectories([]ArmCalls{{Arm: TrajArm{ID: "recorded"}, Calls: []types.CapturedCall{responses("Refund order 1"), responses("Where is order 2?")}}}, nil, nil)
	if len(got.Tasks) != 2 {
		t.Fatalf("two tasks became %d", len(got.Tasks))
	}
	if firstUserInput(map[string]any{"input": "plain"}) != "plain" || firstUserInput(map[string]any{"messages": []any{}}) != "" {
		t.Error("firstUserInput")
	}
}

func TestAnAnswerThatIsJSONNamingAToolIsStillAnAnswer(t *testing.T) {
	answer := agentCall("a", "prod", 1, 1, 0, 1, `{"tool":"lookup","arguments":{"id":"A"}}`)
	got := BuildTrajectories([]ArmCalls{{Arm: TrajArm{ID: "recorded"}, Calls: []types.CapturedCall{answer}}}, nil, nil)
	run := got.Tasks[0].Runs["recorded"]
	if !run.Finished || len(run.Effects) != 0 || len(run.Turns[0].Act.Calls) != 0 || run.Answer() == "" {
		t.Errorf("a text answer was read as a tool call: %+v", run)
	}
}

func TestAPassThatMissedTasksGetsNoVerdictOfAgreement(t *testing.T) {
	tr := &Trajectories{Arms: []TrajArm{{ID: "recorded", Baseline: true}, {ID: "again", Again: true}, {ID: "t1"}}}
	for i := 0; i < 4; i++ {
		runs := map[string]*Trajectory{"recorded": {Same: true, Finished: true}, "again": {Same: true, Finished: true}}
		if i == 0 {
			runs["t1"] = &Trajectory{Same: true, Finished: true}
		}
		tr.Tasks = append(tr.Tasks, TrajTask{ID: fmt.Sprint(i), Runs: runs})
	}
	tr.Summary = []TrajSummary{{Arm: tr.Arms[0], Ran: 4, Same: 4}, {Arm: tr.Arms[1], Ran: 4, Same: 4}, {Arm: tr.Arms[2], Ran: 1, Same: 1}}
	rerunVerdicts(tr)
	if s := tr.Summary[2]; s.Kind != VerdictUnknown || !strings.Contains(s.Verdict, "Ran 1 of the 4 recorded tasks") {
		t.Errorf("%q: %s", s.Kind, s.Verdict)
	}
}

func TestAToolNamedAnswerIsStillATool(t *testing.T) {
	call := agentCall("a", "prod", 1, 1, 0, 1, "", [2]string{"answer", `{"id":"A"}`})
	got := BuildTrajectories([]ArmCalls{{Arm: TrajArm{ID: "recorded"}, Calls: []types.CapturedCall{call}}}, nil, nil)
	run := got.Tasks[0].Runs["recorded"]
	if run.Finished || len(run.Effects) != 1 || len(run.Turns[0].Act.Calls) != 1 {
		t.Errorf("a tool named answer was read as text: %+v", run)
	}
}
