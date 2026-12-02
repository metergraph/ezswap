// Package rerunview is the interactive view of a rerun: every pass of the
// agent as a row, and one task's paths, each model's own, side by side.
// Like the map explorer it is a pure state and reducer, a pure frame, and a
// thin Bubble Tea layer (program.go).
package rerunview

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/term"
)

// Views.
const (
	ViewPasses = iota
	ViewTask
)

// Panels of the first screen: one question each.
const (
	PanelPath = iota
	PanelCost
	PanelFinish
	panels
)

var panelNames = [panels]string{"Path", "Performance", "Finish"}

// sameHue is the logo's green: a task that ended in the recording's state.
// offHue is a task that ended in another.
const (
	sameHue   = "#60AC98"
	offHue    = "#E0825C"
	unsureHue = "#D9B25F"
)

// Data is what the view shows.
type Data struct {
	Rerun *report.Trajectories
	// Where the HTML page is, or "".
	HTMLPath string
	ASCII    bool
	// The guided workflow's step, shown after the title, or "".
	Step string
	// The settings file c opens in an editor, or "" for no such key.
	ConfigPath string
	// Reload reads the settings again after an edit, changes Rerun to match
	// and returns a line saying what it read. Nil: nothing is read again.
	Reload func() string
}

// State is everything on screen. Reduce returns a new one.
type State struct {
	Data *Data
	View int
	// The panel of the first screen.
	Panel int
	// Columns of the path panel drawn so far: the turns, then the end. The
	// program counts it up to reveal the panel a turn at a time.
	Shown int
	// The chosen pass, an index into Rerun.Arms, and the task shown.
	Pass, Task int
	Scroll     int
	Help       bool
	Quit       bool
	OpenPage   bool
	// c was pressed: the program opens the settings file in an editor.
	EditConfig bool
	// A line about the last edit of the settings file, until the next key.
	Notice  string
	Columns int
	Rows    int
}

// NewState opens on the passes, the first model chosen.
func NewState(d *Data, columns, rows int) State {
	s := State{Data: d, Columns: max(1, columns), Rows: max(1, rows)}
	s.Shown = pathTurns(d.Rerun) + 1
	for i, arm := range d.Rerun.Arms {
		if !arm.Baseline && !arm.Again {
			s.Pass = i
			break
		}
	}
	return s
}

func (s State) arm() report.TrajArm { return s.Data.Rerun.Arms[s.Pass] }

// pathTurns is how many turns the path panel shows: up to the last turn a
// run left the recording's path, at least two and at most four.
func pathTurns(t *report.Trajectories) int {
	last := 2
	for _, task := range t.Tasks {
		for _, run := range task.Runs {
			last = max(last, run.Diverged)
		}
	}
	return min(last, 4)
}

// Revealing says the path panel is still being drawn.
func (s State) Revealing() bool { return s.Shown <= pathTurns(s.Data.Rerun) }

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
	if key != "tick" {
		s.Notice = ""
	}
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
	case "c":
		s.EditConfig = s.Data.ConfigPath != ""
		return s
	case "tick":
		s.Shown = min(s.Shown+1, pathTurns(s.Data.Rerun)+1)
		return s
	case "1", "2", "3":
		if s.View == ViewPasses {
			s.Panel, s.Scroll = int(key[0]-'1'), 0
		}
		return s
	case "tab":
		if s.View == ViewPasses {
			s.Panel, s.Scroll = (s.Panel+1)%panels, 0
		}
		return s
	case "shift-tab":
		if s.View == ViewPasses {
			s.Panel, s.Scroll = (s.Panel+panels-1)%panels, 0
		}
		return s
	case "r":
		if s.View == ViewPasses && s.Panel == PanelPath {
			s.Shown = 0
		}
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
		case "t", "enter", " ", "right", "l":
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

// change is a figure against the recording's: "−95%", "+17%" or "same".
func change(c ctx, v, base float64) string {
	if base == 0 {
		return ""
	}
	pct := int(math.Round((v/base - 1) * 100))
	switch {
	case pct == 0:
		return "same"
	case pct < 0:
		return fmt.Sprintf("%s%d%%", c.g("−", "-"), -pct)
	}
	return fmt.Sprintf("+%d%%", pct)
}

