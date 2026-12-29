package editor

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
)

const (
	// contextLines is how many lines above the window are tokenised with it. A construct (a
	// multi-line comment or string) opened more than this many lines above the window may be
	// mis-coloured: accepted, to keep the cost of a View independent of the buffer size.
	contextLines = 100
	// maxBracketScan is how many runes the bracket match looks at.
	maxBracketScan = 10000
)

// Style ids of a cell. 1..6 are the SQL token classes.
const (
	clsNone uint8 = iota
	clsKeyword
	clsString
	clsNumber
	clsComment
	clsFunction
	clsOperator
	clsBracket
	clsSelected
	clsCursor
)

type cacheKey struct {
	ver          uint64
	first, count int
}

// viewState is what View learns about the window; shared by the copies of a Model because View
// has a value receiver.
type viewState struct {
	vOff, hOff, height int
	gutter, textW      int
	key                cacheKey
	cached             bool
	classes            [][]uint8
	// The context (the lines above the window) is tokenised only when it changes or when a
	// string or comment is open across the window's first line: otherwise typing in the window
	// tokenises the visible lines alone.
	ctxText  string
	ctxFirst int
	ctxOpen  bool
	ctxKnown bool
}

// View renders exactly height lines of exactly width cells.
func (m Model) View(width, height int, focused bool) string {
	if width < 1 || height < 1 {
		return ""
	}
	gw := max(3, len(strconv.Itoa(len(m.buf.lines))))
	textW := max(1, width-gw-1)
	vw := m.vw
	vw.height, vw.gutter, vw.textW = height, gw+1, textW
	m.scroll(height, textW)
	count := min(height, len(m.buf.lines)-vw.vOff)
	classes := m.highlight(vw.vOff, count)
	var match Pos
	var matched bool
	if focused {
		match, matched = m.matchBracket()
	}
	out := make([]string, height)
	for row := range height {
		i := vw.vOff + row
		var line string
		if i < len(m.buf.lines) {
			num := m.cfg.Styles.LineNumber
			if i == m.cur.Line {
				num = m.cfg.Styles.LineNumberCurrent
			}
			line = num.Render(leftPad(strconv.Itoa(i+1), gw)) + " " + m.renderLine(i, classes[row], textW, focused, match, matched)
		} else {
			line = strings.Repeat(" ", gw+1)
		}
		out[row] = fitWidth(line, width)
	}
	return strings.Join(out, "\n")
}

// CellOf is the cell of p in the last drawn View, the line number gutter included; ok is false
// when the line is not in the window. x is clamped to the text area.
func (m Model) CellOf(p Pos) (x, y int, ok bool) {
	p = m.buf.clamp(p)
	vw := m.vw
	y = p.Line - vw.vOff
	if y < 0 || y >= vw.height {
		return 0, 0, false
	}
	x = min(max(m.cellX(p.Line, p.Col)-vw.hOff, 0), vw.textW-1)
	return vw.gutter + x, y, true
}

// fitWidth pads or cuts a styled line to exactly n cells.
func fitWidth(s string, n int) string {
	w := ansi.StringWidth(s)
	if w > n {
		return ansi.Truncate(s, n, "")
	}
	return s + strings.Repeat(" ", n-w)
}

func leftPad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat(" ", n-len(s)) + s
}

// display is how a rune is shown and the cells it takes: control characters escaped as
// safe.Text does, a tab as 4 spaces, wide runes by their display width.
func display(r rune) (string, int) {
	if r == '\t' {
		return "    ", 4
	}
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
		s := safe.Text(string(r))
		return s, len(s)
	}
	s := string(r)
	return s, ansi.StringWidth(s)
}

// cellX is the first cell of column col in line i.
func (m Model) cellX(i, col int) int {
	x := 0
	for _, r := range m.buf.lines[i][:col] {
		_, w := display(r)
		x += w
	}
	return x
}

// scroll keeps the cursor inside the window.
func (m Model) scroll(height, textW int) {
	vw := m.vw
	vw.vOff = min(vw.vOff, max(0, len(m.buf.lines)-height))
	if m.cur.Line < vw.vOff {
		vw.vOff = m.cur.Line
	}
	if m.cur.Line >= vw.vOff+height {
		vw.vOff = m.cur.Line - height + 1
	}
	x, w := m.cellX(m.cur.Line, m.cur.Col), 1
	if line := m.buf.lines[m.cur.Line]; m.cur.Col < len(line) {
		_, w = display(line[m.cur.Col])
		w = max(w, 1)
	}
	switch {
	case x+w <= textW:
		vw.hOff = 0
	case x < vw.hOff:
		vw.hOff = x
	case x+w > vw.hOff+textW:
		vw.hOff = x + w - textW
	}
}

