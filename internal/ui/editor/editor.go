// Package editor is the SQL editor: a line-slice buffer with selection, operation-based undo,
// chroma syntax highlight, a line-number gutter and bracket matching (D-59).
package editor

import (
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Config is what New needs.
type Config struct {
	Dialect     string // "postgres", "mysql", "sqlite"
	Styles      theme.Styles
	Registry    *keymap.Registry // scopes editor.insert and editor.normal
	Placeholder string           // shown muted when the buffer is empty, not part of it
	Vim         bool             // vim modes; New starts in INSERT
	Register    *Register        // shared by several editors; nil: New makes a private one
}

// Model is the editor. Like the other components it has a value receiver, but the buffer and
// the undo stacks are updated in place: use the returned Model and drop the old one.
type Model struct {
	cfg      Config
	buf      buffer
	cur      Pos
	anchor   Pos
	hasSel   bool
	want     int  // preferred column of up/down
	wantSet  bool // want is valid (the last move was vertical)
	undo     []step
	redo     []step
	canMerge bool // the last undo step may absorb the next typed rune
	ver      uint64
	lex      chroma.Lexer
	vw       *viewState
	mode     Mode
	count    int    // count typed before a command, 0 for none
	prefix   string // first key of a two-key sequence
	find     string // find action waiting for its character

	reg     *Register
	op      string // operator waiting for its motion
	opCount int    // count typed before the operator
	group   uint64 // undo group of the next steps
	groups  uint64 // last group id given

	searching   bool   // the / prompt is open
	pattern     string // pattern being typed
	searchCount int
	lastPattern string
	emit        tea.Msg // message Update returns as a Cmd
}

// New builds an empty editor.
func New(cfg Config) Model {
	m := Model{cfg: cfg, buf: newBuffer(""), lex: lexerFor(cfg.Dialect), vw: &viewState{}}
	if cfg.Vim {
		m.mode = ModeInsert
	}
	if m.cfg.Register == nil {
		m.cfg.Register = &Register{}
	}
	m.reg = m.cfg.Register
	return m
}

// lexerFor picks the chroma lexer of a dialect.
func lexerFor(dialect string) chroma.Lexer {
	name := "sql"
	switch dialect {
	case "postgres":
		name = "postgresql"
	case "mysql":
		name = "mysql"
	}
	l := lexers.Get(name)
	if l == nil {
		l = lexers.Fallback
	}
	return chroma.Coalesce(l)
}

// SetText replaces the buffer, clears undo and puts the cursor at 0,0.
func (m Model) SetText(s string) Model {
	m.buf = newBuffer(s)
	m.cur, m.hasSel, m.wantSet, m.canMerge = Pos{}, false, false, false
	m.undo, m.redo = nil, nil
	m.anchor = Pos{}
	m.ver++
	m.vw.vOff, m.vw.hOff = 0, 0
	return m.DropPending()
}

// Text returns the lines joined by "\n".
func (m Model) Text() string { return m.buf.String() }

// Lines is the number of lines (at least 1).
func (m Model) Lines() int { return len(m.buf.lines) }

// Cursor is the cursor position.
func (m Model) Cursor() Pos { return m.cur }

// SetCursor moves the cursor, clamped to the buffer, and clears the selection.
func (m Model) SetCursor(p Pos) Model {
	m.cur = m.buf.clamp(p)
	if m.command() {
		m.cur = m.rest(m.cur)
	}
	m.hasSel, m.wantSet, m.canMerge = false, false, false
	m.anchor = m.cur
	return m
}

// CursorOffset is the byte offset of the cursor in Text().
func (m Model) CursorOffset() int { return m.buf.offset(m.cur) }

// Version grows by one on every change of the text.
func (m Model) Version() uint64 { return m.ver }

// Selection returns the selected text; false when nothing is selected.
func (m Model) Selection() (string, bool) {
	s, e, ok := m.selRange()
	if !ok {
		return "", false
	}
	return m.buf.text(s, e), true
}

// InsertText inserts s at the cursor, replacing the selection, as one undo step. With vim it
// ends in INSERT; from a command mode on the last character of a line it appends to the line.
func (m Model) InsertText(s string) Model {
	switch {
	case s == "":
	case m.visual():
		m.replaceVisual(s)
	case m.command():
		m.newGroup()
		m.afterLast()
		m.insert(s, false)
	default:
		m.insert(s, false)
	}
	if m.cfg.Vim {
		m = m.DropPending()
		m.mode, m.hasSel = ModeInsert, false
	}
	return m
}

// SelectionRange returns the bounds of the selection, to excluded; false when nothing is
// selected.
func (m Model) SelectionRange() (from, to Pos, ok bool) { return m.selRange() }

// ReplaceRange replaces from..to with text, puts the cursor after it and leaves VISUAL. own
// makes it an undo step of its own; otherwise it is part of the current INSERT session. The
// same text changes nothing but the cursor.
func (m Model) ReplaceRange(from, to Pos, text string, own bool) Model {
	from, to = m.buf.clamp(from), m.buf.clamp(to)
	if before(to, from) {
		from, to = to, from
	}
	m = m.DropPending()
	if m.visual() {
		m.mode = ModeNormal
	}
	m.hasSel, m.wantSet = false, false
	text = normalize(text)
	if m.buf.text(from, to) == text {
		m.cur = endOf(from, text)
	} else {
		session := m.group
		if own || m.mode != ModeInsert {
			m.newGroup()
		}
		m.edit(from, to, text, false)
		if own {
			m.group = session
		}
	}
	if m.command() {
		m.cur = m.rest(m.cur)
	}
	m.canMerge = false
	return m
}

// newGroup starts an undo group.
func (m *Model) newGroup() {
	m.groups++
	m.group = m.groups
}

func (m Model) selRange() (Pos, Pos, bool) {
	if m.visual() {
		from, to := m.visualRange()
		if from == to {
			return Pos{}, Pos{}, false
		}
		return from, to, true
	}
	if !m.hasSel || m.anchor == m.cur {
		return Pos{}, Pos{}, false
	}
	if before(m.anchor, m.cur) {
		return m.anchor, m.cur, true
	}
	return m.cur, m.anchor, true
}

// movement describes an editor action that moves the cursor.
type movement struct {
	to       func(*Model) Pos
	extend   bool // keep the anchor: the selection grows
	vertical bool // keeps the preferred column
}

var movements = map[string]movement{
	"left":         {to: (*Model).toLeft},
	"right":        {to: (*Model).toRight},
	"up":           {to: func(m *Model) Pos { return m.toLine(-1) }, vertical: true},
	"down":         {to: func(m *Model) Pos { return m.toLine(1) }, vertical: true},
	"line_start":   {to: func(m *Model) Pos { return Pos{m.cur.Line, 0} }},
	"line_end":     {to: func(m *Model) Pos { return Pos{m.cur.Line, m.buf.lineLen(m.cur.Line)} }},
	"page_up":      {to: func(m *Model) Pos { return m.toLine(-m.page()) }, vertical: true},
	"page_down":    {to: func(m *Model) Pos { return m.toLine(m.page()) }, vertical: true},
	"select_left":  {to: (*Model).toLeft, extend: true},
	"select_right": {to: (*Model).toRight, extend: true},
	"select_up":    {to: func(m *Model) Pos { return m.toLine(-1) }, extend: true, vertical: true},
	"select_down":  {to: func(m *Model) Pos { return m.toLine(1) }, extend: true, vertical: true},
}

func (m *Model) page() int { return max(1, m.vw.height-1) }

func (m *Model) toLeft() Pos {
	switch {
	case m.cur.Col > 0:
		return Pos{m.cur.Line, m.cur.Col - 1}
	case m.cur.Line > 0:
		return Pos{m.cur.Line - 1, m.buf.lineLen(m.cur.Line - 1)}
	}
	return m.cur
}

func (m *Model) toRight() Pos {
	switch {
	case m.cur.Col < m.buf.lineLen(m.cur.Line):
		return Pos{m.cur.Line, m.cur.Col + 1}
	case m.cur.Line < len(m.buf.lines)-1:
		return Pos{m.cur.Line + 1, 0}
	}
	return m.cur
}

// toLine moves dy lines keeping the preferred column; it stays put at the first or last line.
func (m *Model) toLine(dy int) Pos {
	line := min(max(m.cur.Line+dy, 0), len(m.buf.lines)-1)
	if line == m.cur.Line {
		return m.cur
	}
	want := m.cur.Col
	if m.wantSet {
		want = m.want
	}
	return Pos{line, min(want, m.buf.lineLen(line))}
}

func (m *Model) move(mv movement) {
	to := mv.to(m)
	want := m.cur.Col
	if m.wantSet {
		want = m.want
	}
	if mv.extend && !m.hasSel {
		m.anchor = m.cur
	}
	m.hasSel = mv.extend
	m.cur = to
	m.want, m.wantSet = want, mv.vertical
	m.canMerge = false
}

// action returns the editor.insert action k is bound to, when the editor handles it itself.
func (m Model) action(k tea.KeyPressMsg) (string, bool) {
	if m.cfg.Registry == nil {
		return "", false
	}
	id, ok := m.cfg.Registry.Match(keymap.ScopeEditorInsert, k.String())
	if !ok {
		return "", false
	}
	if _, mv := movements[id]; mv {
		return id, true
	}
	switch id {
	case "undo", "redo", "indent", "clear_selection":
		return id, true
	}
	return "", false
}

// keyText is the text a key types: its Text, or a space; empty with ctrl or alt held.
func keyText(k tea.KeyPressMsg) string {
	if k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta|tea.ModSuper) != 0 {
		return ""
	}
	if k.Text != "" {
		return k.Text
	}
	if k.Code == tea.KeySpace {
		return " "
	}
	return ""
}

