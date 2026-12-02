// Package rerunview is the interactive view of a rerun: every pass of the
// agent as a row, and one task's paths, each model's own, side by side.
// Like the map explorer it is a pure state and reducer, a pure frame, and a
// thin Bubble Tea layer (program.go).
package rerunview

import (
	"fmt"
	"sort"
	"strings"

	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/term"
)

// Views.
const (
	ViewPasses = iota
	ViewTask
)

// sameHue is the logo's green: a task that ended in the recording's state.
const sameHue = "#60AC98"

// Data is what the view shows.
type Data struct {
	Rerun *report.Trajectories
	// Where the HTML page is, or "".
	HTMLPath string
	ASCII    bool
	// The guided workflow's step, shown after the title, or "".
	Step string
}

// State is everything on screen. Reduce returns a new one.
type State struct {
	Data *Data
	View int
	// The chosen pass, an index into Rerun.Arms, and the task shown.
	Pass, Task int
	Scroll     int
	Help       bool
	Quit       bool
	OpenPage   bool
	Columns    int
	Rows       int
}

// NewState opens on the passes, the first model chosen.
func NewState(d *Data, columns, rows int) State {
	s := State{Data: d, Columns: max(1, columns), Rows: max(1, rows)}
	for i, arm := range d.Rerun.Arms {
		if !arm.Baseline && !arm.Again {
			s.Pass = i
			break
		}
	}
	return s
}

func (s State) arm() report.TrajArm { return s.Data.Rerun.Arms[s.Pass] }

// differs says the chosen pass ended a task in another state, or never ran it.
func (s State) differs(task int) bool {
	run := s.Data.Rerun.Tasks[task].Runs[s.arm().ID]
	return run == nil || (!run.Same && !s.arm().Baseline)
}

// nextDiffering is the first task at or after from, wrapping, that the
// chosen pass ended differently; -1 when none.
func (s State) nextDiffering(from int) int {
	n := len(s.Data.Rerun.Tasks)
	for k := 0; k < n; k++ {
		if i := (from + k) % n; s.differs(i) {
			return i
		}
	}
	return -1
}

// Reduce is the state after a key.
func Reduce(s State, key string) State {
	arms, tasks := len(s.Data.Rerun.Arms), len(s.Data.Rerun.Tasks)
	if s.Help {
		if key == "?" || key == "escape" || key == "q" || key == "enter" {
			s.Help = false
		}
		if key == "ctrl-c" {
			s.Quit = true
		}
		return s
	}
	switch key {
	case "ctrl-c", "q":
		s.Quit = true
		return s
	case "?":
		s.Help = true
		return s
	case "o":
		s.OpenPage = s.Data.HTMLPath != ""
		return s
	case "up", "k":
		s.Pass, s.Scroll = max(0, s.Pass-1), 0
		return s
	case "down", "j":
		s.Pass, s.Scroll = min(arms-1, s.Pass+1), 0
		return s
	}
	if tasks == 0 {
		if key == "escape" {
			s.Quit = true
		}
		return s
	}
	switch s.View {
	case ViewPasses:
		switch key {
		case "escape":
			s.Quit = true
		case "enter", " ", "right", "l":
			s.View, s.Scroll = ViewTask, 0
			if next := s.nextDiffering(0); next >= 0 {
				s.Task = next
			}
		}
	default:
		switch key {
		case "escape", "backspace", "h":
			s.View, s.Scroll = ViewPasses, 0
		case "left", "p":
			s.Task, s.Scroll = (s.Task-1+tasks)%tasks, 0
		case "right", "l":
			s.Task, s.Scroll = (s.Task+1)%tasks, 0
		case "n", "enter", " ":
			if next := s.nextDiffering(s.Task + 1); next >= 0 {
				s.Task, s.Scroll = next, 0
			}
		case "pagedown":
			s.Scroll += max(1, s.Rows/2)
		case "pageup":
			s.Scroll = max(0, s.Scroll-max(1, s.Rows/2))
		}
	}
	return s
}

// Resize is the state at a new terminal size.
func Resize(s State, columns, rows int) State {
	s.Columns, s.Rows = max(1, columns), max(1, rows)
	return s
}

type ctx struct {
	p     term.Paint
	w     int
	ascii bool
}

func (c ctx) g(fancy, plain string) string {
	if c.ascii {
		return plain
	}
	return fancy
}

