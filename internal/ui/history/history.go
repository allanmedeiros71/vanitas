// Package history holds the query history modal: it lists the statements run on a connection,
// newest first, and lets the user filter, insert, copy and delete them (S-17).
package history

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/fuzzy"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the history scope, as registered in internal/keymap, and of the prompt scope the
// filter line reuses.
const (
	actUp        = "up"
	actDown      = "down"
	actFilter    = "filter"
	actInsert    = "insert"
	actCopy      = "copy"
	actDelete    = "delete"
	actDeleteAll = "delete_all"
	actClose     = "close"
	actSubmit    = "submit"
	actCancel    = "cancel"

	maxBoxWidth = 100
	timeLayout  = "2006-01-02 15:04"

	textEmpty    = "No history yet"
	textOff      = "History recording is off (settings: history)"
	textNoMatch  = "No matching queries"
	filterPrefix = "Filter: "
	okMark       = "✓"
	failMark     = "✗"
)

// Entry is one recorded statement.
type Entry struct {
	ID        int64
	Text      string
	StartedAt time.Time
	Duration  time.Duration
	OK        bool
}

// Config is what the modal needs.
type Config struct {
	Connection   string  // shown in the title
	Entries      []Entry // newest first
	RecordingOff bool
	Styles       theme.Styles
	Registry     *keymap.Registry
}

// Messages the modal emits.
type (
	// InsertMsg asks to insert Text into the editor.
	InsertMsg struct{ Text string }
	// CopyMsg asks to copy Text to the clipboard.
	CopyMsg struct{ Text string }
	// DeleteMsg says the entry was removed from the list; the store must forget it too.
	DeleteMsg struct{ ID int64 }
	// DeleteAllMsg asks to delete every entry of the connection.
	DeleteAllMsg struct{}
	// ClosedMsg asks to close the modal.
	ClosedMsg struct{}
)

// viewport is shared by the copies of the model: View learns the window height, and the scroll
// offset must survive from one frame to the next.
type viewport struct{ top int }

// Model is the history modal.
type Model struct {
	cfg       Config
	entries   []Entry
	filter    []rune
	filtering bool
	cursor    int // index in the visible entries
	vp        *viewport
}

// New builds the modal over cfg.Entries.
func New(cfg Config) Model {
	if cfg.Registry == nil {
		cfg.Registry = keymap.Defaults()
	}
	return Model{cfg: cfg, entries: slices.Clone(cfg.Entries), vp: &viewport{}}
}

// oneLine is the statement on one line: whitespace collapsed, control characters escaped.
func oneLine(s string) string { return safe.Text(strings.Join(strings.Fields(s), " ")) }

// durationText is "<ms> ms" under one second, else seconds with one decimal.
func durationText(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func mark(ok bool) string {
	if ok {
		return okMark
	}
	return failMark
}

func prefix(e Entry) string {
	return e.StartedAt.Local().Format(timeLayout) + "  " + durationText(e.Duration) + "  "
}

// visible is the entries that match the filter, in the order they were given.
func (m Model) visible() []Entry {
	if len(m.filter) == 0 {
		return m.entries
	}
	var out []Entry
	for _, e := range m.entries {
		if _, ok := fuzzy.Match(oneLine(e.Text), m.filter); ok {
			out = append(out, e)
		}
	}
	return out
}

// Lines returns the entry lines as shown (plain, not cut to the box width).
func (m Model) Lines() []string {
	vis := m.visible()
	out := make([]string, len(vis))
	for i, e := range vis {
		out[i] = prefix(e) + mark(e.OK) + "  " + oneLine(e.Text)
	}
	return out
}

// Notices returns the empty-state lines shown instead of entries (plain).
func (m Model) Notices() []string {
	switch {
	case len(m.visible()) > 0:
		return nil
	case len(m.entries) > 0:
		return []string{textNoMatch}
	case m.cfg.RecordingOff:
		return []string{textEmpty, textOff}
	}
	return []string{textEmpty}
}

// Remove drops the entry with id from the list.
func (m Model) Remove(id int64) Model {
	m.entries = slices.DeleteFunc(slices.Clone(m.entries), func(e Entry) bool { return e.ID == id })
	return m.clamp()
}

// Clear drops every entry.
func (m Model) Clear() Model {
	m.entries = nil
	return m.clamp()
}

func (m Model) clamp() Model {
	m.cursor = max(0, min(m.cursor, len(m.visible())-1))
	return m
}

func (m Model) setFilter(text []rune) Model {
	m.filter = text
	m.cursor = 0
	m.vp.top = 0
	return m
}

// Update handles a key or, while typing the filter, a paste.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		if m.filtering {
			return m.setFilter(append(slices.Clone(m.filter), []rune(oneLine(msg.Content))...)), nil
		}
	case tea.KeyPressMsg:
		if m.filtering {
			return m.filterKey(msg), nil
		}
		return m.key(msg)
	}
	return m, nil
}