// plainKey reports whether k is code with no ctrl, alt, meta or super.
func plainKey(k tea.KeyPressMsg, code rune) bool {
	return k.Code == code && k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta|tea.ModSuper) == 0
}

// Captures reports whether the editor handles k itself; the keys the app handles (run, cancel,
// history, quick search, maximize) and every other key are left to it.
func (m Model) Captures(k tea.KeyPressMsg) bool {
	if m.command() {
		return m.capturesCommand(k)
	}
	if _, ok := m.action(k); ok {
		return true
	}
	return keyText(k) != "" || plainKey(k, tea.KeyEnter) || plainKey(k, tea.KeyBackspace) || plainKey(k, tea.KeyDelete)
}

// Update handles key presses and pastes.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		switch {
		case m.searching:
			m.searchPaste(msg.Content)
		case m.command():
			m.commandPaste(msg.Content)
		default:
			m.insert(msg.Content, false)
		}
	case tea.KeyPressMsg:
		if m.command() {
			m.commandKey(msg)
		} else {
			m.key(msg)
		}
	}
	if out := m.emit; out != nil {
		m.emit = nil
		return m, func() tea.Msg { return out }
	}
	return m, nil
}

func (m *Model) key(k tea.KeyPressMsg) {
	if id, ok := m.action(k); ok {
		m.run(id)
		return
	}
	switch {
	case plainKey(k, tea.KeyEnter):
		m.insert("\n", false)
	case plainKey(k, tea.KeyBackspace):
		m.deleteBack()
	case plainKey(k, tea.KeyDelete):
		m.deleteForward()
	default:
		if t := keyText(k); t != "" {
			m.insert(t, utf8.RuneCountInString(t) == 1)
		}
	}
}

