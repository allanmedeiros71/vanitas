package editor

import (
	"math"
	"slices"
	"unicode"
)

// motionKind says which text a motion covers when an operator uses it.
type motionKind int

const (
	exclusive motionKind = iota
	inclusive
	linewise
)

// columnRule says what a motion does to the preferred column of up/down.
type columnRule int

const (
	columnFree columnRule = iota // the column reached is the new preferred one
	columnKeep                   // vertical moves keep it
	columnEnd                    // after $ it is the end of every line
)

// motion is a vim motion. to returns its target for a count, 0 when none was typed.
type motion struct {
	to     func(m *Model, n int) Pos
	kind   motionKind
	column columnRule
}

// motions are the editor.normal actions that move the cursor, except the finds.
var motions = map[string]motion{
	"left":            {to: repeated((*Model).charLeft), kind: exclusive},
	"right":           {to: repeated((*Model).charRight), kind: exclusive},
	"down":            {to: func(m *Model, n int) Pos { return m.toLine(max(n, 1)) }, kind: linewise, column: columnKeep},
	"up":              {to: func(m *Model, n int) Pos { return m.toLine(-max(n, 1)) }, kind: linewise, column: columnKeep},
	"page_down":       {to: func(m *Model, n int) Pos { return m.toLine(m.page() * max(n, 1)) }, kind: linewise, column: columnKeep},
	"page_up":         {to: func(m *Model, n int) Pos { return m.toLine(-m.page() * max(n, 1)) }, kind: linewise, column: columnKeep},
	"next_word":       {to: repeated(func(m *Model, p Pos) Pos { return m.nextWord(p, wordClass) }), kind: exclusive},
	"next_big_word":   {to: repeated(func(m *Model, p Pos) Pos { return m.nextWord(p, bigWordClass) }), kind: exclusive},
	"prev_word":       {to: repeated(func(m *Model, p Pos) Pos { return m.prevWord(p, wordClass) }), kind: exclusive},
	"prev_big_word":   {to: repeated(func(m *Model, p Pos) Pos { return m.prevWord(p, bigWordClass) }), kind: exclusive},
	"word_end":        {to: repeated(func(m *Model, p Pos) Pos { return m.wordEnd(p, wordClass) }), kind: inclusive},
	"big_word_end":    {to: repeated(func(m *Model, p Pos) Pos { return m.wordEnd(p, bigWordClass) }), kind: inclusive},
	"line_start":      {to: func(m *Model, _ int) Pos { return Pos{m.cur.Line, 0} }, kind: exclusive},
	"first_non_blank": {to: func(m *Model, _ int) Pos { return Pos{m.cur.Line, m.firstNonBlank(m.cur.Line)} }, kind: exclusive},
	"line_end":        {to: (*Model).lineEnd, kind: inclusive, column: columnEnd},
	"first_line":      {to: func(m *Model, n int) Pos { return m.gotoLine(n, 1) }, kind: linewise},
	"last_line":       {to: func(m *Model, n int) Pos { return m.gotoLine(n, len(m.buf.lines)) }, kind: linewise},
	// a count is ignored: repeating % would only go back and forth
	"match_bracket":  {to: func(m *Model, _ int) Pos { return m.partnerBracket() }, kind: inclusive},
	"prev_paragraph": {to: repeated((*Model).prevParagraph), kind: exclusive},
	"next_paragraph": {to: repeated((*Model).nextParagraph), kind: exclusive},
}

// repeated applies step count times from the cursor, stopping when the position stays.
func repeated(step func(*Model, Pos) Pos) func(*Model, int) Pos {
	return func(m *Model, n int) Pos {
		p := m.cur
		for range max(n, 1) {
			q := step(m, p)
			if q == p {
				break
			}
			p = q
		}
		return p
	}
}

// jump moves the cursor to the target of a motion.
func (m *Model) jump(to Pos, column columnRule) {
	want := m.cur.Col
	if m.wantSet {
		want = m.want
	}
	if column == columnEnd {
		want = math.MaxInt
	}
	m.cur = m.rest(to)
	m.want, m.wantSet = want, column != columnFree
	m.hasSel, m.canMerge = false, false
}

func (m *Model) charLeft(p Pos) Pos {
	p.Col = max(p.Col-1, 0)
	return p
}

func (m *Model) charRight(p Pos) Pos {
	p.Col = min(p.Col+1, m.lastCol(p.Line))
	return p
}

// next is the following resting position; an empty line has one.
func (m *Model) next(p Pos) (Pos, bool) {
	if p.Col+1 < m.buf.lineLen(p.Line) {
		return Pos{p.Line, p.Col + 1}, true
	}
	if p.Line+1 < len(m.buf.lines) {
		return Pos{p.Line + 1, 0}, true
	}
	return p, false
}

