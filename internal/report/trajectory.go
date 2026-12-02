package report

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strings"

	"github.com/metergraph/ezswap/internal/cases"
	"github.com/metergraph/ezswap/internal/cases/jsval"
	"github.com/metergraph/ezswap/internal/types"
)

// Trajectories: the same agent run again on other models, task by task.
//
// A step replay asks each model about the recorded turns one at a time. A
// rerun lets the model run the whole task itself, so each model has a path
// of its own: its own turns, tokens, cost and time, and its own end state.
// The end state of a task is the set of tool calls that were made, since
// those are what the agent did to the world.

// TrajectorySchema is the schema of a rerun file.
const TrajectorySchema = "metergraph.replay-rerun/v1"

// TrajTurn is one model call of a task: what the model did, and what the
// call used.
type TrajTurn struct {
	Act          RunAct   `json:"act"`
	InputTokens  *float64 `json:"inputTokens"`
	OutputTokens *float64 `json:"outputTokens"`
	CostUSD      *float64 `json:"costUsd"`
	LatencyMs    *float64 `json:"latencyMs"`
}

// Trajectory is one model's run of one task.
type Trajectory struct {
	Turns []TrajTurn `json:"turns"`
	// The run ended with an answer, not part way through a tool loop.
	Finished bool `json:"finished"`
	// Totals over the turns. Tokens and LatencyMs count the turns that
	// report them; CostUSD is nil when any turn has no cost.
	Tokens    float64  `json:"tokens"`
	CostUSD   *float64 `json:"costUsd"`
	LatencyMs float64  `json:"latencyMs"`
	// What the run did to the world: its distinct effect calls, sorted.
	Effects []string `json:"effects"`
	// Against the baseline: Same is the same effects and both finished;
	// Missing and Extra are the effects that differ. Unset on the baseline.
	Same    bool     `json:"same"`
	Missing []string `json:"missing"`
	Extra   []string `json:"extra"`
	// The first turn, counted from 1, where the run called other tools than
	// the baseline did at that turn, or one of the two had already stopped.
	// 0 when the run never left the baseline's path.
	Diverged int `json:"diverged"`
	// How the run ended: one of the End constants.
	Ending string `json:"ending"`
	// The judge's probability that the final answer says something else than
	// the baseline's. Nil when the answers were not compared.
	AnswerPDifferent *float64 `json:"answerPDifferent,omitempty"`
}

// How a run ended.
const (
	// With an answer in text.
	EndAnswer = "answer"
	// On a tool call, or with nothing: the loop stopped before an answer.
	EndNoAnswer = "no answer"
	// The last reply ran out of output tokens.
	EndCut = "cut off"
	// The model refused.
	EndRefused = "refused"
)

// Answer is the text a run ended with, or "".
func (run *Trajectory) Answer() string {
	if len(run.Turns) == 0 {
		return ""
	}
	last := run.Turns[len(run.Turns)-1].Act
	if len(last.Calls) > 0 {
		return ""
	}
	return strings.TrimSpace(last.Text)
}

// TrajArm is one pass of the agent over the tasks.
type TrajArm struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Model string `json:"model"`
	// The pass every other is compared with.
	Baseline bool `json:"baseline"`
	// The baseline's own model run a second time.
	Again bool `json:"again"`
}

// TrajTask is one task and every pass's run of it. A pass that did not run
// the task has no entry.
type TrajTask struct {
	ID   string                 `json:"id"`
	Text string                 `json:"text"`
	Runs map[string]*Trajectory `json:"runs"`
}

// TrajSummary is one pass across every task it ran.
type TrajSummary struct {
	Arm TrajArm `json:"arm"`
	// Tasks the pass ran, of the baseline's.
	Ran int `json:"ran"`
	// Tasks that ended in the baseline's end state.
	Same int `json:"same"`
	// Tasks that ended with an answer.
	Finished int `json:"finished"`
	// Means over the tasks the pass ran.
	Turns     float64  `json:"turns"`
	Tokens    float64  `json:"tokens"`
	CostUSD   *float64 `json:"costUsd"`
	LatencyMs float64  `json:"latencyMs"`
	// The path: tasks that never left the baseline's, and tasks that left it
	// and still ended in the same state.
	OnPath   int `json:"onPath"`
	Returned int `json:"returned"`
	// Tasks that ended in another state, by how: without something the
	// baseline did, with something it did not do, or with both (the same
	// work done another way, such as another team or amount).
	Missed  int `json:"missed"`
	Added   int `json:"added"`
	Changed int `json:"changed"`
	// Tasks that took more turns than the baseline's run, and fewer.
	MoreTurns  int `json:"moreTurns"`
	FewerTurns int `json:"fewerTurns"`
	// Time a task took: the median, and the slowest one in twenty.
	MedianLatencyMs float64 `json:"medianLatencyMs"`
	P95LatencyMs    float64 `json:"p95LatencyMs"`
	// Tasks by how they ended (see the End constants).
	Endings map[string]int `json:"endings"`
	// Final answers a judge compared with the baseline's, and how many say
	// the same.
	Judged      int `json:"judged"`
	AnswersSame int `json:"answersSame"`
	// The pass in a sentence, and its kind (see Verdict). Empty on the
	// baseline.
	Kind    string `json:"kind,omitempty"`
	Verdict string `json:"verdict,omitempty"`
}

