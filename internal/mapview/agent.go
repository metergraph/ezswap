package mapview

// The explorer's screens for an agent: which model makes the agent's
// decisions, where the chosen one decides differently, and one run turn by
// turn. They are the first screens of a map that holds agent runs; the grid
// of parts is one key away.

import (
	"fmt"
	"strings"

	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/term"
)

// summaries is every model across the runs, best first, and the rerun.
func (s State) summaries() ([]report.RunSummary, *report.RunSummary) {
	return report.SummarizeRuns(s.Data.Runs, s.CountText)
}

// chosen is the selected model's summary.
func (s State) chosen() report.RunSummary {
	models, _ := s.summaries()
	return models[min(max(0, s.Model), len(models)-1)]
}

// differing is how many replayed turns of a run the chosen model decided
// differently at.
func (s State) differing(run report.AgentRun) int {
	levels := report.RunLevels(run, s.chosen().Arm.ID, s.CountText)
	if len(levels) == 0 {
		return 0
	}
	return levels[len(levels)-1].Level
}

// nextDiffering is the first run at or after from, wrapping, where the
// chosen model decides differently at least `least` times; -1 when none.
func (s State) nextDiffering(from, least int) int {
	runs := s.Data.Runs.Runs
	for k := 0; k < len(runs); k++ {
		i := (from + k) % len(runs)
		if s.differing(runs[i]) >= least {
			return i
		}
	}
	return -1
}

func reduceAgent(s State, key Key) State {
	models, _ := s.summaries()
	switch key {
	case "q", "escape":
		s.Quit = true
	case "up", "k":
		s.Model = max(0, s.Model-1)
	case "down", "j":
		s.Model = min(len(models)-1, s.Model+1)
	case "t":
		// The order of the models can change: keep the same one chosen.
		id := s.chosen().Arm.ID
		s.CountText = !s.CountText
		models, _ = s.summaries()
		for i, m := range models {
			if m.Arm.ID == id {
				s.Model = i
			}
		}
	case "g", "tab":
		s.View = ViewGrid
	case "enter", " ", "right", "l":
		// Open on a run that shows it: two turns different, else one.
		run := s.nextDiffering(0, 2)
		if run < 0 {
			run = s.nextDiffering(0, 1)
		}
		s.Run, s.Scroll, s.View = max(0, run), 0, ViewRun
	}
	return s
}

func reduceRun(s State, key Key) State {
	n := len(s.Data.Runs.Runs)
	page := max(1, s.Rows-8)
	switch key {
	case "q":
		s.Quit = true
	case "escape", "backspace", "h":
		s.View, s.Scroll = ViewAgent, 0
	case "left", "p":
		s.Run, s.Scroll = (s.Run-1+n)%n, 0
	case "right", "l":
		s.Run, s.Scroll = (s.Run+1)%n, 0
	case "n", "enter", " ":
		if next := s.nextDiffering(s.Run+1, 1); next >= 0 {
			s.Run, s.Scroll = next, 0
		}
	case "up", "k":
		s.Scroll = max(0, s.Scroll-1)
	case "down", "j":
		s.Scroll++
	case "pageup":
		s.Scroll = max(0, s.Scroll-page)
	case "pagedown":
		s.Scroll += page
	}
	return s
}

// sameBar is `same` of `of` as a bar: green for the share that matched the
// recording, shade for the rest. Every bar on an agent's screens is this one.
func sameBar(c ctx, same, of, width int, quiet bool) string {
	fill, rest := "█", "░"
	if c.ascii {
		fill, rest = "#", "."
	}
	filled := 0
	if of > 0 {
		filled = (same*width + of/2) / of
	}
	left, right := strings.Repeat(fill, filled), strings.Repeat(rest, width-filled)
	if quiet {
		return c.p.Muted(left + right)
	}
	return c.p.Hue(sameHue, left) + c.p.Muted(right)
}

// count is "29 of 48", the first number bold.
func count(c ctx, same, of int) string {
	return c.p.Bold(term.PadStart(fmt.Sprint(same), 4)) + c.p.Muted(fmt.Sprintf(" of %d", of))
}

// turnsSame is the turns a model decided the same at, and the turns
// compared, across every recorded action.
func turnsSame(m report.RunSummary) (int, int) {
	same, of := 0, 0
	for _, a := range m.ByAction {
		same += a.Of - a.Off
		of += a.Of
	}
	return same, of
}