func (c ctx) cut(text string, width int) string {
	return term.Truncate(term.CleanLine(text), max(1, width), c.g("…", "~"))
}

func tokens(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.1fk", v/1000)
	}
	return fmt.Sprintf("%.0f", v)
}

func usd(v *float64) string {
	switch {
	case v == nil:
		return ""
	case *v < 0.01:
		return fmt.Sprintf("$%.4f", *v)
	}
	return fmt.Sprintf("$%.3f", *v)
}

func label(arm report.TrajArm) string {
	if arm.Baseline {
		return arm.Label + " (recorded)"
	}
	return arm.Label
}

// bar is `same` of `of` as a bar, green for the share that ended the same.
func bar(c ctx, same, of, width int, quiet bool) string {
	filled := 0
	if of > 0 {
		filled = (same*width + of/2) / of
	}
	left, right := strings.Repeat(c.g("█", "#"), filled), strings.Repeat(c.g("░", "."), width-filled)
	if quiet {
		return c.p.Muted(left + right)
	}
	return c.p.Hue(sameHue, left) + c.p.Muted(right)
}

// passesLines is the first screen: one row per pass, then what the chosen
// pass did differently, by tool.
func passesLines(s State, c ctx) []string {
	t := s.Data.Rerun
	total := len(t.Tasks)
	name := t.Agent
	if name == "" {
		name = "The agent"
	}
	lines := []string{"", " " + c.p.Bold(term.CleanLine(name)+", run again on each model"), ""}
	nameW := 10
	for _, arm := range t.Arms {
		nameW = max(nameW, term.Width(term.CleanLine(label(arm))))
	}
	nameW = min(nameW, 34)
	barW := max(8, min(30, c.w-nameW-58))
	head := "   " + term.PadEnd("", nameW) + "  " + term.PadEnd("TASKS ENDING IN THE SAME STATE", barW+11) +
		term.PadStart("TURNS", 7) + term.PadStart("TOKENS", 8) + term.PadStart("COST", 9) + term.PadStart("TIME", 7)
	lines = append(lines, " "+c.p.Muted(head))
	for i, sum := range t.Summary {
		mark, text := "   ", term.PadEnd(c.cut(label(sum.Arm), nameW), nameW)
		quiet := sum.Arm.Baseline || sum.Arm.Again
		switch {
		case i == s.Pass:
			mark, text = c.p.Bold(c.g(" › ", " > ")), c.p.Bold(text)
		case quiet:
			text = c.p.Muted(text)
		}
		same := strings.Repeat(" ", barW+11)
		if !sum.Arm.Baseline {
			same = bar(c, sum.Same, total, barW, quiet) + " " + c.p.Bold(term.PadStart(fmt.Sprint(sum.Same), 3)) + c.p.Muted(term.PadEnd(fmt.Sprintf(" of %d", total), 7))
		}
		lines = append(lines, " "+mark+text+"  "+same+
			term.PadStart(fmt.Sprintf("%.1f", sum.Turns), 7)+term.PadStart(tokens(sum.Tokens), 8)+
			term.PadStart(usd(sum.CostUSD), 9)+term.PadStart(fmt.Sprintf("%.1fs", sum.LatencyMs/1000), 7))
	}
	lines = append(lines, "", " "+c.p.Muted("   Turns, tokens, cost and time are per task."))

	arm := s.arm()
	if arm.Baseline {
		return lines
	}
	never, also := map[string]int{}, map[string]int{}
	ended, more, fewer := 0, 0, 0
	for _, task := range t.Tasks {
		run, base := task.Runs[arm.ID], task.Runs[t.Arms[0].ID]
		if run == nil || base == nil {
			continue
		}
		if !run.Same {
			ended++
		}
		switch {
		case len(run.Turns) > len(base.Turns):
			more++
		case len(run.Turns) < len(base.Turns):
			fewer++
		}
		for _, m := range run.Missing {
			never[toolOf(m)]++
		}
		for _, m := range run.Extra {
			also[toolOf(m)]++
		}
	}
	lines = append(lines, "", " "+c.p.Bold(term.CleanLine(arm.Label)+" against the recording"), "")
	if verdict := t.Summary[s.Pass].Verdict; verdict != "" {
		for _, l := range term.Wrap(term.CleanLine(verdict), min(c.w-6, 96)) {
			lines = append(lines, " "+"   "+l)
		}
		lines = append(lines, "")
	}
	row := func(what, value string) {
		lines = append(lines, " "+"   "+c.p.Muted(term.PadEnd(what, 20))+value)
	}
	row("ended differently", fmt.Sprintf("%d of %d tasks", ended, total))
	row("took more turns", fmt.Sprintf("%d tasks", more))
	row("took fewer turns", fmt.Sprintf("%d tasks", fewer))
	if text := counts(never); text != "" {
		row("never did", text)
	}
	if text := counts(also); text != "" {
		row("also did", text)
	}
	return lines
}

