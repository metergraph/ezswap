package providers

import (
	"encoding/json"
	"testing"

	"github.com/metergraph/ezswap/internal/types"
)

func stepCall() types.ReplayCall {
	system := "You are a support agent."
	return types.ReplayCall{
		Model:     "openai/gpt-5-mini",
		System:    &system,
		MaxTokens: 400,
		// Unused for a step: the recorded conversation is sent instead.
		Messages: []types.Message{{Role: "user", Content: "text turns only"}},
		Step: &types.AgentStep{
			Messages:   json.RawMessage(`[{"role":"user","content":"Where is A-1?"},{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup_order","arguments":"{\"order_id\":\"A-1\"}"}}]},{"role":"tool","tool_call_id":"c1","content":"shipped"}]`),
			Tools:      json.RawMessage(`[{"type":"function","function":{"name":"lookup_order","parameters":{"type":"object"}}}]`),
			ToolChoice: json.RawMessage(`"auto"`),
			ToolNames:  []string{"lookup_order"},
		},
	}
}

func TestAnAgentStepSendsItsConversationAndTools(t *testing.T) {
	body, err := json.Marshal(BuildPayload(stepCall(), PayloadOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"max_tokens":400,"messages":[{"content":"You are a support agent.","role":"system"},` +
		`{"role":"user","content":"Where is A-1?"},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup_order","arguments":"{\"order_id\":\"A-1\"}"}}]},` +
		`{"role":"tool","tool_call_id":"c1","content":"shipped"}],` +
		`"model":"openai/gpt-5-mini","tool_choice":"auto","tools":[{"type":"function","function":{"name":"lookup_order","parameters":{"type":"object"}}}]}`
	if string(body) != want {
		t.Errorf("body\n got %s\nwant %s", body, want)
	}
	if StepMessageCount(stepCall().Step) != 3 {
		t.Error("message count")
	}
}

func TestAnAgentStepsReplyIsItsNextAction(t *testing.T) {
	toolCalls := func(calls ...map[string]any) map[string]any {
		list := make([]any, len(calls))
		for i, c := range calls {
			list[i] = map[string]any{"id": "x", "type": "function", "function": c}
		}
		return map[string]any{"tool_calls": list}
	}
	h := provider(t, newScript(
		// A tool call wins over text beside it: the call is the action.
		ok(reply(str("Let me check."), toolCalls(map[string]any{"name": "lookup_order", "arguments": `{"order_id": "A-1"}`}), "tool_calls")),
		ok(reply(nil, toolCalls(
			map[string]any{"name": "page", "arguments": `{"rule": 1}`},
			map[string]any{"name": "lookup_order", "arguments": `{"order_id": "A-2"}`},
		), "tool_calls")),
		ok(reply(str("It shipped on Monday."), nil, "stop")),
		// Object arguments keep the reply's own key order.
		raw(200, []byte(`{"choices":[{"message":{"content":null,"tool_calls":[{"function":{"name":"refund","arguments":{"z":1,"a":2}}}]}}]}`)),
	), nil)
	for i, want := range []string{
		`{"tool":"lookup_order","arguments":{"lookup_order":{"order_id":"A-1"}}}`,
		`{"tool":"lookup_order + page","arguments":{"page":{"rule":1},"lookup_order":{"order_id":"A-2"}}}`,
		"It shipped on Monday.",
		`{"tool":"refund","arguments":{"refund":{"z":1,"a":2}}}`,
	} {
		result := complete(h, stepCall())
		if result.FromToolCall == nil || *result.FromToolCall != (i != 2) {
			t.Errorf("response kind for step %d", i)
		}
		if got := strOrNil(result.Output); got != want {
			t.Errorf("%d: output %s, want %s", i, got, want)
		}
	}
}

func TestParallelStepRestrictionSent(t *testing.T) {
	call := stepCall()
	call.Step.DisableParallel = true
	if BuildPayload(call, PayloadOptions{})["parallel_tool_calls"] != false {
		t.Fatal("step allowed parallel calls")
	}
}
