// Package grid is the read-only data grid: a page of rows drawn with only the visible rows and
// columns, keyboard navigation, column widths, a client-side find and the cell view modal. It
// does no I/O: it reports what the user asked for (sort, copy) through messages.
package grid

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the grid scope, as registered in internal/keymap.
const (
	actLeft       = "left"
	actRight      = "right"
	actUp         = "up"
	actDown       = "down"
	actNextCol    = "next_column"
	actPrevCol    = "prev_column"
	actFirstCol   = "first_column"
	actLastCol    = "last_column"
	actFirstRow   = "first_row"
	actLastRow    = "last_row"
	actHalfDown   = "half_page_down"
	actHalfUp     = "half_page_up"
	actCellView   = "cell_view"
	actCopy       = "copy"
	actFind       = "find"
	actWider      = "wider"
	actNarrower   = "narrower"
	actSortAsc    = "sort_asc"
	actSortDesc   = "sort_desc"
	actSubmit     = "submit"
	actCancel     = "cancel"
	actClose      = "close"
	defaultMaxCol = 40
	minMaxCol     = 4
	maxColWidth   = 500
	sampleRows    = 200
)

// Options configures a grid.
type Options struct {
	MaxColumnWidth int  // settings max_column_width (4..500)
	Zebra          bool // settings zebra
	CopyRow        bool // y copies the current row as tab-separated text (structure sub-tabs)
	NoSort         bool // K/J do nothing (structure sub-tabs)
}

// SortMsg asks to sort by a column.
type SortMsg struct {
	Column string
	Desc   bool
}

// CopyMsg asks to put Text on the clipboard; What is "cell" or "row".
type CopyMsg struct{ Text, What string }

// Cell is one rendered cell: Text as drawn (truncated), Full untruncated; both through safe.Text.
type Cell struct {
	Text, Full string
	Null       bool
}

// Snapshot is the state of the grid for tests.
type Snapshot struct {
	Columns     []string
	Rows        [][]Cell // the rows shown (after find), every column
	Row, Col    int      // current cell, 0-based
	FirstCol    int      // first visible column
	VisibleRows int      // data rows that fit in the last View height
}

// viewState is what View learns about the window; shared by the copies of a Model because View
// has a value receiver.
type viewState struct {
	rowOff, firstCol, visRows, cvOff int
}

type find struct {
	text   string
	typing bool
}

// Model is the grid.
type Model struct {
	st     theme.Styles
	reg    *keymap.Registry
	opts   Options
	cols   []db.Column
	rows   [][]db.Value
	shown  []int // indexes into rows that match the find
	widths []int
	row    int // index into shown
	col    int
	find   find
	prefix string
	cv     bool
	vw     *viewState
}

// New builds an empty grid; its keys come from the grid scope of reg.
func New(st theme.Styles, reg *keymap.Registry, opts Options) Model {
	if opts.MaxColumnWidth == 0 {
		opts.MaxColumnWidth = defaultMaxCol
	}
	opts.MaxColumnWidth = min(max(opts.MaxColumnWidth, minMaxCol), maxColWidth)
	return Model{st: st, reg: reg, opts: opts, vw: &viewState{}}
}

// SetData replaces columns and rows. Widths are recomputed, the current row goes to 0, the
// current column is kept by name when still present and the find text is cleared.
func (m Model) SetData(cols []db.Column, rows [][]db.Value) Model {
	name := ""
	if m.col < len(m.cols) {
		name = m.cols[m.col].Name
	}
	m.cols, m.rows, m.find, m.cv, m.prefix = cols, rows, find{}, false, ""
	m.col = max(slices.IndexFunc(cols, func(c db.Column) bool { return c.Name == name }), 0)
	m.row = 0
	m.vw.rowOff, m.vw.cvOff = 0, 0
	m.shown = allRows(len(rows))
	m.widths = m.autoWidths()
	return m
}

// AppendRows adds rows after the loaded ones, as a streaming result delivers them. Columns,
// widths, the current cell and the scroll offsets stay; the find text is applied to the new rows.
func (m Model) AppendRows(rows [][]db.Value) Model {
	m.rows = slices.Concat(m.rows, rows)
	if m.find.text == "" {
		m.shown = allRows(len(m.rows))
	} else {
		m.shown = m.matching(m.find.text)
	}
	m.row = min(m.row, max(len(m.shown)-1, 0))
	return m
}

