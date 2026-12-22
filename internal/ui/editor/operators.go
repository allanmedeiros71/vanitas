package editor

import (
	"strings"
	"unicode"
)

// maxPaste caps the bytes a counted paste inserts.
const maxPaste = 10 << 20

// Register holds the last yanked or deleted text.
type Register struct {
	Text  string
	Lines bool // whole lines, Text without the final "\n"
}

// YankMsg reports the text copied by y.
type YankMsg struct {
	Text  string
	Lines int // 0 for part of a line; else the number of lines, and Text ends with "\n"
}

// findActions wait for a character, also after an operator.
var findActions = map[string]bool{"find_char": true, "find_char_back": true, "till_char": true, "till_char_back": true}

// normalCommands are the actions of NORMAL that are not motions, finds or searches.
var normalCommands = map[string]func(m *Model, n int){
	"insert":            func(m *Model, _ int) { m.enterInsert(m.cur.Col) },
	"append":            func(m *Model, _ int) { m.enterInsert(min(m.cur.Col+1, m.buf.lineLen(m.cur.Line))) },
	"insert_line_start": func(m *Model, _ int) { m.enterInsert(m.firstNonBlank(m.cur.Line)) },
	"append_line_end":   func(m *Model, _ int) { m.enterInsert(m.buf.lineLen(m.cur.Line)) },
	"open_below":        func(m *Model, _ int) { m.openLine(true) },
	"open_above":        func(m *Model, _ int) { m.openLine(false) },
	"visual":            func(m *Model, _ int) { m.enterVisual(ModeVisual) },
	"visual_line":       func(m *Model, _ int) { m.enterVisual(ModeVisualLine) },
	"delete":            func(m *Model, n int) { m.op, m.opCount = "delete", n },
	"change":            func(m *Model, n int) { m.op, m.opCount = "change", n },
	"yank":              func(m *Model, n int) { m.op, m.opCount = "yank", n },
	"delete_char":       (*Model).deleteChars,
	"paste_after":       func(m *Model, n int) { m.paste(true, n) },
	"paste_before":      func(m *Model, n int) { m.paste(false, n) },
	"undo":              (*Model).undoGroups,
	"redo":              (*Model).redoGroups,
}

// visualCommands are the actions of VISUAL and V-LINE; every other editing action is ignored.
var visualCommands = map[string]func(m *Model){
	"visual":      func(m *Model) { m.toggleVisual(ModeVisual) },
	"visual_line": func(m *Model) { m.toggleVisual(ModeVisualLine) },
	"delete":      func(m *Model) { m.visualOperator("delete") },
	"delete_char": func(m *Model) { m.visualOperator("delete") },
	"change":      func(m *Model) { m.visualOperator("change") },
	"yank":        func(m *Model) { m.visualOperator("yank") },
}

// mulCount multiplies the counts typed before and after an operator; 0 when none was typed.
func mulCount(a, b int) int {
	if a == 0 && b == 0 {
		return 0
	}
	return min(max(a, 1)*max(b, 1), maxCount)
}

// operatorKey handles the action that follows an operator: a motion, the operator itself or
// anything else, which drops it.
func (m *Model) operatorKey(id string, n int) {
	if findActions[id] {
		m.find, m.count = id, n
		return
	}
	op, total := m.op, mulCount(m.opCount, n)
	m.op, m.opCount = "", 0
	if _, ok := motions[id]; ok {
		m.operatorMotion(op, id, total)
		return
	}
	if id == op {
		last := min(m.cur.Line+max(total, 1)-1, len(m.buf.lines)-1)
		m.lineOperator(op, m.cur.Line, last, true)
	}
}

// operatorMotion applies op to the text a motion covers.
func (m *Model) operatorMotion(op, id string, n int) {
	if id == "next_word" || id == "next_big_word" {
		m.wordOperator(op, id, n)
		return
	}
	// l covers the last character of the line too, as in vim
	if id == "right" && m.buf.lineLen(m.cur.Line) > 0 {
		m.charsOperator(op, n)
		return
	}
	mv := motions[id]
	to := mv.to(m, n)
	// $ does not move on the last character of a line, and covers it
	if to == m.cur && (id != "line_end" || m.buf.lineLen(to.Line) == 0) {
		return
	}
	if mv.kind == linewise {
		m.lineOperator(op, min(m.cur.Line, to.Line), max(m.cur.Line, to.Line), false)
		return
	}
	kind := mv.kind
	// } stops on a character only at the end of the buffer, which it then includes
	if id == "next_paragraph" && m.buf.lineLen(to.Line) > 0 {
		kind = inclusive
	}
	from, end := m.charRange(kind, to)
	m.charOperator(op, from, end)
}

