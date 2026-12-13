package cases

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/types"
)

func prepareStepCase(t *testing.T, request string, edit ...func(*types.CapturedCall)) types.Case {
	t.Helper()
	return PrepareCase(captured(j(t, request), edit...), PrepareCaseOptions{AgentSteps: true})
}

const offeredTools = `"tools": [
	{"type": "function", "function": {"name": "lookup_order", "description": "Read an order.", "parameters": {"type": "object", "properties": {"order_id": {"type": "string"}}}}},
	{"type": "function", "function": {"name": "refund", "parameters": {"type": "object", "properties": {"z": {"type": "number"}, "a": {"type": "string"}}}}}
]`

func TestOpenAIChatToolHistoryIsAnAgentStep(t *testing.T) {
	kase := prepareStepCase(t, `{"messages": [
		{"role": "system", "content": "You are a support agent."},
		{"role": "user", "content": "Where is order A-1?"},
		{"role": "assistant", "content": null, "tool_calls": [{"id": "c1", "type": "function", "function": {"name": "lookup_order", "arguments": "{\"order_id\": \"A-1\"}"}}]},
		{"role": "tool", "tool_call_id": "c1", "content": "{\"status\": \"shipped\"}"}
	], `+offeredTools+`}`, func(c *types.CapturedCall) {
		c.Response.Text = nil
		c.Response.ToolCalls = []any{j(t, `{"id": "c2", "type": "function", "function": {"name": "refund", "arguments": "{\"z\": 5, \"a\": \"A-1\"}"}}`)}
	})
	equal(t, reason(kase), "")
	equal(t, kase.Fidelity, "full")
	equal(t, str(kase.System), "You are a support agent.")
	equal(t, kase.Messages, []types.Message{{Role: "user", Content: "Where is order A-1?"}}, "text turns, for previews")
	if kase.Step == nil {
		t.Fatal("not a step")
	}
	equal(t, string(kase.Step.Messages), `[{"role":"user","content":"Where is order A-1?"},`+
		`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup_order","arguments":"{\"order_id\":\"A-1\"}"}}]},`+
		`{"role":"tool","tool_call_id":"c1","content":"{\"status\": \"shipped\"}"}]`)
	equal(t, kase.Step.ToolNames, []string{"lookup_order", "refund"})
	equal(t, string(kase.Step.ToolChoice), `"auto"`)
	if !strings.Contains(string(kase.Step.Tools), `"properties":{"z":{"type":"number"},"a":{"type":"string"}}`) {
		t.Errorf("the schema lost production's key order: %s", kase.Step.Tools)
	}
	equal(t, kase.Step.Action, "refund")
	equal(t, str(kase.Production.Output), `{"tool":"refund","arguments":{"refund":{"z":5,"a":"A-1"}}}`)
}

func TestOfferedToolsWithNoHistoryIsTheFirstStep(t *testing.T) {
	kase := prepareStepCase(t, `{"messages": [{"role": "user", "content": "Hi"}], `+offeredTools+`}`)
	equal(t, reason(kase), "")
	equal(t, kase.Missing, []string{}, "the tools are offered, so nothing is missing")
	equal(t, kase.Step.Action, types.AnswerAction)
	equal(t, str(kase.Production.Output), "Production answer.")
	// Without the option the same call is replayed without its tools, as before.
	plain := prepare(j(t, `{"messages": [{"role": "user", "content": "Hi"}], `+offeredTools+`}`))
	if plain.Step != nil || len(plain.Missing) != 1 || plain.Missing[0] != ToolsNotOffered {
		t.Errorf("without the option: %+v", plain)
	}
}

func TestAnthropicAndOpenTelemetryHistoriesReadTheSame(t *testing.T) {
	want := `[{"role":"user","content":"Where is order A-1?"},` +
		`{"role":"assistant","content":"Checking.","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup_order","arguments":"{\"order_id\":\"A-1\"}"}}]},` +
		`{"role":"tool","tool_call_id":"c1","content":"shipped"},` +
		`{"role":"user","content":"Thanks, and A-2?"}]`
	anthropic := prepareStepCase(t, `{"system": "S", "messages": [
		{"role": "user", "content": "Where is order A-1?"},
		{"role": "assistant", "content": [{"type": "thinking", "thinking": "hm"}, {"type": "text", "text": "Checking."}, {"type": "tool_use", "id": "c1", "name": "lookup_order", "input": {"order_id": "A-1"}}]},
		{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "c1", "content": [{"type": "text", "text": "shipped"}]}, {"type": "text", "text": "Thanks, and A-2?"}]}
	], "tools": [{"name": "lookup_order", "description": "Read an order.", "input_schema": {"type": "object"}}], "tool_choice": {"type": "any"}}`)
	equal(t, reason(anthropic), "")
	equal(t, string(anthropic.Step.Messages), want)
	equal(t, string(anthropic.Step.ToolChoice), `"required"`)
	equal(t, string(anthropic.Step.Tools), `[{"type":"function","function":{"name":"lookup_order","description":"Read an order.","parameters":{"type":"object"}}}]`)

	otel := prepareStepCase(t, `{"messages": [
		{"role": "user", "parts": [{"type": "text", "content": "Where is order A-1?"}]},
		{"role": "assistant", "parts": [{"type": "text", "content": "Checking."}, {"type": "tool_call", "id": "c1", "name": "lookup_order", "arguments": {"order_id": "A-1"}}]},
		{"role": "tool", "parts": [{"type": "tool_call_response", "id": "c1", "response": "shipped"}]},
		{"role": "user", "parts": [{"type": "text", "content": "Thanks, and A-2?"}]}
	], "tools": [{"type": "function", "name": "lookup_order", "parameters": {"type": "object"}}]}`)
	equal(t, reason(otel), "")
	equal(t, string(otel.Step.Messages), want)
}