// Trajectories is a rerun: every pass over every task.
type Trajectories struct {
	Schema    string `json:"schema"`
	CreatedAt string `json:"createdAt"`
	Tool      string `json:"tool"`
	// The agent's name, when the calls carry one part name.
	Agent string `json:"agent,omitempty"`
	// The tools whose calls make up an end state. Empty: every tool.
	EffectTools []string `json:"effectTools"`
	// A pass that ends more tasks differently than a second run of the
	// recorded model does is still "close" when that is at most this
	// percentage of its tasks. Nil: DefaultClosePercent. 0: never close.
	ClosePercent *float64 `json:"closePercent,omitempty"`
	// The least a pass must save per task, as a percentage of the
	// recording's cost, to count as worth a look on the chart. Nil:
	// DefaultMinSavingPercent.
	MinSavingPercent *float64 `json:"minSavingPercent,omitempty"`
	// The judge that compared the final answers, and what it was asked.
	Judge   *AnswerJudge  `json:"judge,omitempty"`
	Arms    []TrajArm     `json:"arms"`
	Tasks   []TrajTask    `json:"tasks"`
	Summary []TrajSummary `json:"summary"`
}

// DefaultClosePercent is the share of tasks a pass may end differently and
// still be called close.
const DefaultClosePercent = 25.0

// DefaultMinSavingPercent is the least saving that counts as worth a look.
const DefaultMinSavingPercent = 50.0

// Target is the corner of the chart a model is worth a look in: at least
// saving percent of the recording's cost saved, and at least same percent
// of tasks ended in the recording's state.
func (t *Trajectories) Target() (saving, same float64) {
	saving, closeShare := DefaultMinSavingPercent, DefaultClosePercent
	if t.MinSavingPercent != nil {
		saving = *t.MinSavingPercent
	}
	if t.ClosePercent != nil {
		closeShare = *t.ClosePercent
	}
	return saving, 100 - closeShare
}

// Saved is the share of the recording's cost per task a pass saves, as a
// percentage, and whether both costs are known.
func (t *Trajectories) Saved(s TrajSummary) (float64, bool) {
	for _, base := range t.Summary {
		if base.Arm.Baseline && base.CostUSD != nil && *base.CostUSD > 0 && s.CostUSD != nil {
			return 100 * (1 - *s.CostUSD / *base.CostUSD), true
		}
	}
	return 0, false
}

// AnswerJudge is the judge of a rerun's final answers.
type AnswerJudge struct {
	Model string `json:"model"`
	// "strict", "outcome" or "custom", and the question in full.
	Standard string  `json:"standard"`
	Question string  `json:"question"`
	CostUSD  float64 `json:"costUsd"`
}

// ForgetAnswers drops every verdict on a final answer, for a judge that
// asks another question.
func ForgetAnswers(t *Trajectories) {
	for _, task := range t.Tasks {
		for _, run := range task.Runs {
			run.AnswerPDifferent = nil
		}
	}
}

// ArmCalls is the calls one pass recorded.
type ArmCalls struct {
	Arm   TrajArm
	Calls []types.CapturedCall
}

// Price is the cost of a call the source gave no cost for, or nil.
type Price func(model string, usage *types.Usage) *float64

// taskKey groups a pass's calls into tasks: the trace id, else a hash of
// the first thing the user said.
func taskKey(call types.CapturedCall, firstUser string) string {
	if call.TraceID != nil && strings.TrimSpace(*call.TraceID) != "" {
		return *call.TraceID
	}
	sum := sha256.Sum256([]byte(firstUser))
	return "task-" + hex.EncodeToString(sum[:])[:10]
}