// AtLastRow reports whether the cursor is on the last shown row; false when there is none.
func (m Model) AtLastRow() bool { return len(m.shown) > 0 && m.row == len(m.shown)-1 }

func allRows(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func (m Model) autoWidths() []int {
	w := make([]int, len(m.cols))
	for c, col := range m.cols {
		width := max(lipgloss.Width(safe.Text(col.Name)), 1)
		marker := 0
		for r := 0; r < len(m.rows) && r < sampleRows; r++ {
			v := m.rows[r][c]
			width = max(width, lipgloss.Width(safe.Text(v.Display())))
			if !v.Null && v.Bytes != nil {
				marker = max(marker, lipgloss.Width(v.Display()))
			}
		}
		w[c] = max(min(width, m.opts.MaxColumnWidth), marker)
	}
	return w
}

func rawValue(v db.Value) string {
	switch {
	case v.Null:
		return "NULL"
	case v.Bytes != nil:
		return "0x" + hex.EncodeToString(v.Bytes)
	default:
		return v.Text
	}
}

func (m Model) value(shownRow, col int) db.Value { return m.rows[m.shown[shownRow]][col] }

// Current returns the current cell; ok is false when there is none.
func (m Model) Current() (db.Column, db.Value, bool) {
	if len(m.shown) == 0 || len(m.cols) == 0 {
		return db.Column{}, db.Value{}, false
	}
	return m.cols[m.col], m.value(m.row, m.col), true
}

// CellViewOpen reports whether the cell view modal is open.
func (m Model) CellViewOpen() bool { return m.cv }

// FindStatus returns "<n> of <loaded> rows match" while the find text is not empty.
func (m Model) FindStatus() (string, bool) {
	if m.find.text == "" {
		return "", false
	}
	return fmt.Sprintf("%d of %d rows match", len(m.shown), len(m.rows)), true
}

// Snapshot returns the state of the grid for tests.
func (m Model) Snapshot() Snapshot {
	s := Snapshot{Row: m.row, Col: m.col, FirstCol: m.vw.firstCol, VisibleRows: m.vw.visRows}
	for _, c := range m.cols {
		s.Columns = append(s.Columns, c.Name)
	}
	for r := range m.shown {
		line := make([]Cell, len(m.cols))
		for c := range m.cols {
			line[c] = m.cell(r, c)
		}
		s.Rows = append(s.Rows, line)
	}
	return s
}

func (m Model) cell(shownRow, col int) Cell {
	v := m.value(shownRow, col)
	full := safe.Text(v.Display())
	return Cell{Text: truncate(full, m.widths[col]), Full: full, Null: v.Null}
}

// Captures reports whether the grid takes k: while typing a find or viewing a cell every key,
// otherwise an action key or part of a key sequence.
func (m Model) Captures(k tea.KeyPressMsg) bool {
	switch {
	case m.cv:
		return true
	case m.find.typing:
		return k.Mod&(tea.ModCtrl|tea.ModAlt) == 0
	case m.prefix != "":
		return true
	}
	s := k.String()
	if m.find.text != "" && m.is(keymap.ScopePrompt, s, actCancel) {
		return true
	}
	if _, ok := m.reg.Match(keymap.ScopeGrid, s); ok {
		return true
	}
	return m.reg.IsPrefix(keymap.ScopeGrid, s)
}

func (m Model) is(scope keymap.Scope, s, id string) bool {
	got, ok := m.reg.Match(scope, s)
	return ok && got == id
}

// Update handles key presses.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case m.cv:
		return m.cellViewKey(k)
	case m.find.typing:
		return m.findKey(k), nil
	}
	return m.navKey(k)
}

func (m Model) navKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	s := k.String()
	if m.find.text != "" && m.is(keymap.ScopePrompt, s, actCancel) {
		m.find.typing = false
		return m.setFind(""), nil
	}
	if m.prefix != "" {
		seq := m.prefix + " " + s
		m.prefix = ""
		if id, ok := m.reg.Match(keymap.ScopeGrid, seq); ok {
			return m.act(id)
		}
	}
	if m.reg.IsPrefix(keymap.ScopeGrid, s) {
		m.prefix = s
		return m, nil
	}
	if id, ok := m.reg.Match(keymap.ScopeGrid, s); ok {
		return m.act(id)
	}
	return m, nil
}