func (m *Model) run(id string) {
	if mv, ok := movements[id]; ok {
		m.move(mv)
		return
	}
	switch id {
	case "undo":
		m.undoStep()
	case "redo":
		m.redoStep()
	case "indent":
		m.insert("  ", false)
	case "clear_selection":
		m.hasSel = false
		if m.mode == ModeInsert {
			m.leaveInsert()
		}
	}
}

// insert replaces the selection (or nothing) with s. merge lets a typed rune join the previous
// undo step.
func (m *Model) insert(s string, merge bool) {
	if s == "" {
		return
	}
	if from, to, ok := m.selRange(); ok {
		m.edit(from, to, s, false)
		return
	}
	m.edit(m.cur, m.cur, s, merge && normalize(s) != "\n")
}

func (m *Model) deleteBack() {
	if from, to, ok := m.selRange(); ok {
		m.edit(from, to, "", false)
		return
	}
	m.edit(m.toLeft(), m.cur, "", false)
}

func (m *Model) deleteForward() {
	if from, to, ok := m.selRange(); ok {
		m.edit(from, to, "", false)
		return
	}
	m.edit(m.cur, m.toRight(), "", false)
}

// edit replaces from..to with ins and records an undo step.
func (m *Model) edit(from, to Pos, ins string, merge bool) {
	if from == to && ins == "" {
		return
	}
	prev := m.cur
	if from != to && m.hasSel {
		prev = from
	}
	removed, end := m.buf.replace(from, to, ins)
	m.ver++
	m.cur, m.hasSel, m.wantSet = end, false, false
	m.redo = nil
	if merge && m.canMerge && len(m.undo) > 0 {
		last := &m.undo[len(m.undo)-1]
		if last.group == m.group && last.removed == "" && last.after == prev && last.after.Line == from.Line {
			last.insert += ins
			last.after = end
			return
		}
	}
	m.undo = append(m.undo, step{
		at: from, removed: removed, insert: ins, before: prev, after: end, group: m.group, home: from,
	})
	if len(m.undo) > maxUndo {
		m.undo = m.undo[len(m.undo)-maxUndo:]
	}
	m.canMerge = merge
}