// effectOf is one tool call as an effect: "tool {decisions}", with the
// arguments that are prose left out and keys in order.
func effectOf(call RunCall) string {
	decided := decisions(call.Arguments)
	keys := make([]string, 0, len(decided))
	for key := range decided {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, key := range keys {
		value := decided[key]
		// A string is shown without its quotes, unless it would then read
		// as another JSON value: "123" is not 123, and "" is not null.
		var text string
		if strings.HasPrefix(value, `"`) && json.Unmarshal([]byte(value), &text) == nil && text != "" && !json.Valid([]byte(text)) {
			value = text
		}
		parts[i] = key + " " + value
	}
	if len(parts) == 0 {
		return toolOf(call)
	}
	return toolOf(call) + " (" + strings.Join(parts, ", ") + ")"
}

// firstUserInput is the first thing the user said in a request the step
// reader does not read: an OpenAI Responses "input" or Gemini "contents".
// It is "" when there is none.
func firstUserInput(request any) string {
	for _, field := range []string{"input", "contents"} {
		value := jsval.Get(request, field)
		if text, ok := value.(string); ok {
			return text
		}
		items, _ := value.([]any)
		for _, item := range items {
			if !jsval.IsObject(item) {
				continue
			}
			if role, ok := jsval.Get(item, "role").(string); ok && role != "user" {
				continue
			}
			for _, key := range []string{"content", "parts"} {
				content := jsval.Get(item, key)
				if text, ok := content.(string); ok && text != "" {
					return text
				}
				pieces, _ := content.([]any)
				for _, piece := range pieces {
					if text, ok := jsval.Get(piece, "text").(string); ok && text != "" {
						return text
					}
				}
			}
		}
	}
	return ""
}

func sum(values ...*float64) *float64 {
	total, any := 0.0, false
	for _, v := range values {
		if v != nil {
			total += *v
			any = true
		}
	}
	if !any {
		return nil
	}
	return &total
}

// trajectoriesOf reads one pass into a trajectory per task, and each task's
// text and part name.
func trajectoriesOf(calls []types.CapturedCall, effects map[string]bool, price Price) (map[string]*Trajectory, map[string]string, map[string]bool, []string) {
	out := map[string]*Trajectory{}
	texts := map[string]string{}
	parts := map[string]bool{}
	var order []string
	seen := map[string]map[string]bool{}
	for _, call := range calls {
		prepared := cases.PrepareCase(call, cases.PrepareCaseOptions{AgentSteps: true})
		first := ""
		for _, message := range prepared.Messages {
			if message.Role == "user" {
				first = message.Content
				break
			}
		}
		if first == "" {
			first = firstUserInput(call.Request)
		}
		key := taskKey(call, first)
		run := out[key]
		if run == nil {
			run = &Trajectory{Turns: []TrajTurn{}, Effects: []string{}, Missing: []string{}, Extra: []string{}}
			zero := 0.0
			run.CostUSD = &zero
			out[key], texts[key], seen[key] = run, first, map[string]bool{}
			order = append(order, key)
		}
		if call.Part != nil {
			parts[*call.Part] = true
		} else {
			parts[""] = true
		}
		var toolCalls any
		if call.Response.ToolCalls != nil {
			toolCalls = call.Response.ToolCalls
		}
		output, _ := cases.StepAction(toolCalls, call.Response.Text)
		act := &RunAct{Calls: []RunCall{}}
		switch {
		case !cases.HasToolCalls(toolCalls):
			// An answer is a response with no tool call. It stays text,
			// even when the text is JSON that happens to name a tool, and
			// a tool that is itself named "answer" stays a tool.
			if output != nil {
				act.Text = *output
			}
		case runAct(output) != nil:
			act = runAct(output)
		}
		turn := TrajTurn{Act: *act, CostUSD: call.Response.CostUSD, LatencyMs: call.Response.LatencyMs}
		if usage := call.Response.Usage; usage != nil {
			turn.InputTokens, turn.OutputTokens = usage.InputTokens, usage.OutputTokens
		}
		if turn.CostUSD == nil && price != nil && call.Model != nil {
			turn.CostUSD = price(*call.Model, call.Response.Usage)
		}
		run.Turns = append(run.Turns, turn)
		if tokens := sum(turn.InputTokens, turn.OutputTokens); tokens != nil {
			run.Tokens += *tokens
		}
		if turn.LatencyMs != nil {
			run.LatencyMs += *turn.LatencyMs
		}
		if turn.CostUSD == nil {
			run.CostUSD = nil
		} else if run.CostUSD != nil {
			total := *run.CostUSD + *turn.CostUSD
			run.CostUSD = &total
		}
		run.Ending = endingOf(call, act)
		// Finished is an answer: not a tool call, a reply cut off at the
		// output limit, a refusal or nothing.
		run.Finished = run.Ending == EndAnswer
		for _, c := range act.Calls {
			if len(effects) > 0 && !effects[toolOf(c)] {
				continue
			}
			if effect := effectOf(c); !seen[key][effect] {
				seen[key][effect] = true
				run.Effects = append(run.Effects, effect)
			}
		}
	}
	for _, run := range out {
		sort.Strings(run.Effects)
	}
	return out, texts, parts, order
}

// endingOf is how a run ended, were this call its last.
func endingOf(call types.CapturedCall, act *RunAct) string {
	reason := ""
	if call.Response.FinishReason != nil {
		reason = strings.ToLower(*call.Response.FinishReason)
	}
	switch {
	case call.Response.Refusal || reason == "refusal" || reason == "content_filter":
		return EndRefused
	case reason == "length" || reason == "max_tokens":
		return EndCut
	case len(act.Calls) > 0 || strings.TrimSpace(act.Text) == "":
		return EndNoAnswer
	}
	return EndAnswer
}

// turnTools is the tools a turn called, in order, or "answer".
func turnTools(turn TrajTurn) string {
	if len(turn.Act.Calls) == 0 {
		return "answer"
	}
	names := make([]string, len(turn.Act.Calls))
	for i, call := range turn.Act.Calls {
		names[i] = toolOf(call)
	}
	sort.Strings(names)
	return strings.Join(names, "\x00")
}

// divergedAt is the first turn, from 1, where a run leaves the baseline's
// path, or 0.
func divergedAt(base, run *Trajectory) int {
	for i := 0; i < max(len(base.Turns), len(run.Turns)); i++ {
		if i >= len(base.Turns) || i >= len(run.Turns) || turnTools(base.Turns[i]) != turnTools(run.Turns[i]) {
			return i + 1
		}
	}
	return 0
}

// OnPathAt is how many of a pass's tasks are still on the baseline's path
// after a turn, counted from 1.
func (t *Trajectories) OnPathAt(arm string, turn int) int {
	n := 0
	for _, task := range t.Tasks {
		if run := task.Runs[arm]; run != nil && (run.Diverged == 0 || run.Diverged > turn) {
			n++
		}
	}
	return n
}

// MaxTurns is the longest run of any pass.
func (t *Trajectories) MaxTurns() int {
	n := 0
	for _, task := range t.Tasks {
		for _, run := range task.Runs {
			n = max(n, len(run.Turns))
		}
	}
	return n
}

// Derive works out what follows from the runs: where each left the
// baseline's path, and each pass's counts and verdict. It is safe to call
// again, and fills in a file written before these fields existed.
func Derive(t *Trajectories) {
	if len(t.Arms) == 0 {
		return
	}
	baseID := t.Arms[0].ID
	for si := range t.Summary {
		s := &t.Summary[si]
		s.OnPath, s.Returned, s.Missed, s.Added, s.Changed, s.MoreTurns, s.FewerTurns, s.Judged, s.AnswersSame = 0, 0, 0, 0, 0, 0, 0, 0, 0
		s.Endings = map[string]int{}
		var took []float64
		for _, task := range t.Tasks {
			run, base := task.Runs[s.Arm.ID], task.Runs[baseID]
			if run == nil || base == nil {
				continue
			}
			if run.Ending == "" {
				run.Ending = EndNoAnswer
				if run.Finished {
					run.Ending = EndAnswer
				}
			}
			s.Endings[run.Ending]++
			took = append(took, run.LatencyMs)
			if s.Arm.Baseline {
				continue
			}
			run.Diverged = divergedAt(base, run)
			switch {
			case run.Diverged == 0:
				s.OnPath++
			case run.Same:
				s.Returned++
			}
			switch {
			case len(run.Missing) > 0 && len(run.Extra) > 0:
				s.Changed++
			case len(run.Missing) > 0:
				s.Missed++
			case len(run.Extra) > 0:
				s.Added++
			}
			switch {
			case len(run.Turns) > len(base.Turns):
				s.MoreTurns++
			case len(run.Turns) < len(base.Turns):
				s.FewerTurns++
			}
			if run.AnswerPDifferent != nil {
				s.Judged++
				if *run.AnswerPDifferent <= 0.5 {
					s.AnswersSame++
				}
			}
		}
		sort.Float64s(took)
		s.MedianLatencyMs, s.P95LatencyMs = quantile(took, 0.5), quantile(took, 0.95)
	}
	rerunVerdicts(t)
}

// quantile is the value a share q of the sorted values are at or under.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[min(len(sorted)-1, max(0, int(math.Ceil(q*float64(len(sorted))))-1))]
}

