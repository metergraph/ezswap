package mapview

// The explorer's screens for an agent: which model makes the agent's
// decisions, where the chosen one decides differently, and one run turn by
// turn. They are the first screens of a map that holds agent runs; the grid
// of parts is one key away.

import (
	"fmt"
	"strings"

	"github.com/metergraph/ezswap/internal/core"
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

// barChars are a run bar's cells: same, then 1, 2 and 3 or more turns
// different; and the tick that marks the rerun.
func barChars(c ctx) ([4]string, string) {
	if c.ascii {
		return [4]string{"=", "-", "+", "#"}, "|"
	}
	return [4]string{"█", "░", "▒", "█"}, "┆"
}

// runBar is the runs of one model as a bar `width` cells wide, the rerun's
// count marked by a tick.
func runBar(c ctx, spread [4]int, total, width int, tick *int) string {
	chars, mark := barChars(c)
	cells := make([]int, 0, width)
	// Largest-remainder rounding, so the cells sum to the width.
	used := 0
	type share struct{ level, cells, rest int }
	shares := make([]share, 4)
	for level, n := range spread {
		exact := n * width
		shares[level] = share{level, exact / max(1, total), exact % max(1, total)}
		used += shares[level].cells
	}
	for used < width {
		best := 0
		for i := range shares {
			if shares[i].rest > shares[best].rest {
				best = i
			}
		}
		shares[best].cells++
		shares[best].rest = -1
		used++
	}
	for _, sh := range shares {
		for k := 0; k < sh.cells; k++ {
			cells = append(cells, sh.level)
		}
	}
	at := -1
	if tick != nil && total > 0 {
		at = min(width-1, *tick*width/total)
	}
	var b strings.Builder
	for i, level := range cells {
		switch {
		case i == at:
			b.WriteString(c.p.Bold(mark))
		case level == 0:
			b.WriteString(c.p.Muted(chars[0]))
		default:
			b.WriteString(c.p.Hue(beyondHue, chars[level]))
		}
	}
	return b.String()
}

// shareBar is `off` of `of` as a bar, the rerun's share marked by a tick.
func shareBar(c ctx, off, of, width int, tick float64, hasTick bool) string {
	fill, track, mark := "█", "░", "┆"
	if c.ascii {
		fill, track, mark = "#", ".", "|"
	}
	filled := 0
	if of > 0 {
		filled = (off*width + of/2) / of
	}
	at := -1
	if hasTick {
		at = min(width-1, int(tick*float64(width)))
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		switch {
		case i == at:
			b.WriteString(c.p.Bold(mark))
		case i < filled:
			b.WriteString(c.p.Hue(beyondHue, fill))
		default:
			b.WriteString(c.p.Muted(track))
		}
	}
	return b.String()
}

func costChange(change *float64) string {
	if change == nil {
		return ""
	}
	return percent(change)
}

// agentLines is the first screen: one row per model, then where the chosen
// model decides differently, by turn and by recorded decision.
func agentLines(s State, c ctx) []string {
	runs := s.Data.Runs
	models, rerun := s.summaries()
	total := len(runs.Runs)
	name := runs.Agent
	if name == "" {
		name = "the agent"
	}
	lines := []string{"",
		" " + c.p.Bold("Which model makes "+term.CleanLine(name)+"'s decisions?"),
		" " + c.p.Muted(fmt.Sprintf("%d runs on %s, each turn replayed from the recorded history.", total, term.CleanLine(runs.Production))),
		"",
	}
	nameW := 8
	for _, m := range models {
		nameW = max(nameW, term.Width(term.CleanLine(m.Arm.Label)))
	}
	nameW = min(nameW, 28)
	barW := max(12, min(60, c.w-nameW-28))
	var tick *int
	if rerun != nil {
		on := rerun.On()
		tick = &on
	}
	lines = append(lines, " "+c.p.Muted("   "+term.PadEnd("", nameW)+"  "+term.PadStart("COST/RUN", 9)+"  "+term.PadStart("SAME", 5)))
	for i, m := range models {
		mark := "   "
		label := term.PadEnd(c.cut(m.Arm.Label, nameW), nameW)
		if i == s.Model {
			mark = c.p.Bold(c.g(" › ", " > "))
			label = c.p.Bold(label)
		}
		lines = append(lines, " "+mark+label+"  "+term.PadStart(costChange(m.CostChange), 9)+"  "+
			c.p.Bold(term.PadStart(fmt.Sprint(m.On()), 5))+"  "+runBar(c, m.Spread, total, barW, tick))
	}
	chars, mark := barChars(c)
	legend := c.p.Muted(chars[0]) + c.p.Muted(" same  ") +
		c.p.Hue(beyondHue, chars[1]) + c.p.Muted(" 1 turn off  ") +
		c.p.Hue(beyondHue, chars[2]) + c.p.Muted(" 2  ") + c.p.Hue(beyondHue, chars[3]) + c.p.Muted(" 3+")
	lines = append(lines, "", "    "+legend)
	if rerun != nil {
		again := fmt.Sprintf(" %s rerun: %d", term.CleanLine(runs.Production), rerun.On())
		if rerun.CostUSD != nil {
			again += c.g(" · ", " | ") + core.FormatUSD(*rerun.CostUSD) + " a run"
		}
		legend += "    " + c.p.Bold(mark) + c.p.Muted(again)
	}
	lines[len(lines)-1] = "    " + legend

	chosen := models[min(s.Model, len(models)-1)]
	lines = append(lines, "", " "+c.p.Bold("Where "+term.CleanLine(chosen.Arm.Label)+" decides differently"), "")
	left := turnTable(c, chosen)
	leftW := 0
	for _, l := range left {
		leftW = max(leftW, term.Width(l))
	}
	// Side by side when there is room for a bar worth reading.
	beside := c.w-leftW-8 >= 52
	room := c.w - 4
	if beside {
		room = c.w - leftW - 8
	}
	right := actionBars(c, chosen, rerun, room)
	if beside {
		for i := 0; i < max(len(left), len(right)); i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			lines = append(lines, " "+term.PadEnd(l, leftW)+"      "+r)
		}
		return lines
	}
	for _, l := range left {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	for _, r := range right {
		lines = append(lines, " "+r)
	}
	return lines
}

// turnTable is the runs at each level after each turn.
func turnTable(c ctx, m report.RunSummary) []string {
	labels := []string{"same", "1 turn off", "2", "3+"}
	head := "   " + term.PadEnd("AFTER TURN", 12)
	for turn := range m.AfterTurn {
		head += term.PadStart(fmt.Sprint(turn+1), 5)
	}
	lines := []string{c.p.Muted(head)}
	for level, label := range labels {
		row := "   " + term.PadEnd(label, 12)
		for _, counts := range m.AfterTurn {
			cell := ""
			if counts[level] > 0 {
				cell = fmt.Sprint(counts[level])
			}
			cell = term.PadStart(cell, 5)
			if level > 0 {
				cell = c.p.Hue(beyondHue, cell)
			}
			row += cell
		}
		lines = append(lines, row)
	}
	return lines
}

// actionBars is the turns the model decided differently at, by what the
// recording did there.
func actionBars(c ctx, m report.RunSummary, rerun *report.RunSummary, room int) []string {
	nameW := 8
	for _, a := range m.ByAction {
		nameW = max(nameW, term.Width(term.CleanLine(a.Action)))
	}
	nameW = min(nameW, 24)
	noise := map[string]float64{}
	if rerun != nil {
		for _, a := range rerun.ByAction {
			if a.Of > 0 {
				noise[a.Action] = float64(a.Off) / float64(a.Of)
			}
		}
	}
	barW := max(8, min(24, room-nameW-18))
	lines := []string{c.p.Muted("   RECORDED ACTION")}
	for _, a := range m.ByAction {
		share, has := noise[a.Action]
		lines = append(lines, "   "+term.PadEnd(c.cut(a.Action, nameW), nameW)+"  "+shareBar(c, a.Off, a.Of, barW, share, has)+"  "+
			c.p.Bold(term.PadStart(fmt.Sprint(a.Off), 3))+c.p.Muted(fmt.Sprintf(" of %d", a.Of)))
	}
	return lines
}

// runLines is one run: the recorded turns down the left, the chosen model's
// action beside each, set one step further right for every turn where it
// decided differently.
func runLines(s State, c ctx) []string {
	runs := s.Data.Runs
	run := runs.Runs[min(s.Run, len(runs.Runs)-1)]
	m := s.chosen()
	levels := report.RunLevels(run, m.Arm.ID, s.CountText)
	differ := s.differing(run)
	verdict := "same on every turn"
	if differ > 0 {
		verdict = fmt.Sprintf("%d of %d turns off", differ, len(run.Turns))
	}
	lines := []string{"",
		" " + c.p.Bold(term.CleanLine(m.Arm.Label)) + c.p.Muted(fmt.Sprintf(" on run %d of %d", s.Run+1, len(runs.Runs))+c.g(" · ", " | ")+term.CleanLine(run.ID)+c.g(" · ", " | ")) + verdict,
		"",
	}
	for _, l := range term.Wrap(term.CleanLine(run.Text), min(c.w-2, 88)) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	turnW := 6
	leftW := max(24, (c.w-turnW-4)*45/100)
	rightW := max(20, c.w-turnW-leftW-4)
	lines = append(lines,
		" "+c.p.Muted(term.PadEnd("TURN", turnW)+term.PadEnd(c.cut(runs.Production+" (recorded)", leftW-2), leftW)+c.cut(m.Arm.Label, rightW)),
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
		indent := strings.Repeat("   ", min(level.Level, 6))
		room := max(12, rightW-term.Width(indent)-2)
		switch {
		case level.Off == nil:
			right = append(right, indent+c.p.Muted(term.CleanLine(reply.Note)))
		case !*level.Off && reply.Kind == report.RunText:
			right = append(right, indent+c.p.Muted("~ reworded answer, not counted"))
		case !*level.Off:
			right = append(right, indent+c.p.Muted("= "+term.CleanLine(reply.Note)))
		default:
			// The step to the right: this turn left the recorded path.
			step := strings.Repeat("   ", level.Level-1) + c.p.Hue(beyondHue, c.g("╰─ ", "\\_ "))
			for k, line := range report.ActLines(*reply.Act) {
				lead := indent
				if k == 0 {
					lead = step
				}
				right = append(right, lead+two(line[0], line[1], room))
			}
			right = append(right, indent+c.p.Hue(beyondHue, c.cut(reply.Note, room)))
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
