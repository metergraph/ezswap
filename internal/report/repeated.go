package report

import (
	"strings"

	"github.com/metergraph/ezswap/internal/core"
	"github.com/metergraph/ezswap/internal/types"
)

// readReplay aligns repeated calls to the recording on the selected fields.
// The saved output stays intact. Ignored arguments may change the lexical
// order of two calls, even though every decision stayed the same.
func readReplay(kase types.Case, control reading, replay *types.Replay, paths []string) reading {
	out := read(replay.Output)
	if kase.Step == nil || (kase.Step.FromToolCall != nil && !*kase.Step.FromToolCall) || (replay.FromToolCall != nil && !*replay.FromToolCall) {
		return out
	}
	args, _ := out.at("$.arguments")
	obj, ok := args.(*core.Object)
	if !ok || obj.Len() < 2 {
		return out
	}
	groups := map[string][]string{}
	for _, key := range obj.Keys() {
		name, _, _ := strings.Cut(key, "#")
		groups[name] = append(groups[name], key)
	}
	fields := map[string][]string{}
	for _, path := range paths {
		tokens, ok := core.ParsePath(path)
		if ok && len(tokens) >= 2 && tokens[0].Key == "arguments" && control.answers(path) {
			key := tokens[1].Key
			fields[key] = append(fields[key], path)
		}
	}
	for _, keys := range groups {
		if len(keys) > 1 {
			alignCalls(control, out, obj, keys, fields)
		}
	}
	return out
}

// Each replay call may satisfy only one recorded occurrence. When different
// occurrences track different fields, reassign an earlier match if necessary.
// Only occurrences with selected fields participate (at most parts.MaxPaths).
func alignCalls(control, out reading, obj *core.Object, keys []string, fields map[string][]string) {
	values := make([]any, len(keys))
	for i, key := range keys {
		values[i], _ = obj.Get(key)
	}
	matches := map[string][]int{}
	for i, key := range keys {
		if len(fields[key]) == 0 {
			continue
		}
		for j, value := range values {
			obj.Set(key, value)
			same := true
			for _, path := range fields[key] {
				if differs(control, out, path) {
					same = false
					break
				}
			}
			if same {
				matches[key] = append(matches[key], j)
			}
		}
		obj.Set(key, values[i])
	}
	assigned := map[int]string{}
	var match func(string, map[int]bool) bool
	match = func(key string, seen map[int]bool) bool {
		for _, j := range matches[key] {
			if seen[j] {
				continue
			}
			seen[j] = true
			previous, used := assigned[j]
			if !used || match(previous, seen) {
				assigned[j] = key
				return true
			}
		}
		return false
	}
	for _, key := range keys {
		if len(fields[key]) > 0 {
			match(key, map[int]bool{})
		}
	}
	filled := map[string]bool{}
	var rest []any
	for j, value := range values {
		if key, ok := assigned[j]; ok {
			obj.Set(key, value)
			filled[key] = true
		} else {
			rest = append(rest, value)
		}
	}
	for _, key := range keys {
		if !filled[key] {
			obj.Set(key, rest[0])
			rest = rest[1:]
		}
	}
}
