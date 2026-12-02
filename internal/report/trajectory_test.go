package report

import (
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