func (m Model) act(id string) (Model, tea.Cmd) {
	if id == actFind {
		m.find.typing = true
		return m, nil
	}
	if len(m.cols) == 0 || len(m.shown) == 0 {
		return m, nil
	}
	if m.move(id) {
		return m, nil
	}
	switch id {
	case actCellView:
		m.cv, m.vw.cvOff = true, 0
	case actCopy:
		return m, m.copyCmd()
	case actSortAsc, actSortDesc:
		if m.opts.NoSort {
			return m, nil
		}
		msg := SortMsg{Column: m.cols[m.col].Name, Desc: id == actSortDesc}
		return m, func() tea.Msg { return msg }
	case actWider:
		m.resize(2)
	case actNarrower:
		m.resize(-2)
	}
	return m, nil
}

// move applies a navigation action and reports whether id was one.
func (m *Model) move(id string) bool {
	last, lastCol := len(m.shown)-1, len(m.cols)-1
	switch id {
	case actLeft, actPrevCol:
		m.col = max(m.col-1, 0)
	case actRight, actNextCol:
		m.col = min(m.col+1, lastCol)
	case actUp:
		m.row = max(m.row-1, 0)
	case actDown:
		m.row = min(m.row+1, last)
	case actFirstCol:
		m.col = 0
	case actLastCol:
		m.col = lastCol
	case actFirstRow:
		m.row = 0
	case actLastRow:
		m.row = last
	case actHalfDown:
		m.row = min(m.row+m.vw.visRows/2, last)
	case actHalfUp:
		m.row = max(m.row-m.vw.visRows/2, 0)
	default:
		return false
	}
	return true
}

func (m *Model) resize(delta int) {
	w := slices.Clone(m.widths)
	n := w[m.col] + delta
	switch {
	case delta > 0:
		w[m.col] = min(n, maxColWidth)
	case n >= minMaxCol:
		w[m.col] = n
	}
	m.widths = w
}

func (m Model) copyCmd() tea.Cmd {
	msg := CopyMsg{Text: rawValue(m.value(m.row, m.col)), What: "cell"}
	if m.opts.CopyRow {
		full := make([]string, len(m.cols))
		for c := range m.cols {
			full[c] = m.cell(m.row, c).Full
		}
		msg = CopyMsg{Text: strings.Join(full, "\t"), What: "row"}
	}
	return func() tea.Msg { return msg }
}

func (m Model) findKey(k tea.KeyPressMsg) Model {
	s := k.String()
	switch {
	case m.is(keymap.ScopePrompt, s, actSubmit):
		m.find.typing = false
	case m.is(keymap.ScopePrompt, s, actCancel):
		m.find.typing = false
		return m.setFind("")
	case s == "backspace":
		r := []rune(m.find.text)
		if len(r) > 0 {
			return m.setFind(string(r[:len(r)-1]))
		}
	default:
		if t := keyText(k); t != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			return m.setFind(m.find.text + t)
		}
	}
	return m
}

func keyText(k tea.KeyPressMsg) string {
	if k.Text != "" {
		return k.Text
	}
	if unicode.IsPrint(k.Code) {
		return string(k.Code)
	}
	return ""
}

// setFind sets the find text and recomputes the shown rows; an empty text closes the line.
func (m Model) setFind(text string) Model {
	m.find.text = text
	if text == "" {
		m.shown = allRows(len(m.rows))
	} else {
		m.shown = m.matching(text)
	}
	m.row = min(m.row, max(len(m.shown)-1, 0))
	return m
}

func (m Model) matching(text string) []int {
	needle := []rune(strings.ToLower(text))
	out := []int{}
	for r, row := range m.rows {
		for _, v := range row {
			if subsequence(needle, strings.ToLower(safe.Text(v.Display()))) {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

func subsequence(needle []rune, s string) bool {
	i := 0
	for _, r := range s {
		if i < len(needle) && r == needle[i] {
			i++
		}
	}
	return i == len(needle)
}