// passesLines is the first screen: three panels, one question each, with a
// row per pass, then what the chosen pass did against the recording.
func passesLines(s State, c ctx) []string {
	t := s.Data.Rerun
	total := len(t.Tasks)
	name := t.Agent
	if name == "" {
		name = "The agent"
	}
	tabs := make([]string, panels)
	for i, n := range panelNames {
		tabs[i] = fmt.Sprintf("%d %s", i+1, n)
		if i == s.Panel {
			tabs[i] = c.p.Bold(c.p.Hue(sameHue, tabs[i]))
		} else {
			tabs[i] = c.p.Muted(tabs[i])
		}
	}
	lines := []string{"", " " + c.p.Bold(term.CleanLine(name)+", run again on each model"), "", " " + strings.Join(tabs, "    "), ""}
	nameW := 10
	for _, arm := range t.Arms {
		nameW = max(nameW, term.Width(term.CleanLine(label(arm))))
	}
	nameW = min(nameW, 34)
	// The path panel keeps how a pass ended until its lines have drawn.
	ended := s.Panel != PanelPath || s.Shown > pathTurns(t)
	// row draws one pass: its name, marked when chosen, its verdict as a
	// mark, then the cells.
	row := func(i int, cells string) {
		sum := t.Summary[i]
		mark, text := "   ", term.PadEnd(c.cut(label(sum.Arm), nameW), nameW)
		switch {
		case i == s.Pass:
			mark, text = c.p.Bold(c.g(" › ", " > ")), c.p.Bold(text)
		case sum.Arm.Baseline || sum.Arm.Again:
			text = c.p.Muted(text)
		}
		sign := " "
		if ended {
			sign = verdictMark(c, sum)
		}
		lines = append(lines, " "+mark+sign+" "+text+"  "+cells)
	}
	head := func(question, columns string) {
		lines = append(lines, " "+"   "+c.p.Bold(question), "", " "+c.p.Muted("     "+term.PadEnd("", nameW)+"  "+columns))
	}
	// share is "███░░ 36 of 48", or blank cells of the same width.
	share := func(n, of, width int, quiet, show bool) string {
		if !show {
			return strings.Repeat(" ", width+11)
		}
		return bar(c, n, of, width, quiet) + " " + c.p.Bold(term.PadStart(fmt.Sprint(n), 3)) + c.p.Muted(term.PadEnd(fmt.Sprintf(" of %d", of), 7))
	}
	arm := s.arm()
	chosen := t.Summary[s.Pass]
	fact := func(what, value string) {
		lines = append(lines, " "+"   "+c.p.Muted(term.PadEnd(what, 30))+value)
	}

	switch s.Panel {
	case PanelCost:
		chart := costChart(s, c)
		lines = append(lines, chart...)
		head("What does a task take?", term.PadStart("TURNS", 7)+term.PadStart("TOKENS", 9)+term.PadStart("COST", 10)+term.PadStart("TIME", 8)+term.PadStart("P95", 8))
		base := t.Summary[0]
		for i, sum := range t.Summary {
			took := sum.MedianLatencyMs
			if took == 0 {
				took = sum.LatencyMs
			}
			row(i, term.PadStart(fmt.Sprintf("%.1f", sum.Turns), 7)+term.PadStart(tokens(sum.Tokens), 9)+term.PadStart(usd(sum.CostUSD), 10)+
				term.PadStart(fmt.Sprintf("%.1fs", took/1000), 8)+term.PadStart(fmt.Sprintf("%.1fs", sum.P95LatencyMs/1000), 8))
		}
		if chart != nil {
			// With the chart above, the chosen pass against the recording
			// is one line, so the screen holds both.
			if arm.Baseline {
				return lines
			}
			parts := []string{"turns " + change(c, chosen.Turns, base.Turns), "tokens " + change(c, chosen.Tokens, base.Tokens)}
			if chosen.CostUSD != nil && base.CostUSD != nil {
				parts = append(parts, "cost "+change(c, *chosen.CostUSD, *base.CostUSD))
			}
			parts = append(parts, "time "+change(c, chosen.MedianLatencyMs, base.MedianLatencyMs),
				fmt.Sprintf("more turns on %d of %d", chosen.MoreTurns, chosen.Ran), fmt.Sprintf("fewer on %d", chosen.FewerTurns))
			return append(lines, "", " "+"   "+c.p.Bold(term.CleanLine(arm.Label))+c.p.Muted(" against the recording:  ")+strings.Join(parts, c.p.Muted(c.g(" · ", " | "))))
		}
		lines = append(lines, "", " "+c.p.Muted("   Per task. Turns, tokens and cost are means; time is the median."))
		if arm.Baseline {
			return lines
		}
		lines = append(lines, "", " "+c.p.Bold(term.CleanLine(arm.Label)+" against the recording"), "")
		fact("turns", change(c, chosen.Turns, base.Turns))
		fact("tokens", change(c, chosen.Tokens, base.Tokens))
		if chosen.CostUSD != nil && base.CostUSD != nil {
			fact("cost", change(c, *chosen.CostUSD, *base.CostUSD))
		}
		fact("time", change(c, chosen.MedianLatencyMs, base.MedianLatencyMs))
		fact("took more turns", fmt.Sprintf("%d of %d tasks", chosen.MoreTurns, chosen.Ran))
		fact("took fewer turns", fmt.Sprintf("%d of %d tasks", chosen.FewerTurns, chosen.Ran))
		return lines

	case PanelFinish:
		judged := false
		for _, sum := range t.Summary {
			judged = judged || sum.Judged > 0
		}
		barW := max(6, min(20, (c.w-nameW-36)/2))
		columns := term.PadEnd("ENDED WITH AN ANSWER", barW+13)
		if judged {
			columns += "ANSWER SAYS THE SAME"
		}
		head("Does it finish, and say the same thing?", columns)
		for i, sum := range t.Summary {
			quiet := sum.Arm.Baseline || sum.Arm.Again
			cells := share(sum.Endings[report.EndAnswer], sum.Ran, barW, quiet, true) + "  "
			cells += share(sum.AnswersSame, sum.Judged, barW, quiet, judged && !sum.Arm.Baseline && sum.Judged > 0)
			row(i, cells)
		}
		lines = append(lines, "")
		if judged {
			muted := func(text string) { lines = append(lines, " "+c.p.Muted("   "+text)) }
			if t.Judge != nil && t.Judge.Question != "" {
				muted("A judge model compared each final answer with the recording's. It was asked:")
				lines = append(lines, "")
				for _, sentence := range sentences(term.CleanLine(t.Judge.Question)) {
					for k, l := range term.Wrap(sentence, min(c.w-10, 92)) {
						bullet := "  "
						if k == 0 {
							bullet = c.g("• ", "- ")
						}
						muted("  " + bullet + l)
					}
				}
				lines = append(lines, "")
			} else {
				muted("A judge model compared each final answer with the recording's.")
			}
			muted("Read each model against the recorded model run again.")
			muted("To ask something else, set judge-question in ezswap.yaml.")
		} else {
			lines = append(lines, " "+c.p.Muted("   The final answers were not compared. To compare them: ezswap judge rerun.json"))
		}
		if arm.Baseline {
			return lines
		}
		lines = append(lines, "", " "+c.p.Bold(term.CleanLine(arm.Label)), "")
		for _, how := range []string{report.EndAnswer, report.EndNoAnswer, report.EndCut, report.EndRefused} {
			if n := chosen.Endings[how]; n > 0 || how == report.EndAnswer {
				what := "ended with an answer"
				if how != report.EndAnswer {
					what = "ended: " + how
				}
				fact(what, fmt.Sprintf("%d of %d tasks", n, chosen.Ran))
			}
		}
		if chosen.Judged > 0 {
			fact("answer says the same", fmt.Sprintf("%d of %d judged", chosen.AnswersSame, chosen.Judged))
			fact("answer says something else", fmt.Sprintf("%d of %d judged", chosen.Judged-chosen.AnswersSame, chosen.Judged))
		}
		return lines
	}

	// The path: how many tasks are still on the recording's path after each
	// turn, then how many ended in the same state.
	turns := pathTurns(t)
	barW := max(4, min(12, (c.w-nameW-24-turns*5)/(turns+1)))
	columns := ""
	for k := 1; k <= turns; k++ {
		columns += term.PadEnd(fmt.Sprintf("TURN %d", k), barW+6)
	}
	head("Does it take the same path?", columns+"SAME END STATE")
	for i, sum := range t.Summary {
		if sum.Arm.Baseline {
			row(i, c.p.Muted("the recorded path"))
			continue
		}
		quiet := sum.Arm.Again
		cells := ""
		for k := 1; k <= turns; k++ {
			if k > s.Shown {
				cells += strings.Repeat(" ", barW+6)
				continue
			}
			on := t.OnPathAt(sum.Arm.ID, k)
			cells += bar(c, on, sum.Ran, barW, quiet) + " " + term.PadEnd(fmt.Sprint(on), 5)
		}
		cells += share(sum.Same, total, barW, quiet, s.Shown > turns)
		row(i, cells)
	}
	lines = append(lines, "", " "+c.p.Muted("   Under each turn: tasks still on the recorded path after it."))
	if arm.Baseline || s.Shown <= turns {
		return lines
	}
	never, also := map[string]int{}, map[string]int{}
	for _, task := range t.Tasks {
		if run := task.Runs[arm.ID]; run != nil {
			for _, m := range run.Missing {
				never[toolOf(m)]++
			}
			for _, m := range run.Extra {
				also[toolOf(m)]++
			}
		}
	}
	lines = append(lines, "", " "+c.p.Bold(term.CleanLine(arm.Label)+" against the recording"), "")
	if verdict := chosen.Verdict; verdict != "" {
		for k, l := range term.Wrap(term.CleanLine(verdict), min(c.w-8, 96)) {
			sign := " "
			if k == 0 {
				sign = verdictMark(c, chosen)
			}
			lines = append(lines, " "+"   "+sign+" "+l)
		}
		lines = append(lines, "")
	}
	of := fmt.Sprintf(" of %d tasks", chosen.Ran)
	fact("stayed on the path, same end", c.p.Hue(sameHue, fmt.Sprint(chosen.Same-chosen.Returned))+of)
	fact("left the path, same end", c.p.Hue(sameHue, fmt.Sprint(chosen.Returned))+of)
	fact("ended differently", c.p.Hue(offHue, fmt.Sprint(chosen.Ran-chosen.Same))+of)
	var how []string
	for _, part := range []struct {
		n    int
		what string
	}{{chosen.Missed, "did less"}, {chosen.Added, "did more"}, {chosen.Changed, "did it another way"}} {
		if part.n > 0 {
			how = append(how, fmt.Sprintf("%d %s", part.n, part.what))
		}
	}
	if len(how) > 0 {
		fact("", strings.Join(how, ", "))
	}
	if text := counts(never); text != "" {
		fact("never did", text)
	}
	if text := counts(also); text != "" {
		fact("also did", text)
	}
	return lines
}

