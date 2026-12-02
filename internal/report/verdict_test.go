package report

import (
	"strings"
	"testing"

	"github.com/metergraph/ezswap/internal/types"
)

func TestVerdictsSayWhereAModelBehavesLikeTheOneInUse(t *testing.T) {
	cheaper, dearer := -0.9, 0.2
	part := func(name string, results ...string) MapPart {
		p := MapPart{Name: name}
		for i, r := range results {
			cost := &cheaper
			if i == 2 {
				cost = &dearer
			}
			p.Treatments = append(p.Treatments, MapTreatment{Result: r, CostPerCallChange: cost})
		}
		return p
	}
	m := &Map{
		Treatments: []types.Treatment{{Label: "a/all"}, {Label: "a/some"}, {Label: "a/none"}, {Label: "a/unknown"}},
		Parts: []MapPart{
			part("route", ResultWithinNoise, ResultWithinNoise, ResultBeyondNoise, ResultTooFewCalls),
			part("page", ResultWithinNoise, ResultBeyondNoise, ResultBeyondNoise, ResultNotComparable),
			part("draft", ResultNotComparable, ResultNotComparable, ResultNotComparable, ResultNotComparable),
		},
	}
	got := Verdicts(m)
	for i, want := range []struct{ kind, text string }{
		{VerdictSwitch, "A candidate to switch: it behaves like the model in use on all 2 parts that could be compared. It costs 90% less per call. 1 part could not be compared."},
		{VerdictPartly, "A candidate for 1 of 2 parts. It differs on: page. It costs 90% less per call. 1 part could not be compared."},
		{VerdictDiffers, "Not a like-for-like swap: it differs from the model in use on all 2 parts that could be compared. 1 part could not be compared."},
		{VerdictUnknown, "Not enough to say: no part had enough comparable cases."},
	} {
		if got[i].Kind != want.kind || got[i].Line != want.text {
			t.Errorf("%s: %s %q", m.Treatments[i].Label, got[i].Kind, got[i].Line)
		}
	}
	if strings.Contains(got[0].Line+got[1].Line+got[2].Line, "better") || strings.Contains(got[2].Line, "worse") {
		t.Error("a verdict judges quality")
	}
}
