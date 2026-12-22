package editor

import (
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

// Mode is the vim mode of the editor.
type Mode int

// The modes. ModePlain is the editor without vim.
const (
	ModePlain Mode = iota
	ModeNormal
	ModeInsert
	ModeVisual
	ModeVisualLine
)

var modeNames = [...]string{ModePlain: "", ModeNormal: "NORMAL", ModeInsert: "INSERT", ModeVisual: "VISUAL", ModeVisualLine: "V-LINE"}

// String is the text shown for the mode; empty without vim.
func (m Mode) String() string {
	if m < 0 || int(m) >= len(modeNames) {
		return ""
	}
	return modeNames[m]
}

// maxCount caps the count typed before a command.
const maxCount = 999999

// appActions are the editor.normal actions the app handles.
var appActions = map[string]bool{
	"run": true, "run_all": true, "cancel": true, "history": true, "quick_search": true,
	"maximize": true, "prev_tab": true, "next_tab": true, "leader": true, "help": true,
	"next_panel": true, "prev_panel": true,
}

// Mode is the current vim mode.
func (m Model) Mode() Mode { return m.mode }

// SetMode changes the vim mode, clearing the selection and what is pending. It has no effect
// without Config.Vim.
func (m Model) SetMode(mode Mode) Model {
	if !m.cfg.Vim {
		return m
	}
	m = m.DropPending()
	m.mode = mode
	m.hasSel, m.wantSet, m.canMerge = false, false, false
	if m.command() {
		m.cur = m.rest(m.cur)
	}
	return m
}

// AwaitsKey reports whether a key prefix or a find is waiting for its next key.
func (m Model) AwaitsKey() bool { return m.prefix != "" || m.find != "" }

// DropPending forgets the count, the prefix and the find; the mode and a selection stay.
func (m Model) DropPending() Model {
	m.count, m.prefix, m.find = 0, "", ""
	return m
}

// command reports whether keys are commands (NORMAL and the VISUAL modes), not text.
func (m Model) command() bool {
	return m.mode == ModeNormal || m.mode == ModeVisual || m.mode == ModeVisualLine
}

// lastCol is the last column the cursor rests on in command modes.
func (m Model) lastCol(line int) int { return max(m.buf.lineLen(line)-1, 0) }

// rest moves a position of the buffer off the end of its line.
func (m Model) rest(p Pos) Pos {
	p.Col = min(p.Col, m.lastCol(p.Line))
	return p
}

// modified reports whether ctrl, alt, meta or super is held.
func modified(k tea.KeyPressMsg) bool {
	return k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta|tea.ModSuper) != 0
}

// match returns the editor.normal action bound to keys.
func (m Model) match(keys string) (string, bool) {
	if m.cfg.Registry == nil {
		return "", false
	}
	return m.cfg.Registry.Match(keymap.ScopeEditorNormal, keys)
}

func (m Model) isPrefix(keys string) bool {
	return m.cfg.Registry != nil && m.cfg.Registry.IsPrefix(keymap.ScopeEditorNormal, keys)
}

// capturesCommand is Captures in the command modes: every key without a modifier and every bound
// key, except those of the app while nothing is pending.
func (m Model) capturesCommand(k tea.KeyPressMsg) bool {
	if id, ok := m.match(k.String()); ok {
		return !appActions[id] || m.AwaitsKey()
	}
	return !modified(k) || m.isPrefix(k.String())
}

// commandKey handles a key in the command modes.
func (m *Model) commandKey(k tea.KeyPressMsg) {
	s := k.String()
	switch {
	case m.find != "":
		m.findKey(k)
	case m.prefix != "":
		id, ok := m.match(m.prefix + " " + s)
		m.prefix = ""
		if !ok {
			m.count = 0
			return
		}
		m.do(id)
	case m.countKey(s):
	case m.isPrefix(s):
		m.prefix = s
	default:
		id, _ := m.match(s) // an unbound key does nothing and drops the count
		m.do(id)
	}
}

// countKey adds a digit to the count; a 0 only continues one.
func (m *Model) countKey(s string) bool {
	if len(s) != 1 || s[0] < '0' || s[0] > '9' || (s == "0" && m.count == 0) {
		return false
	}
	m.count = min(m.count*10+int(s[0]-'0'), maxCount)
	return true
}

// findKey takes the character f, F, t or T waits for; a key that types nothing drops the find.
func (m *Model) findKey(k tea.KeyPressMsg) {
	id, n := m.find, m.count
	m.find, m.count = "", 0
	if t := keyText(k); t != "" {
		r, _ := utf8.DecodeRuneInString(t)
		to, _ := m.findTarget(id, r, n)
		m.jump(to, columnFree)
	}
}

// do runs an editor.normal action. Operators, VISUAL, the register, undo and search have no
// effect yet.
func (m *Model) do(id string) {
	n := m.count
	m.count = 0
	if mv, ok := motions[id]; ok {
		m.jump(mv.to(m, n), mv.column)
		return
	}
	switch id {
	case "find_char", "find_char_back", "till_char", "till_char_back":
		m.find, m.count = id, n
	case "insert":
		m.enterInsert(m.cur.Col)
	case "append":
		m.enterInsert(min(m.cur.Col+1, m.buf.lineLen(m.cur.Line)))
	case "insert_line_start":
		m.enterInsert(m.firstNonBlank(m.cur.Line))
	case "append_line_end":
		m.enterInsert(m.buf.lineLen(m.cur.Line))
	case "normal":
		m.mode, m.hasSel = ModeNormal, false
	}
}

func (m *Model) enterInsert(col int) {
	m.cur.Col = col
	m.mode = ModeInsert
	m.hasSel, m.wantSet, m.canMerge = false, false, false
}

// leaveInsert goes from INSERT to NORMAL, one column left.
func (m *Model) leaveInsert() {
	m.mode = ModeNormal
	m.cur.Col = max(m.cur.Col-1, 0)
	m.hasSel, m.wantSet, m.canMerge = false, false, false
}

// afterLast puts the cursor after the character when it rests on the last one of its line, so
// that text given in a command mode can be appended to the line.
func (m *Model) afterLast() {
	n := m.buf.lineLen(m.cur.Line)
	if !m.hasSel && n > 0 && m.cur.Col == n-1 {
		m.cur.Col = n
	}
}

// commandPaste inserts s and stays in the command mode.
func (m *Model) commandPaste(s string) {
	*m = m.DropPending()
	if s == "" {
		return
	}
	m.afterLast()
	m.insert(s, false)
	m.cur = m.rest(m.cur)
}
