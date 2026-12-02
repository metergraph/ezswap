package report

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/metergraph/ezswap/internal/cases"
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
	EffectTools []string      `json:"effectTools"`
	Arms        []TrajArm     `json:"arms"`
	Tasks       []TrajTask    `json:"tasks"`
	Summary     []TrajSummary `json:"summary"`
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
		var text string
		if json.Unmarshal([]byte(value), &text) == nil {
			value = text
		}
		parts[i] = key + " " + value
	}
	if len(parts) == 0 {
		return toolOf(call)
	}
	return toolOf(call) + " (" + strings.Join(parts, ", ") + ")"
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
		act := runAct(output)
		if act == nil {
			act = &RunAct{Calls: []RunCall{}}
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
		run.Finished = len(act.Calls) == 0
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
			runs, _, _, _ = trajectoriesOf(pass.Calls, effects, price)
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
			run.Same = len(run.Missing) == 0 && len(run.Extra) == 0 && run.Finished == base.Finished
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
	rerunVerdicts(out)
	return out
}