// classOf maps a chroma token type to a style id.
func classOf(t chroma.TokenType) uint8 {
	switch {
	case t.InCategory(chroma.Keyword):
		return clsKeyword
	case t.InSubCategory(chroma.LiteralString):
		return clsString
	case t.InSubCategory(chroma.LiteralNumber):
		return clsNumber
	case t.InCategory(chroma.Comment):
		return clsComment
	case t.InSubCategory(chroma.NameFunction), t.InSubCategory(chroma.NameBuiltin):
		return clsFunction
	case t.InCategory(chroma.Operator), t.InCategory(chroma.Punctuation):
		return clsOperator
	}
	return clsNone
}

// highlight returns the style ids of the runes of count lines from first, tokenising them with
// up to contextLines lines above (only the visible lines when the context is unchanged and no
// string or comment is open across the window). The result is cached by (version, first, count).
func (m Model) highlight(first, count int) [][]uint8 {
	vw := m.vw
	key := cacheKey{m.ver, first, count}
	if vw.cached && vw.key == key {
		return vw.classes
	}
	classes := make([][]uint8, count)
	for i := range classes {
		classes[i] = make([]uint8, len(m.buf.lines[first+i]))
	}
	vw.key, vw.cached, vw.classes = key, true, classes
	start := max(0, first-contextLines)
	ctx := m.joinLines(start, first)
	from := start
	if vw.ctxKnown && vw.ctxFirst == first && vw.ctxText == ctx && !vw.ctxOpen {
		from = first // same context, nothing open across the window: the visible lines suffice
	}
	open := m.tokenise(classes, from, first)
	if from == start {
		vw.ctxOpen = open
	}
	vw.ctxText, vw.ctxFirst, vw.ctxKnown = ctx, first, true
	return classes
}

func (m Model) joinLines(from, to int) string {
	parts := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		parts = append(parts, string(m.buf.lines[i]))
	}
	return strings.Join(parts, "\n")
}

// tokenise fills classes (the lines from first on) with the tokens of the text that starts at
// line from. It reports whether a string or a comment continues across the start of first.
func (m Model) tokenise(classes [][]uint8, from, first int) bool {
	it, err := m.lex.Tokenise(nil, m.joinLines(from, first+len(classes)))
	if err != nil {
		return false
	}
	open := false
	line, col := from, 0
	for _, t := range it.Tokens() {
		cls := classOf(t.Type)
		for i, r := range t.Value {
			if r == '\n' {
				open = open || (line == first-1 && (cls == clsString || cls == clsComment) && i+1 < len(t.Value))
				line, col = line+1, 0
				continue
			}
			if row := line - first; cls != clsNone && row >= 0 && row < len(classes) && col < len(classes[row]) {
				classes[row][col] = cls
			}
			col++
		}
	}
	return open
}

func (m Model) styleOf(id uint8) lipgloss.Style {
	s := m.cfg.Styles
	switch id {
	case clsKeyword:
		return s.SQLKeyword
	case clsString:
		return s.SQLString
	case clsNumber:
		return s.SQLNumber
	case clsComment:
		return s.SQLComment
	case clsFunction:
		return s.SQLFunction
	case clsOperator:
		return s.SQLOperator
	case clsBracket:
		return s.Bracket
	case clsSelected:
		return s.Selected
	case clsCursor:
		return s.Cursor
	}
	return lipgloss.NewStyle()
}

// runs collects cells of the same style and renders each run once.
type runs struct {
	m   Model
	sb  strings.Builder
	cur strings.Builder
	id  uint8
}

func (r *runs) add(id uint8, text string) {
	if id != r.id {
		r.flush()
		r.id = id
	}
	r.cur.WriteString(text)
}

func (r *runs) flush() {
	if r.cur.Len() == 0 {
		return
	}
	if r.id == clsNone {
		r.sb.WriteString(r.cur.String())
	} else {
		r.sb.WriteString(r.m.styleOf(r.id).Render(r.cur.String()))
	}
	r.cur.Reset()
}

