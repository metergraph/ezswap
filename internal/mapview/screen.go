package mapview

// One full frame of the map explorer, every line exactly as wide as the
// terminal. Pure: the terminal is never touched here. Captured text is
// cleaned before it is drawn, so a reply cannot drive the terminal.

import (
	"fmt"
	"strings"

	"github.com/metergraph/ezswap/internal/core"
	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/report/term"
)

// Colours of the labels, as the HTML page draws them in its dark theme.
const (
	beyondHue = "#f08a60"
	// sameHue is the logo's green: on an agent's screens it marks what
	// matched the recording.
	sameHue   = "#60AC98"
	withinHue = "#7cc9a0"
	accentHue = "#8aa8ff"
)

// Screen is how to draw a frame.
type Screen struct {
	Columns int
	Rows    int
	Paint   term.Paint
	ASCII   bool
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

// ScreenLines is the frame as lines, one per row.
func ScreenLines(s State, o Screen) []string {
	columns, rows := max(20, o.Columns), max(6, o.Rows)
	s.Columns, s.Rows = columns, rows
	// One more column of margin than the views draw themselves: two in all.
	c := ctx{p: o.Paint, w: columns - 1, ascii: o.ASCII}
	height := rows - 3
	var body []string
	switch s.View {
	case ViewAgent:
		body = agentLines(s, c)
	case ViewRun:
		body = scrolled(runLines(s, c), s.Scroll, height)
	case ViewGrid:
		body = gridLines(s, c)
	case ViewCell:
		body = cellLines(s, c, height)
	default:
		body = scrolled(caseLines(s, c), s.Scroll, height)
	}
	lines := []string{" " + header(s, c), " " + c.p.Line(strings.Repeat(c.g("─", "-"), max(1, columns-4)))}
	lines = append(lines, body...)
	for len(lines) < rows-1 {
		lines = append(lines, "")
	}
	lines = append(lines[:rows-1], footer(s, c))
	if s.Help {
		lines = withHelp(lines, c)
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
func Render(s State, o Screen) string {
	return strings.Join(ScreenLines(s, o), "\n")
}

func scrolled(lines []string, at, height int) []string {
	start := min(max(0, at), max(0, len(lines)-height))
	return lines[start:min(len(lines), start+height)]
}

func header(s State, c ctx) string {
	m := s.Data.Map
	logo := c.p.Brand(c.g(term.Logo, term.LogoASCII)) + " " + c.p.Bold("ezswap map")
	if s.Data.Step != "" {
		logo += "  " + c.p.Muted(s.Data.Step)
	}
	facts := []string{
		fmt.Sprintf("%d %s", len(m.Parts), plural(len(m.Parts), "part", "parts")),
		term.CleanLine(m.File),
		fmt.Sprintf("%d cases per part", m.PerPart),
		"spent " + core.FormatUSD(m.SpentUSD),
	}
	if runs := s.Data.Runs; runs != nil {
		// An agent is sampled by run.
		facts = []string{fmt.Sprintf("%d %s", len(runs.Runs), plural(len(runs.Runs), "run", "runs")), term.CleanLine(m.File), "spent " + core.FormatUSD(m.SpentUSD)}
	}
	return logo + "  " + c.p.Muted(strings.Join(facts, c.g(" · ", " | ")))
}

func footer(s State, c ctx) string {
	var keys []string
	switch s.View {
	case ViewAgent:
		keys = []string{c.g("↑↓", "up, down") + " model", "enter runs", "t reworded answers", "g grid", "q quit"}
	case ViewRun:
		keys = []string{c.g("←→", "left, right") + " run", "n next off", "esc back", "q quit"}
	case ViewGrid:
		keys = []string{c.g("←↑↓→", "arrows") + " move", "enter open", "q quit"}
		if s.Data.Runs != nil {
			keys = []string{c.g("←↑↓→", "arrows") + " move", "enter open", "esc models", "q quit"}
		}
	case ViewCell:
		keys = []string{c.g("↑↓", "up, down") + " choose", "enter open", "a all cases", "esc back", "q quit"}
	default:
		keys = []string{c.g("↑↓", "up, down") + " scroll", c.g("←→", "left, right") + " previous, next", "esc back", "q quit"}
	}
	if s.Data.HTMLPath != "" {
		keys = append(keys[:len(keys)-1], "o page", keys[len(keys)-1])
	}
	keys = append(keys, "? help")
	return c.p.Muted(" " + strings.Join(keys, "   "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// cellText is a grid cell: "beyond 9/40", "within 2/40", "too few", ...
func cellText(t report.MapTreatment) string {
	text, cut := report.SummaryCell(t)
	if cut {
		text += "*"
	}
	return text
}

func paintResult(c ctx, result, text string) string {
	switch result {
	case report.ResultBeyondNoise:
		return c.p.Bold(c.p.Hue(beyondHue, text))
	case report.ResultWithinNoise:
		return c.p.Hue(withinHue, text)
	}
	return c.p.Muted(text)
}

func gridLines(s State, c ctx) []string {
	d := s.Data
	m := d.Map
	modelW := 10
	for ti, t := range m.Treatments {
		modelW = max(modelW, term.Width(report.Letter(ti)+" "+term.CleanLine(t.Label))+2)
	}
	modelW = min(modelW, 34)
	costW := 10
	n := len(d.Parts)
	// A column is as wide as its header, within limits: a cut header hides
	// which part it is.
	heads := partHeads(d.Parts)
	cellW := 15
	for _, h := range heads {
		cellW = max(cellW, term.Width(h)+3)
	}
	cellW = min(cellW, 24)
	// The parts that fit, scrolled to keep the selected one in view.
	fit := max(1, (c.w-modelW-costW-4)/cellW)
	first := min(max(0, s.Col-fit+1), max(0, n-fit))
	last := min(n, first+fit)
	more := func(cond bool, mark string) string {
		if cond {
			return c.p.Muted(mark)
		}
		return " "
	}
	lines := []string{"", " " + c.p.Bold("Models by part") + c.p.Muted("  N/M answers changed. Enter opens a cell."), ""}
	head := " " + term.PadEnd("", modelW) + more(first > 0, c.g("‹", "<"))
	for _, h := range heads[first:last] {
		head += term.PadEnd(c.cut(h, cellW-2), cellW)
	}
	lines = append(lines, c.p.Muted(head)+more(last < n, c.g("›", ">"))+c.p.Muted("COST/CALL"))
	for ti, t := range m.Treatments {
		row := " " + term.PadEnd(c.cut(report.Letter(ti)+" "+t.Label, modelW-2), modelW) + " "
		for pi := first; pi < last; pi++ {
			part := d.Parts[pi]
			mt := part.Treatments[ti]
			text := term.PadEnd(cellText(mt), cellW-2)
			if ti == s.Row && pi == s.Col {
				if c.p.Color {
					row += c.p.Reverse(" " + text + " ")
				} else {
					row += "[" + text + "]"
				}
				continue
			}
			row += " " + paintResult(c, mt.Result, text) + " "
		}
		row += " " + percent(report.SummaryCost(m, ti))
		lines = append(lines, row)
	}
	lines = append(lines, "")
	// The selected cell in a sentence.
	mt := s.Cell()
	part := d.Parts[s.Col]
	t := m.Treatments[s.Row]
	what := report.Letter(s.Row) + " " + term.CleanLine(t.Label) + " on " + term.CleanLine(part.Name) + ": "
	switch mt.Result {
	case report.ResultBeyondNoise, report.ResultWithinNoise:
		what += fmt.Sprintf("%s, %d of %d changed against %d on production's rerun. Cost per call %s.",
			labelName(mt.Result), mt.Changed, mt.Paired, mt.Rerun, percent(mt.CostPerCallChange))
	default:
		reason := ""
		if mt.Reason != nil {
			reason = ": " + term.CleanLine(*mt.Reason)
		}
		what += labelName(mt.Result) + reason + "."
	}
	proseW := min(c.w-2, 88)
	for _, l := range term.Wrap(what, proseW) {
		lines = append(lines, " "+l)
	}
	// Each model in a sentence: the decision the grid adds up to.
	lines = append(lines, "", " "+c.p.Muted("WHAT THIS SUGGESTS"))
	for _, v := range report.Verdicts(m) {
		head := v.Label + " " + term.CleanLine(v.Model) + "  "
		for i, l := range term.Wrap(term.CleanLine(v.Line), max(20, min(c.w-2, 100)-term.Width(head))) {
			if i == 0 {
				lines = append(lines, " "+c.p.Bold(head)+l)
			} else {
				lines = append(lines, " "+strings.Repeat(" ", term.Width(head))+l)
			}
		}
	}
	lines = append(lines, "")
	// The rule in a line; ? has the rest.
	notes := []string{"beyond: changed more than production's own rerun did (sign test, 5%). Not a verdict on better or worse."}
	if m.JudgeModel != "" {
		notes = append(notes, "Free-text parts were compared by "+m.JudgeModel+".")
	}
	for _, n := range notes {
		lines = append(lines, "")
		for _, l := range term.Wrap(term.CleanLine(n), proseW) {
			lines = append(lines, " "+c.p.Muted(l))
		}
	}
	if anyCut(d) {
		lines = append(lines, " "+c.p.Muted("* replies cut off at the output cap"))
	}
	return lines
}

// partHeads is the grid's column headers: the part names, without the
// " @agent" ending when every part is a step of one agent.
func partHeads(all []report.MapPart) []string {
	heads := make([]string, len(all))
	suffix := ""
	for i, part := range all {
		heads[i] = term.CleanLine(part.Name)
		at := strings.LastIndex(heads[i], " @")
		switch {
		case at < 0:
			suffix = "\x00"
		case i == 0:
			suffix = heads[i][at:]
		case heads[i][at:] != suffix:
			suffix = "\x00"
		}
	}
	if len(all) < 2 || suffix == "\x00" || suffix == "" {
		return heads
	}
	for i := range heads {
		heads[i] = strings.TrimSuffix(heads[i], suffix)
	}
	return heads
}

func anyCut(d *Data) bool {
	for _, part := range d.Parts {
		for _, t := range part.Treatments {
			if t.CutOff > 0 {
				return true
			}
		}
	}
	return false
}

func labelName(result string) string {
	switch result {
	case report.ResultBeyondNoise:
		return "beyond noise"
	case report.ResultWithinNoise:
		return "within noise"
	case report.ResultTooFewCalls:
		return "too few calls"
	}
	return "not comparable"
}

func percent(v *float64) string {
	if v == nil {
		return "-"
	}
	p := *v * 100
	switch {
	case p >= 0.5:
		return fmt.Sprintf("+%.0f%%", p)
	case p <= -0.5:
		return fmt.Sprintf("-%.0f%%", -p)
	}
	return "0%"
}

func cellTitle(s State, c ctx) []string {
	part := s.Data.Parts[s.Col]
	t := s.Data.Map.Treatments[s.Row]
	return []string{"", " " + c.p.Bold(term.CleanLine(part.Name)) + "  " + c.p.Muted(report.Letter(s.Row)+" "+term.CleanLine(t.Label)+" against the recording")}
}

func cellLines(s State, c ctx, height int) []string {
	mt := s.Cell()
	lines := cellTitle(s, c)
	figures := []string{paintResult(c, mt.Result, labelName(mt.Result))}
	if mt.Result == report.ResultBeyondNoise || mt.Result == report.ResultWithinNoise {
		figures = append(figures,
			fmt.Sprintf("changed %d of %d", mt.Changed, mt.Paired),
			fmt.Sprintf("production rerun %d of %d", mt.Rerun, mt.Paired))
	} else if mt.Reason != nil {
		figures = append(figures, term.CleanLine(*mt.Reason))
	}
	figures = append(figures, "cost per call "+percent(mt.CostPerCallChange), "latency "+percent(mt.LatencyChange))
	if mt.CutOff > 0 {
		figures = append(figures, fmt.Sprintf("cut off %d of %d", mt.CutOff, mt.Paired))
	}
	if mt.Judged && mt.Unsure > 0 {
		figures = append(figures, fmt.Sprintf("judge unsure %d", mt.Unsure))
	}
	lines = append(lines, " "+strings.Join(figures, c.p.Muted(c.g("  ·  ", "  |  "))), "")
	var fields []string
	for _, pc := range mt.Paths {
		if pc.Changed > 0 || pc.Rerun > 0 {
			fields = append(fields, fmt.Sprintf("%s changed %d, rerun %d", term.CleanLine(report.ShortPath(pc.Path)), pc.Changed, pc.Rerun))
		}
	}
	if len(fields) > 0 {
		lines = append(lines, " "+c.p.Muted("FIELDS")+"  "+strings.Join(fields, c.p.Muted(c.g("  ·  ", "  |  "))), "")
	}
	notes := append([]string(nil), mt.Notes...)
	if mt.CutOff > 0 {
		notes = append(notes, report.CutOffNote(s.Data.Parts[s.Col].Name, mt))
	}
	for _, n := range notes {
		for i, l := range term.Wrap(term.CleanLine(n), c.w-4) {
			bullet := c.g("• ", "- ")
			if i > 0 {
				bullet = "  "
			}
			lines = append(lines, " "+c.p.Muted(bullet+l))
		}
	}
	if len(notes) > 0 {
		lines = append(lines, "")
	}
	entries := s.Entries()
	which := "changed cases"
	if s.All {
		which = "all cases"
	}
	lines = append(lines, " "+c.p.Muted(fmt.Sprintf("%s (%d)", strings.ToUpper(which), len(entries))))
	if len(entries) == 0 {
		return append(lines, " "+c.p.Muted("No cases. Press a to show all cases."))
	}
	room := max(3, height-len(lines))
	start := min(max(0, s.Cursor-room/2), max(0, len(entries)-room))
	idW := 0
	for _, e := range entries {
		idW = max(idW, term.Width(e.Case.ID))
	}
	idW = min(idW, 20)
	for i := start; i < min(len(entries), start+room); i++ {
		e := entries[i]
		e.Status = term.CleanLine(e.Status)
		status := term.PadEnd(e.Status, 10)
		switch e.Status {
		case "changed":
			status = c.p.Hue(beyondHue, status)
		case "same":
			status = c.p.Hue(withinHue, status)
		default:
			status = c.p.Muted(status)
		}
		// The change, then what the request said, as far as room allows.
		room := c.w - idW - 20
		text := c.cut(e.Change, room)
		plain := text
		if e.Change == "" {
			text = c.cut(e.Case.Preview, room)
			plain = text
		} else if left := room - term.Width(text) - 3; left > 12 {
			preview := c.cut(e.Case.Preview, left)
			text += "   " + c.p.Muted(preview)
			plain += "   " + preview
		}
		id := term.PadEnd(c.cut(e.Case.ID, idW), idW) + "  "
		rest := id + text
		row := " " + status + " " + rest
		if i == s.Cursor {
			// Unstyled inside the highlight: a nested reset would end it.
			if c.p.Color {
				row = " " + c.p.Reverse(term.PadEnd(term.PadEnd(e.Status, 10)+" "+id+plain, c.w-3))
			} else {
				row = ">" + term.PadEnd(e.Status, 10) + " " + id + plain
			}
		}
		lines = append(lines, row)
	}
	return lines
}

func caseLines(s State, c ctx) []string {
	entries := s.Entries()
	if len(entries) == 0 {
		return cellTitle(s, c)
	}
	e := entries[min(s.Cursor, len(entries)-1)]
	arm := s.Data.Map.Treatments[s.Row].ID
	lines := cellTitle(s, c)
	lines = append(lines, " "+c.p.Muted(fmt.Sprintf("case %d of %d  ", min(s.Cursor, len(entries)-1)+1, len(entries)))+term.CleanLine(e.Case.ID)+"  "+statusText(c, e.Status))
	if e.Change != "" {
		lines = append(lines, " "+c.p.Hue(beyondHue, c.cut(e.Change, c.w-2)))
	}
	lines = append(lines, "", " "+c.p.Muted("REQUEST"))
	for _, l := range wrapBlock(e.Case.Request, c.w-4) {
		lines = append(lines, "   "+l)
	}
	replies := []Reply{e.Case.Recorded}
	if r, ok := e.Case.Arms[arm]; ok {
		replies = append(replies, r)
	} else {
		replies = append(replies, Reply{Label: report.Letter(s.Row) + " " + s.Data.Map.Treatments[s.Row].Label, Problem: "no reply"})
	}
	if r, ok := e.Case.Arms["floor_a1"]; ok {
		replies = append(replies, r)
	}
	lines = append(lines, "")
	if c.w >= 110 {
		return append(lines, sideBySide(replies, c)...)
	}
	for _, r := range replies {
		lines = append(lines, " "+replyHead(r, c))
		for _, l := range replyBody(r, c.w-4) {
			lines = append(lines, "   "+l)
		}
		lines = append(lines, "")
	}
	return lines
}

func statusText(c ctx, status string) string {
	status = term.CleanLine(status)
	switch status {
	case "changed":
		return c.p.Hue(beyondHue, status)
	case "same":
		return c.p.Hue(withinHue, status)
	}
	return c.p.Muted(status)
}

func replyHead(r Reply, c ctx) string {
	head := c.p.Bold(term.CleanLine(r.Label))
	var facts []string
	if r.LatencyMs != nil {
		facts = append(facts, fmt.Sprintf("%.1f s", *r.LatencyMs/1000))
	}
	if r.CostUSD != nil {
		facts = append(facts, core.FormatUSD(*r.CostUSD))
	}
	if len(facts) > 0 {
		head += "  " + c.p.Muted(strings.Join(facts, " · "))
	}
	if r.Problem != "" {
		head += "  " + c.p.Hue(beyondHue, term.CleanLine(r.Problem))
	}
	return head
}

func replyBody(r Reply, width int) []string {
	if strings.TrimSpace(r.Text) == "" {
		return []string{"(no text)"}
	}
	return wrapBlock(pretty(r.Text), width)
}

// pretty indents a JSON reply so its fields line up; other text is kept.
func pretty(text string) string {
	parsed := core.ParseOutput(text)
	if !parsed.OK {
		return text
	}
	return core.Stringify(parsed.Value, "  ")
}

// wrapBlock wraps each line of a text, cleaned, keeping its line breaks.
func wrapBlock(text string, width int) []string {
	var out []string
	for _, line := range strings.Split(term.Clean(text), "\n") {
		if strings.TrimSpace(line) == "" {
			out = append(out, "")
			continue
		}
		out = append(out, term.Wrap(line, max(10, width))...)
	}
	return out
}

func sideBySide(replies []Reply, c ctx) []string {
	n := len(replies)
	gap := 3
	colW := (c.w - 2 - gap*(n-1)) / n
	cols := make([][]string, n)
	heads := make([]string, n)
	tallest := 0
	for i, r := range replies {
		heads[i] = replyHead(r, c)
		cols[i] = replyBody(r, colW)
		tallest = max(tallest, len(cols[i]))
	}
	var lines []string
	row := " "
	for i, h := range heads {
		row += term.Fit(h, colW, term.AlignLeft, c.g("…", "~"))
		if i < n-1 {
			row += strings.Repeat(" ", gap)
		}
	}
	lines = append(lines, row, " "+c.p.Line(strings.Repeat(c.g("─", "-"), c.w-2)))
	for k := 0; k < tallest; k++ {
		row := " "
		for i := range cols {
			cell := ""
			if k < len(cols[i]) {
				cell = cols[i][k]
			}
			row += term.PadEnd(cell, colW)
			if i < n-1 {
				row += strings.Repeat(" ", gap)
			}
		}
		lines = append(lines, row)
	}
	return lines
}

var helpText = []string{
	"The map compares each model's answers with the recorded ones, part by",
	"part, against how often production's own model changes its answer on a",
	"rerun. A cell is beyond noise when the model changes more than that, by",
	"a paired sign test at 5%.",
	"",
	"Grid      arrows or h j k l move, enter opens a cell",
	"Cell      up and down choose a case, enter opens it, a shows every case",
	"Case      up and down scroll, left and right step through the cases",
	"Agent     up and down choose a model, enter opens its runs, g the grid",
	"Run       left and right step through runs, n the next that differs",
	"Anywhere  esc goes back, o opens the HTML page, q quits",
}

func withHelp(lines []string, c ctx) []string {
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
	return lines
}