// wordOperator applies op to the range of w or W. cw on a non-blank ends as ce does, except
// that on the last character of a word the first count ends there.
func (m *Model) wordOperator(op, id string, n int) {
	class, endMotion := wordClass, "word_end"
	if id == "next_big_word" {
		class, endMotion = bigWordClass, "big_word_end"
	}
	r, ok := m.runeAt(m.cur)
	if op != "change" || !ok || unicode.IsSpace(r) {
		m.charOperator(op, m.cur, m.wordRangeEnd(n, class))
		return
	}
	to, ends := m.cur, max(n, 1)
	if m.classAt(Pos{m.cur.Line, m.cur.Col + 1}, class) != class(r) {
		ends--
	}
	if ends > 0 {
		to = motions[endMotion].to(m, ends)
	}
	from, end := m.charRange(inclusive, to)
	m.charOperator(op, from, end)
}

// operatorFind applies the pending operator to the range of f, F, t or T.
func (m *Model) operatorFind(id string, r rune, n int) {
	op, total := m.op, mulCount(m.opCount, n)
	m.op, m.opCount = "", 0
	// t may not move although the character was found: ask f or F
	probe := "find_char"
	if id == "find_char_back" || id == "till_char_back" {
		probe = "find_char_back"
	}
	if found, _ := m.findTarget(probe, r, total); found == m.cur {
		return
	}
	to, kind := m.findTarget(id, r, total)
	from, end := m.charRange(kind, to)
	m.charOperator(op, from, end)
}

// charRange turns the cursor and the target of a motion into the range [from, end).
func (m *Model) charRange(kind motionKind, to Pos) (Pos, Pos) {
	from, end := m.cur, to
	if before(end, from) {
		from, end = end, from
	}
	switch {
	case kind == inclusive:
		end.Col = min(end.Col+1, m.buf.lineLen(end.Line))
	case end.Col == 0 && end.Line > from.Line:
		end = Pos{end.Line - 1, m.buf.lineLen(end.Line - 1)}
	}
	return from, end
}

// wordRangeEnd is where the range of n w or W ends. When the last word moved over ends its
// line, the range stops at the end of that line: lines are not joined.
func (m *Model) wordRangeEnd(n int, class func(rune) int) Pos {
	p := m.cur
	for i := max(n, 1); ; i-- {
		q := m.nextWord(p, class)
		// without a next word, nextWord gives the last character, which may not start one
		starts := q != p && m.classAt(q, class) != blank &&
			(q.Col == 0 || m.classAt(Pos{q.Line, q.Col - 1}, class) != m.classAt(q, class))
		if !starts || (i == 1 && q.Line > p.Line) {
			return Pos{p.Line, m.buf.lineLen(p.Line)}
		}
		if i == 1 {
			return q
		}
		p = q
	}
}

// charOperator applies op to [from, to).
func (m *Model) charOperator(op string, from, to Pos) {
	if from == to {
		if op == "change" {
			m.enterInsert(from.Col)
		}
		return
	}
	text := m.buf.text(from, to)
	*m.reg = Register{Text: text}
	m.cur, m.wantSet = from, false
	switch op {
	case "yank":
		m.cur = m.rest(from)
		m.emit = YankMsg{Text: text}
	case "delete":
		m.edit(from, to, "", false)
		m.cur = m.rest(m.cur)
	case "change":
		m.edit(from, to, "", false)
		m.enterInsert(m.cur.Col)
	}
}

// lineOperator applies op to the lines first..last. stay leaves the cursor of a yank in place.
func (m *Model) lineOperator(op string, first, last int, stay bool) {
	text := m.joinLines(first, last+1)
	*m.reg = Register{Text: text, Lines: true}
	m.wantSet = false
	switch op {
	case "yank":
		if !stay {
			m.cur = m.rest(Pos{first, 0})
		}
		m.emit = YankMsg{Text: text + "\n", Lines: last - first + 1}
	case "delete":
		m.deleteLines(first, last)
	case "change":
		m.cur = Pos{first, 0}
		m.edit(Pos{first, 0}, Pos{last, m.buf.lineLen(last)}, "", false)
		m.enterInsert(0)
	}
}

