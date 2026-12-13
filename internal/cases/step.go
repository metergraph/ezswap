// Agent steps: a call that offered tools the model was free to use, or whose
// conversation holds earlier tool calls and their results.
//
// A replay of a step sends the conversation as it was recorded, tool results
// included, and offers the same tools. No tool runs again. What is compared
// is the next action: the tool the model calls and its arguments, or the
// text it answers with.
//
// Read from OpenAI chat messages (assistant `tool_calls`, `tool` turns),
// Anthropic messages (`tool_use` and `tool_result` blocks) and OpenTelemetry
// GenAI messages (`tool_call` and `tool_call_response` parts). Any other
// shape keeps the reason it had before.

package cases

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/metergraph/ezswap/internal/cases/jsval"
	"github.com/metergraph/ezswap/internal/types"
)

// MaxStepInputBytes is the whole input a replay of an agent step may send:
// system prompt, conversation and tool definitions. A step carries the tool
// results before it, so it is allowed more than a plain call.
const MaxStepInputBytes = 256 * 1024

// Blocks a model wrote for itself. Another model cannot be sent them, so a
// step leaves them out.
var reasoningBlockTypes = map[string]bool{
	"thinking":          true,
	"redacted_thinking": true,
	"reasoning":         true,
}

// toolCall is one call a model made, read from any provider's shape.
type toolCall struct {
	ID   string
	Name string
	// The arguments: an ordered object when they parse as one, else the
	// text as the model wrote it.
	Arguments any
}

// readToolCall reads OpenAI chat {id, function: {name, arguments}}, the
// normalized {id, name, arguments}, Anthropic {id, name, input} and Gemini
// {functionCall: {name, args}}.
func readToolCall(value any) (toolCall, bool) {
	if !jsval.IsObject(value) {
		return toolCall{}, false
	}
	source := value
	for _, key := range []string{"function", "functionCall", "function_call"} {
		if inner := jsval.Get(value, key); jsval.IsObject(inner) {
			source = inner
			break
		}
	}
	name, _ := jsval.Get(source, "name").(string)
	if name == "" {
		return toolCall{}, false
	}
	var arguments any
	for _, key := range []string{"arguments", "input", "args"} {
		if candidate := jsval.Get(source, key); !jsval.Nullish(candidate) {
			arguments = candidate
			break
		}
	}
	if text, ok := arguments.(string); ok {
		if parsed, err := jsval.Parse(text); err == nil && jsval.IsObject(parsed) {
			arguments = parsed
		}
	}
	if jsval.Nullish(arguments) {
		arguments = jsval.NewObject()
	}
	id := ""
	for _, key := range []string{"id", "call_id", "tool_call_id"} {
		if s, ok := jsval.Get(value, key).(string); ok && s != "" {
			id = s
			break
		}
	}
	return toolCall{ID: id, Name: name, Arguments: arguments}, true
}

// HasToolCalls says a response's tool calls hold at least one call. A
// response with none is an answer, whatever its text looks like.
func HasToolCalls(toolCalls any) bool { return len(readToolCalls(toolCalls)) > 0 }

func readToolCalls(value any) []toolCall {
	list, ok := decodeJSON(value).([]any)
	if !ok {
		return nil
	}
	calls := []toolCall{}
	for _, item := range list {
		if call, ok := readToolCall(item); ok {
			calls = append(calls, call)
		}
	}
	return calls
}