// editHome is edit for a change whose start, where u puts the cursor, is not from.
func (m *Model) editHome(from, to Pos, ins string, home Pos) {
	ver := m.ver
	m.edit(from, to, ins, false)
	if m.ver != ver {
		m.undo[len(m.undo)-1].home = home
	}
}

// undoGroups is u: it undoes n groups.
func (m *Model) undoGroups(n int) {
	for range max(n, 1) {
		if len(m.undo) == 0 {
			return
		}
		group := m.undo[len(m.undo)-1].group
		var home Pos
		for len(m.undo) > 0 && m.undo[len(m.undo)-1].group == group {
			home = m.undo[len(m.undo)-1].home
			m.undoStep()
		}
		m.cur = m.rest(m.buf.clamp(home))
	}
}

// redoGroups is ctrl+r: it redoes n groups.
func (m *Model) redoGroups(n int) {
	for range max(n, 1) {
		if len(m.redo) == 0 {
			return
		}
		first := m.redo[len(m.redo)-1]
		for len(m.redo) > 0 && m.redo[len(m.redo)-1].group == first.group {
			m.redoStep()
		}
		m.cur = m.rest(m.buf.clamp(first.home))
	}
}

func (m *Model) undoStep() {
	if len(m.undo) == 0 {
		return
	}
	s := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.buf.replace(s.at, endOf(s.at, s.insert), s.removed)
	m.redo = append(m.redo, s)
	m.settle(s.before)
}

func (m *Model) redoStep() {
	if len(m.redo) == 0 {
		return
	}
	s := m.redo[len(m.redo)-1]
	m.redo = m.redo[:len(m.redo)-1]
	m.buf.replace(s.at, endOf(s.at, s.removed), s.insert)
	m.undo = append(m.undo, s)
	m.settle(s.after)
}

// settle puts the cursor at p after an undo or a redo.
func (m *Model) settle(p Pos) {
	m.ver++
	m.cur = m.buf.clamp(p)
	if m.command() {
		m.cur = m.rest(m.cur)
	}
	m.hasSel, m.wantSet, m.canMerge = false, false, false
}