// costChart is every pass as a point: how many tasks ended in the
// recording's state, against the share of the recording's cost it saves.
// Saving grows to the right, so the best place to be is the top right, and
// a dashed box marks the target: at least the set saving, and at least the
// share of tasks that still counts as close. A point has its verdict's
// colour. Nil when the screen is too small or no cost is known.
func costChart(s State, c ctx) []string {
	t := s.Data.Rerun
	height := min(11, s.Rows-3-len(t.Summary)-17)
	width := min(64, c.w-34)
	if height < 4 || width < 30 {
		return nil
	}
	type point struct {
		i            int
		saved, share float64
	}
	var points []point
	least, floor := 100.0, 0.0
	for i, sum := range t.Summary {
		saved, ok := t.Saved(sum)
		if !ok || sum.Ran == 0 {
			continue
		}
		p := point{i, saved, 100 * float64(sum.Same) / float64(sum.Ran)}
		points = append(points, p)
		least, floor = min(least, p.share), min(floor, p.saved)
	}
	if len(points) < 2 {
		return nil
	}
	low := math.Max(0, math.Floor((least-5)/10)*10)
	floor = math.Floor(floor/10) * 10
	colOf := func(saved float64) int {
		return int(math.Round((min(saved, 100) - floor) / (100 - floor) * float64(width-1)))
	}
	rowOf := func(share float64) int {
		return max(0, min(height-1, int(math.Round((100-share)/(100-low)*float64(height-1)))))
	}
	type mark struct {
		col   int
		text  string
		style int // 0 plain, 1 muted, 2 chosen, 3 the target box
		hue   string
	}
	rows := make([][]mark, height)
	taken := make([][]bool, height)
	for i := range taken {
		taken[i] = make([]bool, width+40)
	}
	free := func(row, from, n int) bool {
		if from < 0 || from+n > len(taken[row]) {
			return false
		}
		for k := from; k < from+n; k++ {
			if taken[row][k] {
				return false
			}
		}
		return true
	}
	put := func(row, col int, text string, style int, hue string) {
		rows[row] = append(rows[row], mark{col, text, style, hue})
		for k := col; k < col+term.Width(text); k++ {
			taken[row][k] = true
		}
	}
	for _, p := range points {
		sum := t.Summary[p.i]
		row, col := rowOf(p.share), colOf(p.saved)
		hue := ""
		switch sum.Kind {
		case report.VerdictSwitch:
			hue = sameHue
		case report.VerdictClose:
			hue = unsureHue
		case report.VerdictDiffers:
			hue = offHue
		}
		style := 0
		switch {
		case p.i == s.Pass:
			style = 2
		case sum.Arm.Baseline || sum.Arm.Again:
			style = 1
		}
		name := term.CleanLine(label(sum.Arm))
		n := term.Width(name)
		// The row the share falls on, or the next one down where the point
		// and its name both have room.
		placed := false
		for r := row; r < min(height, row+3) && !placed; r++ {
			switch {
			case !free(r, col, 1):
			case free(r, col+1, n+2) && col+2+n <= width+30:
				put(r, col, c.g("●", "o"), style, hue)
				put(r, col+2, name, style, "")
				placed = true
			case free(r, col-2-n, n+2):
				put(r, col-1-n, name, style, "")
				put(r, col, c.g("●", "o"), style, hue)
				placed = true
			}
		}
		if !placed {
			for row < height-1 && !free(row, col, 1) {
				row++
			}
			put(row, col, c.g("●", "o"), style, hue)
		}
	}
	// The target box, in the cells the points and names left free.
	saving, same := t.Target()
	boxCol, boxRow := colOf(saving), rowOf(same)
	if same < low {
		boxRow = height - 1
	}
	for r := 0; r <= boxRow; r++ {
		if free(r, boxCol, 1) {
			glyph := c.g("┊", ":")
			if r == boxRow {
				glyph = c.g("└", "+")
			}
			put(r, boxCol, glyph, 3, "")
		}
	}
	for k := boxCol + 1; k < width; k++ {
		if free(boxRow, k, 1) {
			put(boxRow, k, c.g("┄", "."), 3, "")
		}
	}
	pct := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "%" }
	out := []string{
		" " + c.p.Bold("   Where does each model land?") + c.p.Muted("   top right is best"),
		" " + c.p.Muted("   The box: at least "+pct(saving)+" saved, and at least "+pct(same)+" of tasks ended the same."),
		"",
		" " + c.p.Muted("   SAME END STATE"),
	}
	for r := 0; r < height; r++ {
		axis := "     " + c.g("│", "|")
		if r == 0 || r == height-1 || r == (height-1)/2 {
			axis = term.PadStart(fmt.Sprintf("%.0f%%", 100-(100-low)*float64(r)/float64(height-1)), 4) + " " + c.g("┤", "+")
		}
		sort.SliceStable(rows[r], func(a, b int) bool { return rows[r][a].col < rows[r][b].col })
		line, at := "", 0
		for _, m := range rows[r] {
			text := m.text
			switch {
			case m.style == 3:
				text = c.p.Hue(sameHue, text)
			case m.hue != "":
				text = c.p.Bold(c.p.Hue(m.hue, text))
			case m.style == 1:
				text = c.p.Muted(text)
			case m.style == 2:
				text = c.p.Bold(text)
			}
			line += strings.Repeat(" ", max(0, m.col-at)) + text
			at = m.col + term.Width(m.text)
		}
		out = append(out, " "+"   "+c.p.Muted(axis)+" "+line)
	}
	left, right := pct(floor), "100%"
	out = append(out,
		" "+"   "+c.p.Muted("     "+c.g("└", "+")+strings.Repeat(c.g("─", "-"), width+1)),
		" "+"   "+c.p.Muted("       "+left+strings.Repeat(" ", max(1, width-term.Width(left)-term.Width(right)))+right+"   cost saved per task"),
		"")
	return out
}