// StepAction is the next action of an agent step in the form replays are
// compared in, and the name of the part it belongs to. A step that called
// tools is {"tool": "a + b", "arguments": {"a": {...}, "b": {...}}}: the
// tools it called, in name order, and each call's arguments under its
// tool's name (a second call to one tool is "a#2"). Its name is the first
// tool called. A
// step that called no tool is its text, named types.AnswerAction. toolCalls
// is in any provider's shape.
func StepAction(toolCalls any, text *string) (*string, string) {
	calls := readToolCalls(toolCalls)
	if len(calls) == 0 {
		return text, types.AnswerAction
	}
	// Sort each repeated tool by canonical argument JSON before assigning
	// occurrence keys. Keep other tools in their original positions.
	positions := make(map[string][]int)
	for i, call := range calls {
		positions[call.Name] = append(positions[call.Name], i)
	}
	for _, indexes := range positions {
		if len(indexes) < 2 {
			continue
		}
		type keyedCall struct {
			call toolCall
			key  string
		}
		group := make([]keyedCall, len(indexes))
		for i, index := range indexes {
			call := calls[index]
			key, _ := json.Marshal(jsval.Plain(call.Arguments))
			group[i] = keyedCall{call, string(key)}
		}
		slices.SortStableFunc(group, func(a, b keyedCall) int { return strings.Compare(b.key, a.key) })
		for i, index := range indexes {
			calls[index] = group[i].call
		}
	}
	names := make([]string, len(calls))
	arguments := jsval.NewObject()
	seen := map[string]int{}
	for i, call := range calls {
		names[i] = call.Name
		seen[call.Name]++
		key := call.Name
		if n := seen[call.Name]; n > 1 {
			key += "#" + strconv.Itoa(n)
		}
		arguments.Set(key, call.Arguments)
	}
	// Calls made in one turn run side by side: their order is not a decision.
	first := calls[0].Name
	slices.Sort(names)
	object := jsval.NewObject()
	object.Set("tool", strings.Join(names, " + "))
	object.Set("arguments", arguments)
	out := jsval.Stringify(object)
	return &out, first
}

// resultText is a tool result as text: a string, the text blocks of a list,
// or any other value as JSON.
func resultText(value any) (string, error) {
	if jsval.Nullish(value) {
		return "", nil
	}
	if s, ok := value.(string); ok {
		return s, nil
	}
	if list, ok := value.([]any); ok {
		texts := []string{}
		for _, item := range list {
			if s, ok := item.(string); ok {
				texts = append(texts, s)
				continue
			}
			kind := jsval.Get(item, "type")
			text, isText := jsval.Get(item, "text").(string)
			if !jsval.IsObject(item) || !isTextBlockType(kind) || !isText {
				if jsval.IsObject(item) && !jsval.Has(item, "type") {
					// A list of plain objects is the tool's own data.
					return jsval.Stringify(value), nil
				}
				return "", &NotReplayable{
					types.UnsupportedContent,
					"a replay cannot reproduce " + blockLabel(kind) + " blocks in a tool result",
				}
			}
			texts = append(texts, text)
		}
		return strings.Join(texts, "\n"), nil
	}
	return jsval.Stringify(value), nil
}

func chatToolCall(call toolCall) *jsval.Object {
	arguments, isText := call.Arguments.(string)
	if !isText {
		arguments = jsval.Stringify(call.Arguments)
	}
	fn := jsval.NewObject()
	fn.Set("name", call.Name)
	fn.Set("arguments", arguments)
	out := jsval.NewObject()
	out.Set("id", call.ID)
	out.Set("type", "function")
	out.Set("function", fn)
	return out
}

func chatMessage(role string, text *string, calls []toolCall) *jsval.Object {
	out := jsval.NewObject()
	out.Set("role", role)
	if text != nil {
		out.Set("content", *text)
	} else {
		out.Set("content", nil)
	}
	if len(calls) > 0 {
		list := make([]any, len(calls))
		for i, call := range calls {
			list[i] = chatToolCall(call)
		}
		out.Set("tool_calls", list)
	}
	return out
}

func chatToolResult(id, text string) *jsval.Object {
	out := jsval.NewObject()
	out.Set("role", "tool")
	out.Set("tool_call_id", id)
	out.Set("content", text)
	return out
}

// stepTurn is one message of a step's conversation, read into text, the
// tool calls it made and the tool results it carries.
type stepTurn struct {
	text    []string
	calls   []toolCall
	results []*jsval.Object
}

func (t *stepTurn) joined() *string {
	if len(t.text) == 0 {
		return nil
	}
	text := strings.Join(t.text, "\n")
	if text == "" {
		return nil
	}
	return &text
}