func (m Model) filterKey(k tea.KeyPressMsg) Model {
	s := k.String()
	if id, ok := m.cfg.Registry.Match(keymap.ScopePrompt, s); ok {
		switch id {
		case actSubmit:
			m.filtering = false
			return m
		case actCancel:
			m.filtering = false
			return m.setFilter(nil)
		}
	}
	switch {
	case s == "backspace":
		if n := len(m.filter); n > 0 {
			return m.setFilter(slices.Clone(m.filter[:n-1]))
		}
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0:
		return m.setFilter(append(slices.Clone(m.filter), []rune(k.Text)...))
	}
	return m
}

func emit(msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }

func (m Model) key(k tea.KeyPressMsg) (Model, tea.Cmd) {
	id, ok := m.cfg.Registry.Match(keymap.ScopeHistory, k.String())
	if !ok {
		return m, nil
	}
	vis := m.visible()
	var cur *Entry
	if m.cursor < len(vis) {
		cur = &vis[m.cursor]
	}
	switch id {
	case actUp:
		m.cursor = max(0, m.cursor-1)
	case actDown:
		m.cursor = max(0, min(m.cursor+1, len(vis)-1))
	case actFilter:
		m.filtering = true
	case actClose:
		return m, emit(ClosedMsg{})
	case actDeleteAll:
		return m, emit(DeleteAllMsg{})
	case actInsert:
		if cur != nil {
			return m, emit(InsertMsg{Text: cur.Text})
		}
	case actCopy:
		if cur != nil {
			return m, emit(CopyMsg{Text: cur.Text})
		}
	case actDelete:
		if cur != nil {
			return m.Remove(cur.ID), emit(DeleteMsg{ID: cur.ID})
		}
	}
	return m, nil
}

// View draws the modal centred in a width x height area.
func (m Model) View(width, height int) string {
	if width < 12 || height < 6 {
		return ""
	}
	boxW := min(maxBoxWidth, width-4)
	inner := boxW - 4 // border and padding
	st := m.cfg.Styles
	head := []string{st.ModalTitle.Render(ansi.Truncate("History — "+safe.Text(m.cfg.Connection), inner, "…"))}
	if m.filtering || len(m.filter) > 0 {
		head = append(head, ansi.Truncate(filterPrefix+string(m.filter), inner, "…"))
	}
	rows := max(1, height-2-2-len(head)) // box height limit, borders, head
	body := m.body(inner, rows)
	box := st.Modal.Padding(0, 1).Width(boxW).Render(strings.Join(append(head, body...), "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

// body is the window of entry lines, or the empty-state lines.
func (m Model) body(inner, rows int) []string {
	st := m.cfg.Styles
	vis := m.visible()
	if len(vis) == 0 {
		notes := m.Notices()
		out := make([]string, len(notes))
		for i, n := range notes {
			out[i] = n
			if n == textOff {
				out[i] = st.Muted.Render(n)
			}
		}
		return out
	}
	cur := max(0, min(m.cursor, len(vis)-1))
	top := m.vp.top
	if cur < top {
		top = cur
	}
	if cur >= top+rows {
		top = cur - rows + 1
	}
	m.vp.top = top
	end := min(len(vis), top+rows)
	out := make([]string, 0, end-top)
	for i := top; i < end; i++ {
		out = append(out, m.line(vis[i], inner, i == cur))
	}
	return out
}

// line renders one entry cut to width; the cursor line is selected.
func (m Model) line(e Entry, width int, selected bool) string {
	st := m.cfg.Styles
	pre := prefix(e)
	rest := ansi.Truncate("  "+oneLine(e.Text), max(0, width-lipgloss.Width(pre)-1), "…")
	markStyle := lipgloss.NewStyle()
	if selected {
		markStyle = st.Selected
	}
	if !e.OK {
		markStyle = st.StatusError
	}
	if !selected {
		return pre + markStyle.Render(mark(e.OK)) + rest
	}
	plain := st.Selected
	used := lipgloss.Width(pre) + 1 + lipgloss.Width(rest)
	pad := strings.Repeat(" ", max(0, width-used))
	return plain.Render(pre) + markStyle.Render(mark(e.OK)) + plain.Render(rest+pad)
}