// agentLines is the first screen. Everything on it is one measure: how
// often a model did what the recording did. First by run, one row per model
// with the recording's own model run again as the last row; then, for the
// chosen model, by what the recording did at a turn.
func agentLines(s State, c ctx) []string {
	runs := s.Data.Runs
	models, rerun := s.summaries()
	total := len(runs.Runs)
	name, production := runs.Agent, term.CleanLine(runs.Production)
	if name == "" {
		name = "the agent"
	}
	lines := []string{"",
		" " + c.p.Bold("Which model makes "+term.CleanLine(name)+"'s decisions?"),
		"",
	}
	again := production + " again"
	nameW := term.Width(again)
	for _, m := range models {
		nameW = max(nameW, term.Width(term.CleanLine(m.Arm.Label)))
	}
	nameW = min(nameW, 30)
	reserve := 0
	for _, m := range models {
		if m.Incomplete > 0 {
			reserve = 18
			break
		}
	}
	if rerun != nil && rerun.Incomplete > 0 {
		reserve = 18
	}
	barW := max(5, min(40, c.w-nameW-34-reserve))
	lines = append(lines, " "+c.p.Muted("   "+term.PadEnd("", nameW)+"  "+term.PadStart("COST", 5)+"   RUNS DONE THE SAME WAY AS "+strings.ToUpper(production)))
	row := func(mark, label, cost string, m report.RunSummary, quiet bool) string {
		suffix := ""
		if m.Incomplete > 0 {
			suffix = fmt.Sprintf(" (%d incomplete)", m.Incomplete)
		}
		return " " + mark + label + "  " + term.PadStart(cost, 5) + "   " + sameBar(c, m.On(), total, barW, quiet) + " " + count(c, m.On(), total) + suffix
	}
	for i, m := range models {
		name := m.Arm.Label
		// Long labels can differ only at the end. Keep a stable arm ID in view.
		if term.Width(term.CleanLine(name)) > nameW {
			name = m.Arm.ID + " " + name
		}
		mark, label := "   ", term.PadEnd(c.cut(name, nameW), nameW)
		if i == s.Model {
			mark, label = c.p.Bold(c.g(" › ", " > ")), c.p.Bold(label)
		}
		lines = append(lines, row(mark, label, costChange(m.CostChange), m, false))
	}
	if rerun != nil {
		// The same model run a second time: what "no change" scores.
		lines = append(lines, row("   ", c.p.Muted(term.PadEnd(c.cut(again, nameW), nameW)), "", *rerun, true))
	}

	chosen := models[min(s.Model, len(models)-1)]
	label := term.CleanLine(chosen.Arm.Label)
	// The chosen model in a sentence.
	for _, v := range report.Verdicts(s.Data.Map) {
		if v.Model != chosen.Arm.Label {
			continue
		}
		lines = append(lines, "")
		for _, l := range term.Wrap(term.CleanLine(v.Line), min(c.w-6, 96)) {
			lines = append(lines, "    "+l)
		}
	}
	lines = append(lines, "", "", " "+c.p.Bold(label+", by what "+production+" did"), "")
	actW := 8
	for _, a := range chosen.ByAction {
		actW = max(actW, term.Width(term.CleanLine(a.Action)))
	}
	actW = min(max(actW, len("every turn")), 26)
	stepW := max(10, min(30, c.w-actW-44))
	noise := map[string]report.ActionCount{}
	if rerun != nil {
		for _, a := range rerun.ByAction {
			noise[a.Action] = a
		}
	}
	head := "   " + term.PadEnd(strings.ToUpper(production)+" DID", actW+2+0)
	if term.Width(head) > actW+5 {
		head = "   " + term.PadEnd("RECORDED", actW+2)
	}
	lines = append(lines, " "+c.p.Muted(head+term.PadEnd(strings.ToUpper(label)+" DID THE SAME", stepW+12)+"  "+strings.ToUpper(again)))
	line := func(action string, same, of int, againSame, againOf int, hasAgain bool) string {
		out := "   " + term.PadEnd(c.cut(action, actW), actW) + "  " + sameBar(c, same, of, stepW, false) + " " + term.PadEnd(count(c, same, of), 11)
		if hasAgain {
			out += "  " + c.p.Muted(fmt.Sprintf("%d of %d", againSame, againOf))
		}
		return out
	}
	same, of := turnsSame(chosen)
	if rerun != nil {
		againSame, againOf := turnsSame(*rerun)
		lines = append(lines, " "+line("every turn", same, of, againSame, againOf, true))
	} else {
		lines = append(lines, " "+line("every turn", same, of, 0, 0, false))
	}
	for _, a := range chosen.ByAction {
		n, has := noise[a.Action]
		lines = append(lines, " "+line(a.Action, a.Of-a.Off, a.Of, n.Of-n.Off, n.Of, has))
	}
	return lines
}