// toolOf is the tool of an effect such as "escalate (team billing)".
func toolOf(effect string) string {
	name, _, _ := strings.Cut(effect, " (")
	return name
}

// counts is "escalate 11, page_security 1", the most frequent first.
func counts(m map[string]int) string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Slice(names, func(a, b int) bool {
		if m[names[a]] != m[names[b]] {
			return m[names[a]] > m[names[b]]
		}
		return names[a] < names[b]
	})
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%s %d", term.CleanLine(name), m[name])
	}
	return strings.Join(parts, ", ")
}

// path is a run as its turns in a line: "a + b → c → answer".
func path(c ctx, run *report.Trajectory) string {
	steps := make([]string, len(run.Turns))
	for i, turn := range run.Turns {
		names := make([]string, len(turn.Act.Calls))
		for k, line := range report.ActLines(turn.Act) {
			if k < len(names) {
				names[k] = line[0]
			}
		}
		if len(names) == 0 {
			steps[i] = "answer"
			continue
		}
		steps[i] = strings.Join(names, " + ")
	}
	return term.CleanLine(strings.Join(steps, c.g(" → ", " > ")))
}

// ending is how a run ended against the recording, in a line.
func ending(c ctx, arm report.TrajArm, run *report.Trajectory) string {
	switch {
	case arm.Baseline:
		return ""
	case run.Same:
		return c.p.Hue(sameHue, "= same end state")
	}
	var parts []string
	if len(run.Missing) > 0 {
		parts = append(parts, "never did "+strings.Join(run.Missing, ", "))
	}
	if len(run.Extra) > 0 {
		parts = append(parts, "also did "+strings.Join(run.Extra, ", "))
	}
	if len(parts) == 0 {
		parts = append(parts, "did not reach an answer")
	}
	return c.p.Bold(c.g("≠ ", "! ")) + term.CleanLine(strings.Join(parts, "; "))
}

// taskLines is one task: every pass's own path, then the chosen pass turn
// by turn.
func taskLines(s State, c ctx) []string {
	t := s.Data.Rerun
	task := t.Tasks[s.Task]
	lines := []string{"", " " + c.p.Bold(fmt.Sprintf("Task %d of %d", s.Task+1, len(t.Tasks))) + c.p.Muted(c.g(" · ", " | ")+term.CleanLine(task.ID)), ""}
	for _, l := range term.Wrap(term.CleanLine(task.Text), min(c.w-2, 88)) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	nameW := 10
	for _, arm := range t.Arms {
		nameW = max(nameW, term.Width(term.CleanLine(label(arm))))
	}
	nameW = min(nameW, 34)
	room := max(20, c.w-nameW-8)
	for i, arm := range t.Arms {
		mark, text := "   ", term.PadEnd(c.cut(label(arm), nameW), nameW)
		if i == s.Pass {
			mark, text = c.p.Bold(c.g(" › ", " > ")), c.p.Bold(text)
		}
		run := task.Runs[arm.ID]
		if run == nil {
			lines = append(lines, " "+mark+text+"  "+c.p.Muted("did not run this task"), "")
			continue
		}
		lines = append(lines, " "+mark+text+"  "+c.cut(path(c, run), room))
		if end := ending(c, arm, run); end != "" {
			lines = append(lines, " "+"   "+term.PadEnd("", nameW)+"  "+term.Truncate(end, room, c.g("…", "~")))
		}
		lines = append(lines, "")
	}
	arm := s.arm()
	run := task.Runs[arm.ID]
	if run == nil {
		return lines
	}
	facts := []string{fmt.Sprintf("%d turns", len(run.Turns)), tokens(run.Tokens) + " tokens"}
	if run.CostUSD != nil {
		facts = append(facts, usd(run.CostUSD))
	}
	facts = append(facts, fmt.Sprintf("%.1fs", run.LatencyMs/1000))
	lines = append(lines, " "+c.p.Bold(term.CleanLine(label(arm)))+c.p.Muted("   "+strings.Join(facts, c.g(" · ", " | "))), "")
	for i, turn := range run.Turns {
		for k, line := range report.ActLines(turn.Act) {
			n := "  "
			if k == 0 {
				n = term.PadStart(fmt.Sprint(i+1), 2)
			}
			tool := term.CleanLine(line[0])
			lines = append(lines, " "+"   "+c.p.Muted(n)+"  "+c.p.Bold(tool)+"  "+c.p.Muted(c.cut(line[1], max(10, c.w-term.Width(tool)-14))))
		}
	}
	return lines
}

