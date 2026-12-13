package parts

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/metergraph/ezswap/internal/core"
	"github.com/metergraph/ezswap/internal/types"
)

const (
	// MaxPaths is the most paths a part is compared on.
	MaxPaths = 10
	// MinCases is the fewest paired cases a part needs for a label.
	MinCases = 10

	ReasonFreeText = "free text"
	ReasonNoField  = "no comparable field"
	ReasonTooFew   = "under 10 cases"
)

// ComparedPaths is the paths one part is compared on, chosen from
// production's recorded outputs alone, so the choice is known before any
// spending and does not depend on what a treatment returns. Tracked paths
// come first; then ezswap's suggested fields (labels, numbers, lists, short
// text, each present in at least half the outputs); ignored paths are left
// out; at most MaxPaths are kept. With no path the reason says why:
// ReasonFreeText when fewer than half the outputs parse as JSON, else
// ReasonNoField.
func ComparedPaths(controlOutputs []*string, tracked, ignored []string) ([]string, string) {
	items := make([]any, len(controlOutputs))
	parsed := 0
	for i, output := range controlOutputs {
		var value any
		if output != nil {
			value = *output
			if core.ParseOutput(value).OK {
				parsed++
			}
		}
		items[i] = map[string]any{"control": map[string]any{"output": value}}
	}
	if len(items) == 0 || parsed*2 < len(items) {
		return nil, ReasonFreeText
	}
	var paths []string
	add := func(path string) {
		if len(paths) < MaxPaths && !slices.Contains(paths, path) && !slices.Contains(ignored, path) {
			paths = append(paths, path)
		}
	}
	for _, path := range tracked {
		add(path)
	}
	// Ask for enough that ignored and tracked paths do not crowd out the rest.
	for _, path := range core.SuggestedFields(items, MaxPaths+len(ignored)+len(tracked)) {
		add(path)
	}
	// A top-level key the recordings answer with an explicit null still
	// counts: "none" is an answer, and a model that fills one in (an id it
	// guessed, say) has changed it.
	for _, key := range answeredKeys(controlOutputs, (len(items)+1)/2) {
		add("$." + key)
	}
	if len(paths) == 0 {
		return nil, ReasonNoField
	}
	return paths, ""
}

// ComparedPathsOf is ComparedPaths for the cases of one part. In a part of
// agent steps, a tool argument written as prose (a search query, a message)
// is left out unless it is tracked: its wording differs between any two
// runs, and it is not a decision.
func ComparedPathsOf(cases []types.Case, tracked, ignored []string) ([]string, string) {
	outputs := make([]*string, len(cases))
	steps := len(cases) > 0
	for i, kase := range cases {
		outputs[i] = kase.Production.Output
		steps = steps && kase.Step != nil
	}
	if steps {
		ignored = append(append([]string(nil), ignored...), proseArguments(outputs, tracked)...)
	}
	return ComparedPaths(outputs, tracked, ignored)
}

// proseArguments is the paths of the step arguments that hold prose: text
// with a space in it in at least half of the recorded calls that give one.
func proseArguments(outputs []*string, tracked []string) []string {
	type seen struct{ values, prose int }
	counts := map[string]*seen{}
	var order []string
	for _, output := range outputs {
		if output == nil {
			continue
		}
		var action struct {
			Arguments map[string]map[string]any `json:"arguments"`
		}
		if json.Unmarshal([]byte(*output), &action) != nil {
			continue
		}
		for tool, arguments := range action.Arguments {
			for key, value := range arguments {
				text, ok := value.(string)
				if !ok {
					continue
				}
				path := core.KeyPath(core.KeyPath("$.arguments", tool), key)
				s := counts[path]
				if s == nil {
					s = &seen{}
					counts[path] = s
					order = append(order, path)
				}
				s.values++
				if strings.ContainsAny(strings.TrimSpace(text), " \t\n") {
					s.prose++
				}
			}
		}
	}
	slices.Sort(order)
	var out []string
	for _, path := range order {
		if s := counts[path]; s.prose*2 >= s.values && !slices.Contains(tracked, path) {
			out = append(out, path)
		}
	}
	return out
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// answeredKeys is the top-level keys at least half of the outputs hold,
// null or not, that some output holds as null and whose other values are
// labels, numbers or short text: fields the suggestions pass over because
// most outputs answer "none".
func answeredKeys(outputs []*string, half int) []string {
	type seen struct {
		count  int
		null   bool
		values []any
	}
	keys := map[string]*seen{}
	var order []string
	for _, output := range outputs {
		if output == nil {
			continue
		}
		parsed := core.ParseOutput(*output)
		object, ok := parsed.Value.(*core.Object)
		if !parsed.OK || !ok {
			continue
		}
		for _, key := range object.Keys() {
			if !plainKey.MatchString(key) {
				continue
			}
			value, _ := object.Get(key)
			s := keys[key]
			if s == nil {
				s = &seen{}
				keys[key] = s
				order = append(order, key)
			}
			s.count++
			if value == nil {
				s.null = true
			} else {
				s.values = append(s.values, value)
			}
		}
	}
	var out []string
	for _, key := range order {
		s := keys[key]
		if s.count < half || !s.null {
			continue
		}
		if len(s.values) > 0 {
			switch core.FieldKindOf(s.values) {
			case core.KindLabel, core.KindNumber, core.KindText:
			default:
				continue
			}
		}
		out = append(out, key)
	}
	return out
}
