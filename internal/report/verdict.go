package report

import (
	"fmt"
	"strconv"
	"strings"
)

// A verdict is the map or the rerun in a sentence per model: whether the
// model behaves like the one in use, where it does not, and what it costs.
// It reads only the labels and counts already worked out. It says "behaves
// like" and "differs", never "better" or "worse": that judgement is the
// reader's.

// Kinds of verdict.
const (
	// Behaves like the model in use everywhere it could be compared.
	VerdictSwitch = "switch"
	// Behaves like it in some places and not in others.
	VerdictPartly = "partly"
	// A rerun only: ends more tasks differently than a second run of the
	// recorded model does, but no more than the share set as close.
	VerdictClose = "close"
	// Differs everywhere it could be compared.
	VerdictDiffers = "differs"
	// Nothing could be compared.
	VerdictUnknown = "unknown"
)

// Verdict is one model in a sentence.
type Verdict struct {
	Label string `json:"label"`
	Model string `json:"model"`
	Kind  string `json:"kind"`
	// Parts within noise, beyond it, and with no label.
	Within     int      `json:"within"`
	Beyond     int      `json:"beyond"`
	Unlabelled int      `json:"unlabelled"`
	Differs    []string `json:"differs"`
	// The mean change in cost per call, as a fraction, or nil.
	CostChange *float64 `json:"costChange"`
	Line       string   `json:"line"`
}

func costPhrase(change *float64) string {
	if change == nil {
		return ""
	}
	percent := int(*change*100 - 0.5)
	if *change >= 0 {
		percent = int(*change*100 + 0.5)
	}
	switch {
	case percent < 0:
		return fmt.Sprintf(" It costs %d%% less per call.", -percent)
	case percent > 0:
		return fmt.Sprintf(" It costs %d%% more per call.", percent)
	}
	return " It costs about the same per call."
}

func partsWord(n int) string {
	if n == 1 {
		return "1 part"
	}
	return fmt.Sprintf("%d parts", n)
}

// Verdicts is each treatment of a map in a sentence, in the map's order.
func Verdicts(m *Map) []Verdict {
	out := make([]Verdict, len(m.Treatments))
	for ti, t := range m.Treatments {
		v := Verdict{Label: Letter(ti), Model: t.Label, Differs: []string{}, CostChange: SummaryCost(m, ti)}
		for _, part := range m.Parts {
			switch part.Treatments[ti].Result {
			case ResultWithinNoise:
				v.Within++
			case ResultBeyondNoise:
				v.Beyond++
				v.Differs = append(v.Differs, part.Name)
			default:
				v.Unlabelled++
			}
		}
		labelled := v.Within + v.Beyond
		production := "the model in use"
		switch {
		case labelled == 0:
			v.Kind = VerdictUnknown
			v.Line = "Not enough to say: no part had enough comparable cases."
		case v.Beyond == 0:
			v.Kind = VerdictSwitch
			v.Line = fmt.Sprintf("A candidate to switch: it behaves like %s on all %s that could be compared.", production, partsWord(labelled))
		case v.Within == 0:
			v.Kind = VerdictDiffers
			v.Line = fmt.Sprintf("Not a like-for-like swap: it differs from %s on all %s that could be compared.", production, partsWord(labelled))
		default:
			v.Kind = VerdictPartly
			v.Line = fmt.Sprintf("A candidate for %d of %s. It differs on: %s.", v.Within, partsWord(labelled), strings.Join(v.Differs, ", "))
		}
		if v.Kind == VerdictSwitch || v.Kind == VerdictPartly {
			v.Line += costPhrase(v.CostChange)
		}
		if v.Unlabelled > 0 && labelled > 0 {
			v.Line += fmt.Sprintf(" %s could not be compared.", strings.ToUpper(partsWord(v.Unlabelled)[:1])+partsWord(v.Unlabelled)[1:])
		}
		out[ti] = v
	}
	return out
}

// RerunVerdicts works the verdicts of a rerun out again, for a file written
// before it had them.
func RerunVerdicts(t *Trajectories) { Derive(t) }

// rerunVerdicts writes each pass's verdict into the summary: whether it ends
// tasks differently more often than the baseline's own model does when it
// is run again, by the paired sign test the map uses.
func rerunVerdicts(t *Trajectories) {
	var again *TrajArm
	for i := range t.Arms {
		if t.Arms[i].Again {
			again = &t.Arms[i]
		}
	}
	closeShare := DefaultClosePercent
	if t.ClosePercent != nil {
		closeShare = *t.ClosePercent
	}
	for i := range t.Summary {
		s := &t.Summary[i]
		s.Kind, s.Verdict = "", ""
		if s.Arm.Baseline || s.Ran == 0 {
			continue
		}
		differ := s.Ran - s.Same
		// A pass that did not run every recorded task cannot be read as a
		// whole: say how far it got, and give it no mark.
		if s.Ran < len(t.Tasks) {
			s.Kind = VerdictUnknown
			s.Verdict = fmt.Sprintf("Ran %d of the %d recorded tasks, so it cannot be read as a whole. Of those %d, %d ended differently.", s.Ran, len(t.Tasks), s.Ran, differ)
			continue
		}
		if s.Arm.Again {
			s.Verdict = fmt.Sprintf("The same model, run again, ends %d of %d tasks differently. Read the others against that.", differ, s.Ran)
			continue
		}
		if again == nil {
			s.Verdict = fmt.Sprintf("Ends %d of %d tasks differently. With no second run of the recorded model, there is nothing to read that against.", differ, s.Ran)
			continue
		}
		onlyPass, onlyAgain := 0, 0
		for _, task := range t.Tasks {
			run, base := task.Runs[s.Arm.ID], task.Runs[again.ID]
			if run == nil || base == nil {
				continue
			}
			switch {
			case !run.Same && base.Same:
				onlyPass++
			case run.Same && !base.Same:
				onlyAgain++
			}
		}
		switch {
		case differ == 0:
			s.Kind, s.Verdict = VerdictSwitch, "A candidate to switch: every task ended in the same state."
		case PairedTest(onlyPass, onlyAgain) && float64(differ)*100 <= closeShare*float64(s.Ran):
			s.Kind = VerdictClose
			s.Verdict = fmt.Sprintf("Close, not like-for-like: it ends %d of %d tasks differently, more than a second run of the recorded model does, and within the %s%% counted as close.", differ, s.Ran, strconv.FormatFloat(closeShare, 'f', -1, 64))
		case PairedTest(onlyPass, onlyAgain):
			s.Kind = VerdictDiffers
			s.Verdict = fmt.Sprintf("Not a like-for-like swap: it ends %d of %d tasks differently, more than a second run of the recorded model does.", differ, s.Ran)
		default:
			s.Kind = VerdictSwitch
			s.Verdict = fmt.Sprintf("A candidate to switch: it ends %d of %d tasks differently, no more than a second run of the recorded model does.", differ, s.Ran)
		}
	}
}