// prev is the preceding resting position.
func (m *Model) prev(p Pos) (Pos, bool) {
	if p.Col > 0 {
		return Pos{p.Line, p.Col - 1}, true
	}
	if p.Line > 0 {
		return Pos{p.Line - 1, m.lastCol(p.Line - 1)}, true
	}
	return p, false
}

// Classes of the runes of a word motion; a word is a run of one class above blank.
const (
	emptyLine = -1
	blank     = 0
)

func wordClass(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return blank
	case unicode.IsLetter(r), unicode.IsDigit(r), r == '_':
		return 1
	}
	return 2
}

func bigWordClass(r rune) int {
	if unicode.IsSpace(r) {
		return blank
	}
	return 1
}

func (m *Model) classAt(p Pos, class func(rune) int) int {
	r, ok := m.runeAt(p)
	if !ok {
		return emptyLine
	}
	return class(r)
}

// nextWord is the start of the following word, or the last character of the buffer.
func (m *Model) nextWord(p Pos, class func(rune) int) Pos {
	c := m.classAt(p, class)
	q, ok := m.next(p)
	for ok && c > blank && q.Line == p.Line && m.classAt(q, class) == c {
		q, ok = m.next(q)
	}
	for ok && m.classAt(q, class) == blank {
		q, ok = m.next(q)
	}
	if !ok {
		last := len(m.buf.lines) - 1
		return Pos{last, m.lastCol(last)}
	}
	return q
}

// prevWord is the start of the word before p.
func (m *Model) prevWord(p Pos, class func(rune) int) Pos {
	q, ok := m.prev(p)
	if !ok {
		return p
	}
	for m.classAt(q, class) == blank {
		if q, ok = m.prev(q); !ok {
			return q
		}
	}
	c := m.classAt(q, class)
	for c > blank && q.Col > 0 && m.classAt(Pos{q.Line, q.Col - 1}, class) == c {
		q.Col--
	}
	return q
}

// wordEnd is the end of the word at or after the position following p; p when there is none.
func (m *Model) wordEnd(p Pos, class func(rune) int) Pos {
	q, ok := m.next(p)
	for ok && m.classAt(q, class) <= blank {
		q, ok = m.next(q)
	}
	if !ok {
		return p
	}
	c := m.classAt(q, class)
	for q.Col+1 < m.buf.lineLen(q.Line) && m.classAt(Pos{q.Line, q.Col + 1}, class) == c {
		q.Col++
	}
	return q
}

// firstNonBlank is the column of the first non-blank of a line, its length when there is none.
func (m *Model) firstNonBlank(line int) int {
	i := slices.IndexFunc(m.buf.lines[line], func(r rune) bool { return !unicode.IsSpace(r) })
	if i < 0 {
		return m.buf.lineLen(line)
	}
	return i
}

// lineEnd is the last character of the line n-1 lines down.
func (m *Model) lineEnd(n int) Pos {
	line := min(m.cur.Line+max(n, 1)-1, len(m.buf.lines)-1)
	return Pos{line, m.lastCol(line)}
}

// gotoLine is the first non-blank of line n (1-based), or of line def without a count.
func (m *Model) gotoLine(n, def int) Pos {
	if n == 0 {
		n = def
	}
	line := min(n, len(m.buf.lines)) - 1
	return Pos{line, m.firstNonBlank(line)}
}

// partnerBracket is the partner of the first bracket at or after the cursor in its line.
func (m *Model) partnerBracket() Pos {
	line := m.buf.lines[m.cur.Line]
	for col := m.cur.Col; col < len(line); col++ {
		if _, ok := bracketPairs[line[col]]; !ok {
			continue
		}
		at := *m
		at.cur.Col = col
		if to, ok := at.matchBracket(); ok {
			return to
		}
		break
	}
	return m.cur
}

func (m *Model) prevParagraph(p Pos) Pos {
	for line := p.Line - 1; line >= 0; line-- {
		if m.buf.lineLen(line) == 0 {
			return Pos{line, 0}
		}
	}
	return Pos{}
}

func (m *Model) nextParagraph(p Pos) Pos {
	for line := p.Line + 1; line < len(m.buf.lines); line++ {
		if m.buf.lineLen(line) == 0 {
			return Pos{line, 0}
		}
	}
	last := len(m.buf.lines) - 1
	return Pos{last, m.lastCol(last)}
}

// findTarget is the target of f, F, t or T: the nth r in the line, the cursor when not found.
func (m *Model) findTarget(id string, r rune, n int) (Pos, motionKind) {
	dir, short, kind := 1, 0, inclusive
	switch id {
	case "find_char_back":
		dir, kind = -1, exclusive
	case "till_char":
		short = -1
	case "till_char_back":
		dir, short, kind = -1, 1, exclusive
	}
	line, left := m.buf.lines[m.cur.Line], max(n, 1)
	for col := m.cur.Col + dir; col >= 0 && col < len(line); col += dir {
		if line[col] != r {
			continue
		}
		if left--; left == 0 {
			return Pos{m.cur.Line, col + short}, kind
		}
	}
	return m.cur, kind
}