// Screen says how a frame is drawn.
type Screen struct {
	Columns, Rows int
	Paint         term.Paint
	ASCII         bool
}

var helpText = []string{
	"A rerun is your agent run again on each model. A task ended in the same",
	"state when it made the same calls to the effect tools as the recording.",
	"",
	"Up, down    choose a pass",
	"Enter       its tasks, starting on one that ended differently",
	"Left, right step through tasks, n the next that ended differently",
	"Esc back, o opens the HTML page, q quits",
}

// ScreenLines is the frame as lines, one per row.
func ScreenLines(s State, o Screen) []string {
	columns, rows := max(30, o.Columns), max(8, o.Rows)
	c := ctx{p: o.Paint, w: columns - 1, ascii: o.ASCII}
	t := s.Data.Rerun
	logo := c.p.Brand(c.g(term.Logo, term.LogoASCII)) + " " + c.p.Bold("ezswap rerun")
	if s.Data.Step != "" {
		logo += "  " + c.p.Muted(s.Data.Step)
	}
	facts := []string{fmt.Sprintf("%d tasks", len(t.Tasks)), fmt.Sprintf("%d passes", len(t.Arms))}
	if len(t.EffectTools) > 0 {
		facts = append(facts, "end state: "+term.CleanLine(strings.Join(t.EffectTools, ", ")))
	}
	lines := []string{" " + logo + "  " + c.p.Muted(strings.Join(facts, c.g(" · ", " | "))), " " + c.p.Line(strings.Repeat(c.g("─", "-"), max(1, columns-4)))}
	var body []string
	keys := []string{c.g("↑↓", "up, down") + " pass", "enter tasks", "q quit"}
	switch {
	case len(t.Tasks) == 0:
		body = []string{"", " The passes recorded no task to compare."}
	case s.View == ViewTask:
		body = taskLines(s, c)
		keys = []string{c.g("↑↓", "up, down") + " pass", c.g("←→", "left, right") + " task", "n next different", "esc back", "q quit"}
	default:
		body = passesLines(s, c)
	}
	height := rows - 3
	start := min(max(0, s.Scroll), max(0, len(body)-height))
	body = body[start:min(len(body), start+height)]
	lines = append(lines, body...)
	for len(lines) < rows-1 {
		lines = append(lines, "")
	}
	if s.Data.HTMLPath != "" {
		keys = append(keys[:len(keys)-1], "o page", keys[len(keys)-1])
	}
	lines = append(lines[:rows-1], c.p.Muted(" "+strings.Join(append(keys, "? help"), "   ")))
	if s.Help {
		inner := 0
		for _, l := range helpText {
			inner = max(inner, term.Width(l))
		}
		box := term.Box(helpText, term.BoxOptions{Width: min(c.w-2, inner+4), Title: "help", Chars: term.CharsetFor(c.ascii), Paint: c.p})
		top := max(2, (len(lines)-len(box))/2)
		left := max(0, (c.w-term.Width(box[0]))/2)
		for i, b := range box {
			if top+i < len(lines)-1 {
				lines[top+i] = strings.Repeat(" ", left) + b
			}
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if o.ASCII {
			l = term.ToAscii(l)
		}
		out[i] = " " + term.Fit(l, columns-1, term.AlignLeft, c.g("…", "~"))
	}
	return out
}

// Render is the frame joined by newlines.
func Render(s State, o Screen) string { return strings.Join(ScreenLines(s, o), "\n") }