// cellID is the style of the rune at line i, column col.
func (m Model) cellID(i, col int, cls uint8, focused bool, match Pos, matched bool) uint8 {
	p := Pos{i, col}
	switch {
	case focused && p == m.cur:
		return clsCursor
	case m.inSelection(p):
		return clsSelected
	case matched && p == match:
		return clsBracket
	}
	return cls
}

func (m Model) inSelection(p Pos) bool {
	s, e, ok := m.selRange()
	return ok && !before(p, s) && before(p, e)
}

// renderLine renders the text of line i inside textW cells, starting at the horizontal offset.
func (m Model) renderLine(i int, classes []uint8, textW int, focused bool, match Pos, matched bool) string {
	line := m.buf.lines[i]
	if len(m.buf.lines) == 1 && len(line) == 0 {
		return m.renderPlaceholder(textW, focused)
	}
	hOff := m.vw.hOff
	rs := &runs{m: m}
	x := 0
	for col, r := range line {
		if x >= hOff+textW {
			break
		}
		text, w := display(r)
		id := m.cellID(i, col, classes[col], focused, match, matched)
		switch {
		case x+w <= hOff:
		case x < hOff || x+w > hOff+textW:
			visible := min(x+w, hOff+textW) - max(x, hOff)
			rs.add(id, strings.Repeat(" ", visible))
		default:
			rs.add(id, text)
		}
		x += w
	}
	if x < hOff+textW {
		end := Pos{i, len(line)}
		if (focused && end == m.cur) || m.inSelection(end) {
			id := clsSelected
			if focused && end == m.cur {
				id = clsCursor
			}
			rs.add(id, " ")
		}
	}
	rs.flush()
	return rs.sb.String()
}

// renderPlaceholder shows the placeholder, muted, on the empty first line.
func (m Model) renderPlaceholder(textW int, focused bool) string {
	ph := []rune(ansi.Truncate(safe.Text(m.cfg.Placeholder), textW, ""))
	muted := m.cfg.Styles.Muted
	switch {
	case !focused:
		return muted.Render(string(ph))
	case len(ph) == 0:
		return m.cfg.Styles.Cursor.Render(" ")
	}
	return m.cfg.Styles.Cursor.Render(string(ph[:1])) + muted.Render(string(ph[1:]))
}

func (m Model) runeAt(p Pos) (rune, bool) {
	if p.Col < 0 || p.Col >= len(m.buf.lines[p.Line]) {
		return 0, false
	}
	return m.buf.lines[p.Line][p.Col], true
}

// bracketPairs maps a bracket to its partner and the direction to look in.
var bracketPairs = map[rune]struct {
	partner rune
	dir     int
}{
	'(': {')', 1}, '[': {']', 1}, '{': {'}', 1},
	')': {'(', -1}, ']': {'[', -1}, '}': {'{', -1},
}

// advance moves p by one rune in direction dir across line breaks.
func (b *buffer) advance(p Pos, dir int) (Pos, bool) {
	p.Col += dir
	for p.Col < 0 || p.Col >= len(b.lines[p.Line]) {
		if dir > 0 {
			if p.Line == len(b.lines)-1 {
				return p, false
			}
			p.Line++
			p.Col = 0
			continue
		}
		if p.Line == 0 {
			return p, false
		}
		p.Line--
		p.Col = len(b.lines[p.Line]) - 1
	}
	return p, true
}

// matchBracket finds the partner of the bracket at the cursor, or else the one before it,
// counting depth over the raw runes, at most maxBracketScan runes away.
func (m Model) matchBracket() (Pos, bool) {
	at := m.cur
	r, ok := m.runeAt(at)
	if _, isB := bracketPairs[r]; !ok || !isB {
		at.Col--
		r, ok = m.runeAt(at)
	}
	pair, isB := bracketPairs[r]
	if !ok || !isB {
		return Pos{}, false
	}
	depth := 1
	for range maxBracketScan {
		next, more := m.buf.advance(at, pair.dir)
		if !more {
			return Pos{}, false
		}
		at = next
		c, _ := m.runeAt(at)
		switch c {
		case r:
			depth++
		case pair.partner:
			depth--
			if depth == 0 {
				return at, true
			}
		}
	}
	return Pos{}, false
}