func TestStepsThatCannotBeReplayedKeepAReason(t *testing.T) {
	for request, want := range map[string]string{
		// Tool calls in the conversation and no definition to offer.
		`{"messages": [{"role": "user", "content": "x"}, {"role": "assistant", "tool_calls": [{"id": "1", "function": {"name": "f", "arguments": "{}"}}]}, {"role": "tool", "tool_call_id": "1", "content": "r"}]}`: "tool_history",
		// Shapes not read yet.
		`{"input": [{"type": "function_call", "name": "f", "arguments": "{}"}, {"type": "function_call_output", "output": "r"}], ` + offeredTools + `}`: "tool_history",
		// A tool the provider runs itself.
		`{"messages": [{"role": "user", "content": "x"}], "tools": [{"type": "computer_20250124", "name": "computer"}, {"type": "bash_20250124"}]}`:    "tool_definitions_not_offered",
		`{"messages": [{"role": "user", "content": "x"}], "tool_choice": {"type": "function", "function": {"name": "missing"}}, ` + offeredTools + `}`: "tool_definitions_not_offered",
		// The conversation ends with the model's own turn.
		`{"messages": [{"role": "user", "content": "x"}, {"role": "assistant", "content": "y"}], ` + offeredTools + `}`:                                 "last_turn_not_user",
		`{"messages": [{"role": "user", "content": [{"type": "image_url", "image_url": {"url": "https://example.com/a.png"}}]}], ` + offeredTools + `}`: "unsupported_content",
		`{"messages": [{"role": "user", "content": "` + strings.Repeat("x", MaxStepInputBytes) + `"}], ` + offeredTools + `}`:                           "input_too_large",
	} {
		equal(t, reason(prepareStepCase(t, request)), want, request[:min(len(request), 120)])
	}
}

func TestStepActionNamesTheFirstToolAndKeysArgumentsByTool(t *testing.T) {
	output, action := StepAction(j(t, `[
		{"function": {"name": "page", "arguments": "{\"rule\": 1}"}},
		{"type": "tool_use", "name": "lookup", "input": {"id": "A"}},
		{"name": "lookup", "arguments": "not json"}
	]`), s("ignored when a tool is called"))
	equal(t, action, "page")
	equal(t, str(output), `{"tool":"lookup + lookup + page","arguments":{"page":{"rule":1},"lookup":{"id":"A"},"lookup#2":"not json"}}`)
	var decoded map[string]any
	if json.Unmarshal([]byte(*output), &decoded) != nil {
		t.Fatal("the action is not JSON")
	}
	text, action := StepAction(nil, s("Done."))
	equal(t, action, types.AnswerAction)
	equal(t, str(text), "Done.")
}

func TestParallelStepRestrictions(t *testing.T) {
	for _, rule := range []string{`"parallel_tool_calls":false`, `"tool_choice":{"type":"auto","disable_parallel_tool_use":true}`, `"params":{"parallel_tool_calls":false}`} {
		k := prepareStepCase(t, `{"messages":[{"role":"user","content":"Hi"}],`+offeredTools+","+rule+"}")
		if k.Step == nil || !k.Step.DisableParallel || k.Step.FromToolCall == nil || *k.Step.FromToolCall {
			t.Fatalf("%s: %+v", rule, k.Step)
		}
	}
}

func TestParallelRepeatedCallsAreOrderIndependent(t *testing.T) {
	a, b := `{"name":"lookup","input":{"id":"A"}}`, `{"name":"lookup","input":{"id":"B"}}`
	first, _ := StepAction(j(t, "["+a+","+b+","+a+"]"), nil)
	second, _ := StepAction(j(t, "["+b+","+a+","+a+"]"), nil)
	if first == nil || *first != *second || !strings.Contains(*first, "lookup#3") {
		t.Fatalf("%v %v", first, second)
	}
}