// deleteLines removes whole lines; deleting every line leaves an empty one.
func (m *Model) deleteLines(first, last int) {
	from, to := Pos{first, 0}, Pos{last, m.buf.lineLen(last)}
	switch {
	case last < len(m.buf.lines)-1:
		to = Pos{last + 1, 0}
	case first > 0:
		from = Pos{first - 1, m.buf.lineLen(first - 1)}
	}
	home := Pos{first, m.firstNonBlank(first)}
	m.cur = home
	m.editHome(from, to, "", home)
	line := min(first, len(m.buf.lines)-1)
	m.cur = m.rest(Pos{line, m.firstNonBlank(line)})
}

// charsOperator applies op to up to n characters of the line, from the cursor.
func (m *Model) charsOperator(op string, n int) {
	to := Pos{m.cur.Line, min(m.cur.Col+max(n, 1), m.buf.lineLen(m.cur.Line))}
	m.charOperator(op, m.cur, to)
}

// deleteChars is x.
func (m *Model) deleteChars(n int) { m.charsOperator("delete", n) }

// openLine is o (below) and O: an empty line, in INSERT.
func (m *Model) openLine(below bool) {
	at := Pos{m.cur.Line, 0}
	if below {
		at.Col = m.buf.lineLen(at.Line)
	}
	m.editHome(at, at, "\n", m.cur)
	if !below {
		m.cur = at
	}
	m.enterInsert(m.cur.Col)
}

// paste is p (after) and P.
func (m *Model) paste(after bool, n int) {
	r := *m.reg
	size := len(r.Text)
	if r.Lines {
		size++
	}
	if size == 0 {
		return
	}
	n = max(1, min(n, maxPaste/size))
	if r.Lines {
		m.pasteLines(after, strings.Repeat(r.Text+"\n", n))
		return
	}
	at := m.cur
	if after {
		at.Col = min(at.Col+1, m.buf.lineLen(at.Line))
	}
	m.edit(at, at, strings.Repeat(r.Text, n), false)
	end := m.cur
	if end.Col > 0 {
		end.Col--
	} else {
		end = Pos{end.Line - 1, m.buf.lineLen(end.Line - 1)}
	}
	m.cur = m.rest(end)
}

// pasteLines inserts block, lines each ended by "\n", below (after) or above the current line.
func (m *Model) pasteLines(after bool, block string) {
	home := m.cur
	at, line := Pos{home.Line, 0}, home.Line
	if after {
		at.Col = m.buf.lineLen(line)
		block = "\n" + strings.TrimSuffix(block, "\n")
		line++
	}
	m.editHome(at, at, block, home)
	m.cur = m.rest(Pos{line, m.firstNonBlank(line)})
}

func (m *Model) enterVisual(mode Mode) {
	m.mode, m.anchor, m.hasSel = mode, m.cur, false
}

// toggleVisual leaves VISUAL on the key of the current mode and switches on the other one.
func (m *Model) toggleVisual(mode Mode) {
	if m.mode == mode {
		m.mode = ModeNormal
		return
	}
	m.mode = mode
}

// visual reports whether the mode is VISUAL or V-LINE.
func (m Model) visual() bool { return m.mode == ModeVisual || m.mode == ModeVisualLine }

// visualRange is the range selected in VISUAL, the character under the cursor included, or the
// whole lines of V-LINE.
func (m Model) visualRange() (Pos, Pos) {
	from, to := m.buf.clamp(m.anchor), m.cur
	if before(to, from) {
		from, to = to, from
	}
	switch {
	case m.mode == ModeVisualLine:
		from.Col, to.Col = 0, m.buf.lineLen(to.Line)
	case to.Col < m.buf.lineLen(to.Line):
		to.Col++
	case to.Line < len(m.buf.lines)-1: // an empty line: its line break is selected
		to = Pos{to.Line + 1, 0}
	}
	return from, to
}

// visualOperator applies op to the selection and leaves VISUAL.
func (m *Model) visualOperator(op string) {
	from, to := m.visualRange()
	lines := m.mode == ModeVisualLine
	m.mode = ModeNormal
	if lines {
		m.lineOperator(op, from.Line, to.Line, false)
		return
	}
	m.charOperator(op, from, to)
}

// replaceVisual puts s in place of the selection, as one undo step, and leaves VISUAL.
func (m *Model) replaceVisual(s string) {
	from, to := m.visualRange()
	m.newGroup()
	m.mode, m.cur, m.wantSet = ModeNormal, from, false
	m.edit(from, to, s, false)
}