func firstString(value any, keys ...string) string {
	for _, key := range keys {
		if s, ok := jsval.Get(value, key).(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// readStepContent reads a message's content: text, or a list of blocks.
func readStepContent(content any) (stepTurn, error) {
	turn := stepTurn{}
	if jsval.Nullish(content) {
		return turn, nil
	}
	if s, ok := content.(string); ok {
		turn.text = append(turn.text, s)
		return turn, nil
	}
	items, ok := content.([]any)
	if !ok {
		return turn, malformed("a message has content that is neither text nor a list of blocks")
	}
	for _, item := range items {
		if s, ok := item.(string); ok {
			turn.text = append(turn.text, s)
			continue
		}
		if !jsval.IsObject(item) {
			return turn, malformed("a message has an unreadable content block")
		}
		kind := jsval.Get(item, "type")
		kindName, _ := kind.(string)
		switch {
		case reasoningBlockTypes[kindName]:
		case kindName == "tool_use" || kindName == "tool_call":
			call, ok := readToolCall(item)
			if !ok {
				return turn, malformed("a tool call has no name")
			}
			turn.calls = append(turn.calls, call)
		case kindName == "tool_result" || kindName == "tool_call_response":
			value := jsval.Get(item, "content")
			if kindName == "tool_call_response" {
				value = nullishOr(jsval.Get(item, "response"), jsval.Get(item, "result"))
			}
			text, err := resultText(value)
			if err != nil {
				return turn, err
			}
			turn.results = append(turn.results, chatToolResult(firstString(item, "tool_use_id", "id", "tool_call_id"), text))
		case isToolBlock(kind):
			// A tool a provider ran itself (search, code, a computer).
			return turn, toolHistory()
		case isTextBlockType(kind):
			text := jsval.Get(item, "text")
			if _, ok := text.(string); !ok {
				text = jsval.Get(item, "content")
			}
			s, ok := text.(string)
			if !ok {
				return turn, malformed("a text block has no text")
			}
			turn.text = append(turn.text, s)
		default:
			return turn, &NotReplayable{
				types.UnsupportedContent,
				"a replay cannot reproduce " + blockLabel(kind) + " content blocks",
			}
		}
	}
	return turn, nil
}

type parsedStep struct {
	system *string
	// OpenAI chat messages, in order.
	messages []any
	// The text turns alone, for previews.
	turns []types.Message
}

// stepMessages reads a request's conversation with its tool calls and tool
// results kept.
func stepMessages(payload any) (parsedStep, error) {
	if list, ok := payload.([]any); ok {
		payload = map[string]any{"messages": list}
	}
	if !jsval.IsObject(payload) {
		return parsedStep{}, malformed("the request is not an object or a message list")
	}
	list, ok := jsval.Get(payload, "messages").([]any)
	if !ok {
		// OpenAI Responses `input` and Gemini `contents` are not read yet.
		return parsedStep{}, toolHistory()
	}
	out := parsedStep{}
	for _, key := range []string{"system", "system_instructions", "instructions"} {
		if value := jsval.Get(payload, key); !jsval.Nullish(value) {
			text, err := contentText(value)
			if err != nil {
				return parsedStep{}, err
			}
			out.system = join(out.system, text)
		}
	}
	for _, item := range list {
		if !jsval.IsObject(item) {
			return parsedStep{}, malformed("a message is not an object")
		}
		if jsval.Truthy(jsval.Get(item, "function_call")) {
			return parsedStep{}, toolHistory()
		}
		var roleValue any = "user"
		if r := jsval.Get(item, "role"); !jsval.Nullish(r) {
			roleValue = r
		}
		role := jsval.ToLower(jsval.ToString(roleValue))
		var content any
		if jsval.Has(item, "parts") && !jsval.Has(item, "content") {
			content = jsval.Get(item, "parts")
		} else {
			content = jsval.Get(item, "content")
		}
		if role == "tool" {
			if blocks, isList := content.([]any); isList && slices.ContainsFunc(blocks, func(block any) bool {
				kind := jsval.Get(block, "type")
				return kind == "tool_call_response" || kind == "tool_result"
			}) {
				turn, err := readStepContent(content)
				if err != nil {
					return parsedStep{}, err
				}
				for _, result := range turn.results {
					out.messages = append(out.messages, result)
				}
				continue
			}
			text, err := resultText(content)
			if err != nil {
				return parsedStep{}, err
			}
			out.messages = append(out.messages, chatToolResult(firstString(item, "tool_call_id", "id"), text))
			continue
		}
		turn, err := readStepContent(content)
		if err != nil {
			return parsedStep{}, err
		}
		switch role {
		case "system", "developer":
			out.system = join(out.system, turn.joined())
		case "user":
			// A provider wants a tool's result straight after the call.
			for _, result := range turn.results {
				out.messages = append(out.messages, result)
			}
			if text := turn.joined(); text != nil {
				out.messages = append(out.messages, chatMessage("user", text, nil))
				out.turns = append(out.turns, types.Message{Role: "user", Content: *text})
			}
		case "assistant":
			turn.calls = append(turn.calls, readToolCalls(jsval.Get(item, "tool_calls"))...)
			text := turn.joined()
			if text == nil && len(turn.calls) == 0 {
				continue
			}
			out.messages = append(out.messages, chatMessage("assistant", text, turn.calls))
			if text != nil {
				out.turns = append(out.turns, types.Message{Role: "assistant", Content: *text})
			}
		default:
			return parsedStep{}, malformed("a message has an unsupported role " + blockLabel(role))
		}
	}
	return out, nil
}

// stepTools is the offered tools as OpenAI chat function tools, and their
// names. It fails when a tool is not a function the developer defined.
func stepTools(payload any) ([]any, []string, error) {
	tools := []any{}
	names := []string{}
	for _, tool := range OfferedTools(payload) {
		if !jsval.IsObject(tool) {
			return nil, nil, malformed("a tool definition is not an object")
		}
		var name, description, schema any
		kind := jsval.Get(tool, "type")
		switch fn := jsval.Get(tool, "function"); {
		case jsval.IsObject(fn):
			name, description, schema = jsval.Get(fn, "name"), jsval.Get(fn, "description"), jsval.Get(fn, "parameters")
		case kind == "function":
			name, description, schema = jsval.Get(tool, "name"), jsval.Get(tool, "description"), jsval.Get(tool, "parameters")
		case jsval.Nullish(kind) || kind == "custom":
			name, description, schema = jsval.Get(tool, "name"), jsval.Get(tool, "description"), jsval.Get(tool, "input_schema")
		}
		text, _ := name.(string)
		if text == "" {
			return nil, nil, &NotReplayable{
				types.ToolDefinitionsNotOffered,
				"the request offers a tool that is not a function, which a replay cannot offer",
			}
		}
		if !jsval.IsObject(schema) {
			empty := jsval.NewObject()
			empty.Set("type", "object")
			empty.Set("properties", jsval.NewObject())
			schema = empty
		}
		fn := jsval.NewObject()
		fn.Set("name", text)
		if d, ok := description.(string); ok {
			fn.Set("description", d)
		}
		fn.Set("parameters", schema)
		out := jsval.NewObject()
		out.Set("type", "function")
		out.Set("function", fn)
		tools = append(tools, out)
		names = append(names, text)
	}
	return tools, names, nil
}

// stepToolChoice is the request's tool choice as OpenAI chat spells it.
func stepToolChoice(payload any, names []string) (any, error) {
	choice := jsval.Get(payload, "tool_choice")
	named := func(name any) (any, error) {
		text, _ := name.(string)
		if !slices.Contains(names, text) {
			return nil, &NotReplayable{
				types.ToolDefinitionsNotOffered,
				"the request forces a tool it does not offer",
			}
		}
		fn := jsval.NewObject()
		fn.Set("name", text)
		out := jsval.NewObject()
		out.Set("type", "function")
		out.Set("function", fn)
		return out, nil
	}
	switch choice {
	case "none", "required":
		return choice, nil
	case "any":
		return "required", nil
	}
	if jsval.IsObject(choice) {
		switch jsval.Get(choice, "type") {
		case "any":
			return "required", nil
		case "none":
			return "none", nil
		case "tool":
			return named(jsval.Get(choice, "name"))
		case "function":
			if fn := jsval.Get(choice, "function"); jsval.IsObject(fn) {
				return named(jsval.Get(fn, "name"))
			}
			return named(jsval.Get(choice, "name"))
		}
	}
	return "auto", nil
}

func stepMessagesSafe(payload any) (parsed parsedStep, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("the request could not be read")
		}
	}()
	return stepMessages(payload)
}

// isStep says a request is an agent step: it offers tools the model is free
// to call, or reading it as plain text turns failed on its tool history.
func isStep(payload any, textErr error) bool {
	if len(OfferedTools(payload)) > 0 && ForcedTool(payload) == nil {
		return true
	}
	var refusal *NotReplayable
	if errors.As(textErr, &refusal) && refusal.Reason == types.ToolHistory {
		return true
	}
	if textErr == nil {
		return false
	}
	// The plain reading stopped on something else first (a reasoning block,
	// say): look for tool turns directly.
	parsed, err := stepMessagesSafe(payload)
	if err != nil {
		return false
	}
	for _, message := range parsed.messages {
		if jsval.Get(message, "role") == "tool" || jsval.Has(message, "tool_calls") {
			return true
		}
	}
	return false
}

// prepareStep reads an agent step into the case, or returns the reason it
// cannot be replayed.
func prepareStep(kase *types.Case, payload any, call types.CapturedCall) types.NotReplayableReason {
	parsed, err := stepMessagesSafe(payload)
	if err == nil && len(parsed.messages) == 0 {
		err = &NotReplayable{types.NoMessages, "the request has no turns to replay"}
	}
	var tools []any
	var names []string
	var choice any
	if err == nil {
		tools, names, err = stepTools(payload)
	}
	if err == nil && len(tools) == 0 {
		// Tool calls in the conversation, and no definition to offer.
		err = toolHistory()
	}
	if err == nil {
		choice, err = stepToolChoice(payload, names)
	}
	if err != nil {
		var refusal *NotReplayable
		if errors.As(err, &refusal) {
			return refusal.Reason
		}
		return types.UnparseableRequest
	}
	last := jsval.Get(parsed.messages[len(parsed.messages)-1], "role")
	if last != "user" && last != "tool" {
		return types.LastTurnNotUser
	}
	messages := jsval.Stringify(parsed.messages)
	toolsJSON := jsval.Stringify(tools)
	size := len(messages) + len(toolsJSON)
	if parsed.system != nil {
		size += len(*parsed.system)
	}
	if size > MaxStepInputBytes {
		return types.InputTooLarge
	}
	var toolCalls any
	if call.Response.ToolCalls != nil {
		toolCalls = call.Response.ToolCalls
	}
	output, action := StepAction(toolCalls, call.Response.Text)
	kase.System = parsed.system
	kase.Messages = parsed.turns
	if kase.Messages == nil {
		kase.Messages = []types.Message{}
	}
	kase.InputPreview = InputPreview(kase.Messages)
	kase.ResponseFormat = ResponseFormat(payload)
	kase.Production.Output = output
	fromTool := HasToolCalls(toolCalls)
	kase.Step = &types.AgentStep{
		FromToolCall: &fromTool,
		DisableParallel: jsval.Get(payload, "parallel_tool_calls") == false ||
			jsval.Get(jsval.Get(payload, "params"), "parallel_tool_calls") == false ||
			jsval.Get(jsval.Get(payload, "tool_choice"), "disable_parallel_tool_use") == true ||
			jsval.Get(payload, "disable_parallel_tool_use") == true ||
			jsval.Get(jsval.Get(payload, "params"), "disable_parallel_tool_use") == true,
		Messages:   json.RawMessage(messages),
		Tools:      json.RawMessage(toolsJSON),
		ToolChoice: json.RawMessage(jsval.Stringify(choice)),
		ToolNames:  names,
		Action:     action,
	}
	return ""
}
