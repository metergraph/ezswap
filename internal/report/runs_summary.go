package report

import (
	"encoding/json"
	"sort"
	"strings"
)

// What the runs page and the explorer both work out from an agent's runs:
// how far each run ends from the recorded path, what a run costs, and which
// recorded decisions a model changes.

// RunLevel is where a model's run stands after one turn.
type RunLevel struct {
	// How many turns so far decided differently from the recording.
	Level int
	// Whether this turn did. Nil: there was nothing to compare.
	Off *bool
}

// turnOff says whether a model left the recorded path at a turn. countText
// also counts an answer a judge called different.
func turnOff(turn RunTurn, arm string, countText bool) *bool {
	reply, ok := turn.Arms[arm]
	if !ok || reply.Kind == RunNone || reply.Kind == RunUnjudged {
		return nil
	}
	off := reply.Kind != RunSame
	if reply.Kind == RunText {
		off = countText
	}
	return &off
}

// RunLevels is a model's level after each replayed turn of a run.
func RunLevels(run AgentRun, arm string, countText bool) []RunLevel {
	out := make([]RunLevel, len(run.Turns))
	level := 0
	for i, turn := range run.Turns {
		off := turnOff(turn, arm, countText)
		if off != nil && *off {
			level++
		}
		out[i] = RunLevel{Level: level, Off: off}
	}
	return out
}

// ActionCount is the turns where the recording did one thing, and how many
// of them a model decided differently at.
type ActionCount struct {
	// The first tool the recording called, or "answer".
	Action string
	Off    int
	Of     int
}

// RunSummary is one model across every run.
type RunSummary struct {
	Arm RunArm
	// Runs by where they end: on the path, 1 turn different, 2, 3 or more.
	Spread     [4]int
	Incomplete int
	// The mean cost of a run, over runs whose every turn has a cost.
	CostUSD *float64
	// CostUSD against the rerun's, as a fraction: -0.95 is 95% less.
	CostChange *float64
	ByAction   []ActionCount
}

// On is the runs that made every decision the recording made.
func (s RunSummary) On() int { return s.Spread[0] }

// recordedAction is what the recording did at a turn, in a word.
func recordedAction(turn RunTurn) string {
	if len(turn.Recorded.Calls) == 0 {
		return "answer"
	}
	return toolOf(turn.Recorded.Calls[0])
}

func summarizeArm(r *AgentRuns, arm RunArm, countText bool) RunSummary {
	out := RunSummary{Arm: arm}
	var costSum float64
	costRuns := 0
	actions := map[string]*ActionCount{}
	var order []string
	for _, run := range r.Runs {
		levels := RunLevels(run, arm.ID, countText)
		last := 0
		incomplete := len(run.Turns) == 0
		cost, priced := 0.0, len(run.Turns) > 0
		for i, turn := range run.Turns {
			last = levels[i].Level
			if reply, ok := turn.Arms[arm.ID]; !ok || reply.Kind == RunNone {
				incomplete = true
			}
			if reply := turn.Arms[arm.ID]; reply.CostUSD != nil {
				cost += *reply.CostUSD
			} else {
				priced = false
			}
			if levels[i].Off == nil {
				continue
			}
			name := recordedAction(turn)
			if actions[name] == nil {
				actions[name] = &ActionCount{Action: name}
				order = append(order, name)
			}
			actions[name].Of++
			if *levels[i].Off {
				actions[name].Off++
			}
		}
		if incomplete {
			out.Incomplete++
			continue
		}
		out.Spread[min(last, 3)]++
		if priced {
			costSum += cost
			costRuns++
		}
	}
	if costRuns > 0 {
		mean := costSum / float64(costRuns)
		out.CostUSD = &mean
	}
	for _, name := range order {
		out.ByAction = append(out.ByAction, *actions[name])
	}
	sort.SliceStable(out.ByAction, func(a, b int) bool {
		x, y := out.ByAction[a], out.ByAction[b]
		return x.Off*y.Of > y.Off*x.Of
	})
	return out
}

// SummarizeRuns is every treatment across the runs, the one that keeps the
// most runs on the recorded path first, and production's own rerun, or nil
// when the map made none.
func SummarizeRuns(r *AgentRuns, countText bool) ([]RunSummary, *RunSummary) {
	var models []RunSummary
	var rerun *RunSummary
	for _, arm := range r.Arms {
		summary := summarizeArm(r, arm, countText)
		if arm.Rerun {
			rerun = &summary
			continue
		}
		models = append(models, summary)
	}
	if rerun != nil && rerun.CostUSD != nil && *rerun.CostUSD > 0 {
		for i := range models {
			if models[i].CostUSD != nil {
				change := *models[i].CostUSD / *rerun.CostUSD - 1
				models[i].CostChange = &change
			}
		}
	}
	sort.SliceStable(models, func(a, b int) bool {
		if models[a].On() == models[b].On() {
			return models[a].Incomplete < models[b].Incomplete
		}
		return models[a].On() > models[b].On()
	})
	return models, rerun
}

// BriefArguments is a call's arguments in a few words: the decisions,
// "name value" joined by commas, in the order written, without prose.
func BriefArguments(raw json.RawMessage) string {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return strings.TrimSpace(string(raw))
	}
	var parts []string
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			break
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			break
		}
		name, _ := key.(string)
		var text string
		if json.Unmarshal(value, &text) == nil {
			if strings.ContainsAny(strings.TrimSpace(text), " \t\n") {
				continue
			}
			parts = append(parts, name+" "+text)
			continue
		}
		parts = append(parts, name+" "+string(value))
	}
	return strings.Join(parts, ", ")
}

// ActLines is an action as lines of two parts: the tool and its arguments
// in brief, or "answer" and the text on one line.
func ActLines(act RunAct) [][2]string {
	if len(act.Calls) == 0 {
		return [][2]string{{"answer", strings.Join(strings.Fields(act.Text), " ")}}
	}
	out := make([][2]string, len(act.Calls))
	for i, call := range act.Calls {
		out[i] = [2]string{toolOf(call), BriefArguments(call.Arguments)}
	}
	return out
}