func costChange(change *float64) string {
	if change == nil {
		return ""
	}
	return percent(change)
}

// runLines is one run: what the recording did at each turn on the left, and
// what the chosen model did at that same turn on the right.
func runLines(s State, c ctx) []string {
	runs := s.Data.Runs
	run := runs.Runs[min(s.Run, len(runs.Runs)-1)]
	m := s.chosen()
	levels := report.RunLevels(run, m.Arm.ID, s.CountText)
	same := 0
	for _, l := range levels {
		if l.Off != nil && !*l.Off {
			same++
		}
	}
	lines := []string{"",
		" " + c.p.Bold(term.CleanLine(m.Arm.Label)) + c.p.Muted(fmt.Sprintf(" on run %d of %d", s.Run+1, len(runs.Runs))+c.g(" · ", " | ")+term.CleanLine(run.ID)+c.g(" · ", " | ")) +
			fmt.Sprintf("%d of %d turns the same", same, len(run.Turns)),
		"",
	}
	for _, l := range term.Wrap(term.CleanLine(run.Text), min(c.w-2, 88)) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	turnW := 6
	leftW := max(24, (c.w-turnW-4)/2)
	rightW := max(20, c.w-turnW-leftW-4)
	lines = append(lines,
		" "+c.p.Muted(term.PadEnd("TURN", turnW)+term.PadEnd(c.cut(runs.Production, leftW-2), leftW)+c.cut(m.Arm.Label, rightW)),
		" "+c.p.Line(strings.Repeat(c.g("─", "-"), max(1, c.w-3))))
	two := func(tool, rest string, width int) string {
		tool = term.CleanLine(tool)
		room := width - term.Width(tool) - 2
		if room < 4 || rest == "" {
			return c.p.Bold(c.cut(tool, width))
		}
		return c.p.Bold(tool) + "  " + c.p.Muted(c.cut(rest, room))
	}
	for i, turn := range run.Turns {
		var left, right []string
		for _, line := range report.ActLines(turn.Recorded) {
			left = append(left, two(line[0], line[1], leftW-2))
		}
		reply := turn.Arms[m.Arm.ID]
		level := levels[i]
		room := max(12, rightW-4)
		switch {
		case level.Off == nil:
			right = append(right, c.p.Muted(term.CleanLine(reply.Note)))
		case !*level.Off && reply.Kind == report.RunText:
			right = append(right, c.p.Hue(sameHue, "=")+c.p.Muted(" answered, in other words"))
		case !*level.Off:
			right = append(right, c.p.Hue(sameHue, "= the same"))
		default:
			mark := c.p.Bold(c.g("≠ ", "! "))
			for k, line := range report.ActLines(*reply.Act) {
				lead := "  "
				if k == 0 {
					lead = mark
				}
				right = append(right, lead+two(line[0], line[1], room))
			}
		}
		for k := 0; k < max(len(left), len(right)); k++ {
			l, r, n := "", "", ""
			if k < len(left) {
				l = left[k]
			}
			if k < len(right) {
				r = right[k]
			}
			if k == 0 {
				n = fmt.Sprint(turn.N)
			}
			lines = append(lines, " "+c.p.Muted(term.PadEnd(n, turnW))+term.PadEnd(l, leftW)+r)
		}
		lines = append(lines, "")
	}
	if run.Of > len(run.Turns) {
		lines = append(lines, " "+c.p.Muted(fmt.Sprintf("%d of %d turns not replayed", run.Of-len(run.Turns), run.Of)))
	}
	return lines
}