// verdictMark is a pass's verdict as one coloured character: a green tick
// for a candidate to switch, a yellow dot for close, a cross for not a
// like-for-like swap, a question mark for nothing to read it against. The
// recorded model run again is the reference, and the recording has none.
func verdictMark(c ctx, sum report.TrajSummary) string {
	switch {
	case sum.Arm.Baseline:
		return " "
	case sum.Arm.Again:
		return c.p.Muted(c.g("○", "o"))
	case sum.Kind == report.VerdictClose:
		return c.p.Bold(c.p.Hue(unsureHue, c.g("●", "~")))
	case sum.Kind == report.VerdictSwitch:
		return c.p.Bold(c.p.Hue(sameHue, c.g("✓", "+")))
	case sum.Kind == report.VerdictDiffers:
		return c.p.Bold(c.p.Hue(offHue, c.g("✕", "x")))
	}
	return c.p.Bold(c.p.Hue(unsureHue, "?"))
}

// sentences splits text after each full stop, question mark or
// exclamation mark that ends a sentence.
func sentences(text string) []string {
	var out []string
	start := 0
	for i, r := range text {
		if (r == '.' || r == '?' || r == '!') && (i+1 == len(text) || text[i+1] == ' ') {
			if part := strings.TrimSpace(text[start : i+1]); part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if part := strings.TrimSpace(text[start:]); part != "" {
		out = append(out, part)
	}
	return out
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

// turnNames is the tools each turn of a run called, "answer" for a turn
// that called none.
func turnNames(run *report.Trajectory) [][]string {
	out := make([][]string, len(run.Turns))
	for i, turn := range run.Turns {
		for _, line := range report.ActLines(turn.Act) {
			out[i] = append(out[i], term.CleanLine(line[0]))
		}
	}
	return out
}

// sameTools: two turns called the same set of tools, in any order.
func sameTools(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// taskTable is one task as a table: a row per pass, a column per turn with
// the tools called at it one under another, then what the pass took. A turn
// that called other tools than the recording did at that turn is coloured.
func taskTable(s State, c ctx) []string {
	t := s.Data.Rerun
	task := t.Tasks[s.Task]
	nameW := 10
	for _, arm := range t.Arms {
		nameW = max(nameW, term.Width(term.CleanLine(label(arm))))
	}
	nameW = min(nameW, 30)
	names := map[string][][]string{}
	var recorded [][]string
	turns := 0
	for _, arm := range t.Arms {
		if run := task.Runs[arm.ID]; run != nil {
			names[arm.ID] = turnNames(run)
			turns = max(turns, len(run.Turns))
			if arm.Baseline {
				recorded = names[arm.ID]
			}
		}
	}
	stats := []string{"TURNS", "TOKENS", "COST", "TIME"}
	statW := []int{5, 6, 7, 6}
	gap, statsW := 3, 0
	for _, w := range statW {
		statsW += w + 2
	}
	room := c.w - 4 - nameW - statsW
	widths := func(limit int) ([]int, int) {
		ws, sum := make([]int, turns), 0
		for i := range ws {
			ws[i] = len("TURN 9")
			for _, run := range names {
				if i < len(run) {
					for _, name := range run[i] {
						ws[i] = max(ws[i], term.Width(name))
					}
				}
			}
			ws[i] = min(ws[i], limit)
			sum += ws[i] + gap
		}
		return ws, sum
	}
	// When the turns do not fit: close the gaps, then drop the token
	// column, shorten the pass names, cut long tool names, and last leave
	// out the latest turns.
	limit := 24
	colW, used := widths(limit)
	if used > room {
		gap = 2
		colW, used = widths(limit)
	}
	if used > room {
		stats, statW = []string{"TURNS", "COST", "TIME"}, []int{5, 7, 6}
		room += 8
	}
	if used > room && nameW > 22 {
		room += nameW - 22
		nameW = 22
	}
	for used > room && limit > 10 {
		limit -= 2
		colW, used = widths(limit)
	}
	shown := turns
	for shown > 1 && used > room {
		shown--
		used -= colW[shown] + gap
	}
	head := " " + "   " + term.PadEnd("", nameW)
	for i := 0; i < shown; i++ {
		title := fmt.Sprintf("TURN %d", i+1)
		if i == shown-1 && shown < turns {
			title = c.cut(title+c.g(" …", " ~"), colW[i])
		}
		head += strings.Repeat(" ", gap) + term.PadEnd(title, colW[i])
	}
	for i, title := range stats {
		head += "  " + term.PadStart(title, statW[i])
	}
	lines := []string{c.p.Muted(head)}
	for i, arm := range t.Arms {
		chosen := i == s.Pass
		mark, text := "   ", term.PadEnd(c.cut(label(arm), nameW), nameW)
		if chosen {
			mark, text = c.p.Bold(c.g(" › ", " > ")), c.p.Bold(text)
		}
		run := task.Runs[arm.ID]
		if run == nil {
			lines = append(lines, " "+mark+text+strings.Repeat(" ", gap)+c.p.Muted("did not run this task"), "")
			continue
		}
		own := names[arm.ID]
		height := 1
		for k := 0; k < shown && k < len(own); k++ {
			height = max(height, len(own[k]))
		}
		for row := 0; row < height; row++ {
			line := " " + "   " + term.PadEnd("", nameW)
			if row == 0 {
				line = " " + mark + text
			}
			for k := 0; k < shown; k++ {
				cell := ""
				if k < len(own) && row < len(own[k]) {
					cell = own[k][row]
				}
				padded := term.PadEnd("", colW[k])
				if cell != "" {
					padded = term.PadEnd(c.cut(cell, colW[k]), colW[k])
				}
				switch {
				case cell == "":
				case !arm.Baseline && (k >= len(recorded) || !sameTools(own[k], recorded[k])):
					padded = c.p.Hue(offHue, padded)
				case cell == "answer":
					padded = c.p.Muted(padded)
				}
				line += strings.Repeat(" ", gap) + padded
			}
			if row == 0 {
				cells := []string{fmt.Sprint(len(run.Turns)), tokens(run.Tokens), usd(run.CostUSD), fmt.Sprintf("%.1fs", run.LatencyMs/1000)}
				if len(stats) == 3 {
					cells = append(cells[:1], cells[2:]...)
				}
				for k, cell := range cells {
					cell = term.PadStart(cell, statW[k])
					if chosen {
						cell = c.p.Bold(cell)
					}
					line += "  " + cell
				}
			}
			lines = append(lines, line)
		}
		if end := ending(c, arm, run); end != "" {
			lines = append(lines, " "+"   "+term.PadEnd("", nameW)+strings.Repeat(" ", gap)+term.Truncate(end, max(20, c.w-nameW-4-gap), c.g("…", "~")))
		}
		lines = append(lines, "")
	}
	return lines
}

// taskLines is one task: every pass in a table, then the chosen pass turn
// by turn with its arguments.
func taskLines(s State, c ctx) []string {
	t := s.Data.Rerun
	task := t.Tasks[s.Task]
	lines := []string{"", " " + c.p.Bold(fmt.Sprintf("Task %d of %d", s.Task+1, len(t.Tasks))) + c.p.Muted(c.g(" · ", " | ")+term.CleanLine(task.ID)), ""}
	for _, l := range term.Wrap(term.CleanLine(task.Text), min(c.w-2, 88)) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	lines = append(lines, taskTable(s, c)...)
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
	"1, 2, 3     the path, performance, how it finishes (or Tab)",
	"Up, down    choose a pass",
	"r           draw the path again, a turn at a time",
	"t           its tasks, starting on one that ended differently (or Enter)",
	"Left, right step through tasks, n the next that ended differently",
	"c           edit the settings file in your editor ($VISUAL, $EDITOR or vim)",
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
	keys := []string{c.g("↑↓", "up, down") + " pass", "1 2 3 panel", "t tasks", "q quit"}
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
	if s.Data.ConfigPath != "" {
		keys = append(keys[:len(keys)-1], "c config", keys[len(keys)-1])
	}
	if s.Notice != "" && rows >= 3 {
		lines[rows-2] = " " + c.p.Hue(unsureHue, c.cut(s.Notice, c.w-2))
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