// AnswerPair is two final answers to one task for a judge: the baseline's
// and a pass's.
type AnswerPair struct {
	Task     int
	Arm      string
	Request  string
	Baseline string
	Answer   string
}

// AnswerPairs is every final answer not yet compared with the baseline's.
// An answer word for word the baseline's is marked the same here, without a
// judge. Call Derive after setting the verdicts.
func AnswerPairs(t *Trajectories) []AnswerPair {
	if len(t.Arms) == 0 {
		return nil
	}
	var out []AnswerPair
	for i, task := range t.Tasks {
		base := task.Runs[t.Arms[0].ID]
		if base == nil || base.Answer() == "" {
			continue
		}
		for _, arm := range t.Arms[1:] {
			run := task.Runs[arm.ID]
			if run == nil || run.AnswerPDifferent != nil || run.Answer() == "" {
				continue
			}
			if run.Answer() == base.Answer() {
				zero := 0.0
				run.AnswerPDifferent = &zero
				continue
			}
			out = append(out, AnswerPair{Task: i, Arm: arm.ID, Request: task.Text, Baseline: base.Answer(), Answer: run.Answer()})
		}
	}
	return out
}

// BuildTrajectories lines the passes up task by task and compares each with
// the baseline, which must be the first arm. effectTools names the tools
// whose calls make up an end state; empty means every tool.
func BuildTrajectories(passes []ArmCalls, effectTools []string, price Price) *Trajectories {
	out := &Trajectories{Schema: TrajectorySchema, EffectTools: append([]string{}, effectTools...), Tasks: []TrajTask{}}
	if len(passes) == 0 {
		return out
	}
	effects := map[string]bool{}
	for _, name := range effectTools {
		effects[strings.TrimSpace(name)] = true
	}
	baseline, texts, parts, order := trajectoriesOf(passes[0].Calls, effects, price)
	if len(parts) == 1 {
		for name := range parts {
			out.Agent = name
		}
	}
	sort.Strings(order)
	index := map[string]int{}
	for _, key := range order {
		index[key] = len(out.Tasks)
		out.Tasks = append(out.Tasks, TrajTask{ID: key, Text: texts[key], Runs: map[string]*Trajectory{}})
	}
	for i, pass := range passes {
		arm := pass.Arm
		arm.Baseline = i == 0
		out.Arms = append(out.Arms, arm)
		runs := baseline
		if i > 0 {
			// A pass is priced as the model it was asked to run on: the
			// name sent to a provider may drop the creator the catalog
			// prices by.
			passPrice := price
			if price != nil && arm.Model != "" {
				passPrice = func(_ string, usage *types.Usage) *float64 { return price(arm.Model, usage) }
			}
			runs, _, _, _ = trajectoriesOf(pass.Calls, effects, passPrice)
		}
		summary := TrajSummary{Arm: arm}
		var cost float64
		priced := true
		for key, run := range runs {
			at, ok := index[key]
			if !ok {
				continue // a task the baseline never ran
			}
			base := baseline[key]
			run.Missing, run.Extra = without(base.Effects, run.Effects), without(run.Effects, base.Effects)
			if run.Missing == nil {
				run.Missing = []string{}
			}
			if run.Extra == nil {
				run.Extra = []string{}
			}
			// Two runs that both stopped part way did not end in the same
			// state: neither reached one.
			run.Same = len(run.Missing) == 0 && len(run.Extra) == 0 && run.Finished && base.Finished
			out.Tasks[at].Runs[arm.ID] = run
			summary.Ran++
			if run.Same {
				summary.Same++
			}
			if run.Finished {
				summary.Finished++
			}
			summary.Turns += float64(len(run.Turns))
			summary.Tokens += run.Tokens
			summary.LatencyMs += run.LatencyMs
			if run.CostUSD != nil {
				cost += *run.CostUSD
			} else {
				priced = false
			}
		}
		if summary.Ran > 0 {
			n := float64(summary.Ran)
			summary.Turns, summary.Tokens, summary.LatencyMs = summary.Turns/n, summary.Tokens/n, summary.LatencyMs/n
			if priced {
				mean := cost / n
				summary.CostUSD = &mean
			}
		}
		out.Summary = append(out.Summary, summary)
	}
	Derive(out)
	return out
}
