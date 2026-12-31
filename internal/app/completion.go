package app

import (
	"slices"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
	"github.com/allanmedeiros71/vanitas/internal/ui/completion"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

// Action ids of the completion scope.
const (
	actAccept     = "accept"
	actNextItem   = "next"
	actPrevItem   = "prev"
	actClosePopup = "close"
)

// completionState is the completion of the open connection; its zero value is "not connected".
type completionState struct {
	src *completion.Source

	popup completion.Popup
	// active means a word is being completed, even while nothing is drawn for it yet. The fields
	// below say which: the popup is stale once the tab, the text or the cursor differ.
	active bool
	tab    int
	ver    uint64
	cur    editor.Pos
	from   editor.Pos // start of the prefix
	start  int        // the same as a byte offset
}

// routeCompletion keeps the completion source in step with the explorer of the current
// connection: it forgets what the explorer is about to reload. It must run before the explorer's
// Update.
func (m Model) routeCompletion(msg any) {
	if loaded, ok := msg.(explorer.LoadedMsg); ok {
		if ref, ok := loaded.Reloaded(); ok {
			m.completion.src.Forget(ref)
		}
	}
}

// onCompletionLoaded stores a background load of the current connection and lists again when it
// added something; a load of an earlier connection is dropped.
func (m Model) onCompletionLoaded(msg completion.LoadedMsg) (Model, tea.Cmd) {
	if m.session.conn == nil || msg.Gen != m.explorerGen || !m.completion.src.Apply(msg) {
		return m, nil
	}
	return m.refreshCompletion()
}

// closeCompletion forgets the word being completed; the loaded metadata stays.
func (m Model) closeCompletion() Model {
	m.completion = completionState{src: m.completion.src}
	return m
}

// completionCurrent reports whether the word being completed is still the one at the cursor of
// the active query tab.
func (m Model) completionCurrent() bool {
	q, _, ok := m.activeQuery()
	if !ok || !m.completion.active || q.ID() != m.completion.tab {
		return false
	}
	ed := q.Editor()
	return ed.Version() == m.completion.ver && ed.Cursor() == m.completion.cur
}

// popupShown reports whether the popup is on the screen and takes its keys.
func (m Model) popupShown() bool {
	return m.completion.popup.Visible() && m.completionCurrent() && m.focus == panelEditor &&
		m.overlay == overlayNone && !m.pickerOpen && !m.formOpen
}

// completionKey runs a key of the shown popup; false when k is not one.
func (m Model) completionKey(k tea.KeyPressMsg) (Model, bool) {
	id, ok := m.registry().Match(keymap.ScopeCompletion, k.String())
	if !ok {
		return m, false
	}
	switch id {
	case actNextItem:
		m.completion.popup = m.completion.popup.Next()
	case actPrevItem:
		m.completion.popup = m.completion.popup.Prev()
	case actClosePopup:
		m = m.closeCompletion()
	case actAccept:
		m = m.acceptCompletion()
	default:
		return m, false
	}
	return m, true
}

// acceptCompletion replaces the prefix with the selected item.
func (m Model) acceptCompletion() Model {
	q, _, _ := m.activeQuery()
	if it, ok := m.completion.popup.Selected(); ok {
		m = m.withActiveQuery(q.WithEditor(q.Editor().ReplaceRange(m.completion.from, m.completion.cur, it.Insert, false)))
	}
	return m.closeCompletion()
}

// editorInput gives a key to the editor of the query tab at index i and then opens, follows or
// closes the completion.
func (m Model) editorInput(i int, k tea.KeyPressMsg) (Model, tea.Cmd) {
	ed := m.tabs[i].q.Editor()
	mode, ver := ed.Mode(), ed.Version()
	m, cmd := m.updateEditor(i, k)
	ed = m.tabs[i].q.Editor()
	if commandMode(mode) || commandMode(ed.Mode()) || k.Code == tea.KeyEnter {
		return m.closeCompletion(), cmd
	}
	if m.completion.active && m.completion.tab == m.tabs[i].q.ID() {
		if c, d, ok := m.completionAt(ed); ok && c.Start == m.completion.start {
			m, load := m.suggest(i, c, d)
			return m, tea.Batch(cmd, load)
		}
	}
	m = m.closeCompletion()
	if ed.Version() == ver || !typesName(k) {
		return m, cmd
	}
	c, d, ok := m.completionAt(ed)
	if !ok || (len(c.Qualifier) == 0 && utf8.RuneCountInString(c.Prefix) < 2) {
		return m, cmd
	}
	m, load := m.suggest(i, c, d)
	return m, tea.Batch(cmd, load)
}

// typesName reports whether k types one character of a name, or the "." of a qualified one.
func typesName(k tea.KeyPressMsg) bool {
	if k.Mod&(tea.ModCtrl|tea.ModAlt) != 0 || utf8.RuneCountInString(k.Text) != 1 {
		return false
	}
	r, _ := utf8.DecodeRuneInString(k.Text)
	return r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// completionAt reads what can be completed at the cursor, in the dialect of the connection.
func (m Model) completionAt(ed editor.Model) (sqlcomplete.Context, dialect.Dialect, bool) {
	drv, ok := db.Lookup(m.driver)
	if !ok || m.completion.src == nil || drv.Dialect() == nil {
		return sqlcomplete.Context{}, nil, false
	}
	d := drv.Dialect()
	c, ok := sqlcomplete.At(ed.Text(), d.Name(), ed.CursorOffset())
	return c, d, ok
}

// suggest fills the popup for c, read at the cursor of the query tab at index i, and starts the
// loads of what is missing.
func (m Model) suggest(i int, c sqlcomplete.Context, d dialect.Dialect) (Model, tea.Cmd) {
	q := m.tabs[i].q
	// a tab on another database knows nothing of its objects (D-66)
	var cat sqlcomplete.Catalog
	var load tea.Cmd
	if database := q.Database(); database == "" || database == m.explorer.Database() {
		cat = m.completion.src.Merge(m.explorer.Catalog())
		load = m.completion.src.Load(m.explorer.Database(), sqlcomplete.Missing(c, cat))
	}
	items := sqlcomplete.Suggest(c, cat, d)
	if len(items) == 0 && !m.completion.src.Loading() {
		return m.closeCompletion(), load
	}
	cur := q.Editor().Cursor()
	m.completion = completionState{
		src:    m.completion.src,
		popup:  m.completion.popup.Refresh(items),
		active: true,
		tab:    q.ID(),
		ver:    q.Editor().Version(),
		cur:    cur,
		from:   editor.Pos{Line: cur.Line, Col: cur.Col - utf8.RuneCountInString(c.Prefix)},
		start:  c.Start,
	}
	return m, load
}

// refreshCompletion lists again after metadata arrived, when the cursor has not moved.
func (m Model) refreshCompletion() (Model, tea.Cmd) {
	if !m.completionCurrent() {
		return m, nil
	}
	q, i, _ := m.activeQuery()
	c, d, ok := m.completionAt(q.Editor())
	if !ok {
		return m.closeCompletion(), nil
	}
	return m.suggest(i, c, d)
}

// Completion returns the items of the shown popup and the selected one; ok is false when no popup
// is shown (read-only view for tests).
func (m Model) Completion() (items []sqlcomplete.Item, selected int, ok bool) {
	if !m.popupShown() {
		return nil, 0, false
	}
	items = m.completion.popup.Items()
	it, _ := m.completion.popup.Selected()
	return items, slices.Index(items, it), true
}

// CompletionLoading reports whether a metadata load of the completion has not returned yet
// (read-only view for tests).
func (m Model) CompletionLoading() bool {
	return m.completion.src != nil && m.completion.src.Loading()
}
