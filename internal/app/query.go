package app

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/sqlfile"
	"github.com/allanmedeiros71/vanitas/internal/ui/completion"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/fileprompt"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/help"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// Action ids of the query tab (editor.insert, leader and global scopes).
const (
	actNewQueryTab = "new_query_tab"
	actRunBuffer   = "run_buffer"
	actCancelQuery = "cancel_query"
	actHistory     = "history"
	actQuickSearch = "quick_search"
	actMaximize    = "maximize"
	actRun         = "run"
	actRunAll      = "run_all"
	actCancel      = "cancel"

	queryPrefix  = "query "
	resultPrefix = "result_"
)

// editorAppActions are the editor.insert actions the app handles; the editor keeps the rest.
var editorAppActions = []string{actRun, actRunAll, actCancel, actHistory, actQuickSearch, actMaximize}

// modal is an overlay component that owns the keyboard while open.
type modal interface {
	Update(msg tea.Msg) (modal, tea.Cmd)
	View(width, height int) string // the whole body area, the box centred in it
	Scope() keymap.Scope           // its footer: the Footer-flagged bindings of this scope
}

// openModal shows md over the body; it owns the keyboard until closeModal.
func (m Model) openModal(md modal) Model {
	m.modal, m.modalFocus, m.overlay = md, m.focus, overlayModal
	return m
}

// closeModal closes the modal and restores the focus it was opened from.
func (m Model) closeModal() Model {
	if m.overlay == overlayModal {
		m.overlay, m.modal, m.focus = overlayNone, nil, m.modalFocus
	}
	return m
}

func (m Model) modalUpdate(msg tea.Msg) (Model, tea.Cmd) {
	var cmd tea.Cmd
	m.modal, cmd = m.modal.Update(msg)
	return m, cmd
}

// onPaste gives a paste to the modal, the connection form or the focused editor; elsewhere it is
// dropped.
func (m Model) onPaste(msg tea.PasteMsg) (Model, tea.Cmd) {
	switch {
	case m.overlay == overlayModal:
		return m.modalUpdate(msg)
	case m.formOpen:
		var cmd tea.Cmd
		m.form, cmd = m.form.Update(msg)
		return m, cmd
	case m.focus == panelEditor && m.overlay == overlayNone && !m.pickerOpen:
		if _, i, ok := m.activeQuery(); ok {
			return m.closeCompletion().updateEditor(i, msg)
		}
	}
	return m, nil
}

// queryHandler is the key handler of a query action.
func queryHandler(id string) handler {
	return func(m Model) (Model, tea.Cmd) { return m.queryAction(id) }
}

// activeQuery returns the active tab when it is a query tab.
func (m Model) activeQuery() (querytab.Model, int, bool) {
	if len(m.tabs) == 0 || !m.tabs[m.activeTab].query {
		return querytab.Model{}, 0, false
	}
	return m.tabs[m.activeTab].q, m.activeTab, true
}

func (m Model) activeQueryOK() bool {
	_, _, ok := m.activeQuery()
	return ok
}

// withActiveQuery replaces the active query tab.
func (m Model) withActiveQuery(q querytab.Model) Model {
	if _, i, ok := m.activeQuery(); ok {
		tabs := slices.Clone(m.tabs)
		tabs[i].q = q
		m.tabs = tabs
	}
	return m
}

// nextQueryTitle is "query N" with N the lowest positive number no open query tab uses; the tab of
// a file uses none, whatever its name.
func (m Model) nextQueryTitle() string {
	used := map[int]bool{}
	for _, t := range m.tabs {
		if t.query && t.q.File() == "" {
			if n, err := strconv.Atoi(strings.TrimPrefix(t.q.Title(), queryPrefix)); err == nil {
				used[n] = true
			}
		}
	}
	n := 1
	for used[n] {
		n++
	}
	return queryPrefix + strconv.Itoa(n)
}

// newQueryTab opens an empty query tab with the editor focused.
func (m Model) newQueryTab() Model { return m.openQueryTab("", "") }

// openQueryTab opens a query tab holding text, its cursor at the end, whose session opens in
// database ("" = the connected one, D-56), with the editor focused. with changes the tab before it
// is built (a file sets its title, path and cursor).
func (m Model) openQueryTab(database, text string, with ...func(*querytab.Config)) Model {
	if m.session.conn == nil {
		m.status, m.statusKind = "not connected", statusInfo
		return m
	}
	cfg := querytab.Config{
		Title:    m.nextQueryTitle(),
		Conn:     m.session.conn,
		Database: database,
		Grid:     grid.Options{MaxColumnWidth: m.opts.Settings.MaxColumnWidth, Zebra: m.opts.Settings.Zebra},
		Styles:   m.st,
		Registry: m.registry(),
		Text:     text,
		Cursor:   editor.Pos{Col: len(text)}, // clamped to the end of the text

		Vim:         m.opts.Settings.VimMode,
		StartNormal: text != "",
		Register:    m.register,
	}
	if d, ok := db.Lookup(m.driver); ok {
		cfg.Dialect = d.Dialect()
	}
	for _, change := range with {
		change(&cfg)
	}
	m.nextTabID++
	cfg.ID = m.nextTabID
	m.tabs = append(slices.Clone(m.tabs), workTab{query: true, q: querytab.New(cfg)})
	m.activeTab = len(m.tabs) - 1
	m.focus = panelEditor
	m.status, m.statusKind = "", statusInfo
	return m
}

// queryAction runs an action of the query tab from a global or leader key. Search comes with a
// later task.
func (m Model) queryAction(id string) (Model, tea.Cmd) {
	switch id {
	case actNewQueryTab:
		return m.newQueryTab(), nil
	case actMaximize:
		return m.maximizePanel(), nil
	case actHistory:
		return m.historyAction()
	case actQuickSearch:
		return m.quickSearchAction(), nil
	case actFormat:
		return m.formatSQL(), nil
	case actOpenFile:
		return m.openFilePrompt(), nil
	case actSaveFile:
		return m.saveFilePrompt(), nil
	case actExternalEditor:
		return m.startExternalEditor()
	case actCancelQuery:
		if q, _, ok := m.activeQuery(); ok {
			q, cmd := q.Cancel()
			return m.withActiveQuery(q), cmd
		}
		m.status, m.statusKind = "no query tab", statusInfo
	case actRunBuffer:
		if q, _, ok := m.activeQuery(); ok {
			m.status, m.statusKind = "", statusInfo
			q, cmd := q.RunAll()
			return m.withActiveQuery(q), cmd
		}
		m.status, m.statusKind = "no query tab", statusInfo
	}
	return m, nil
}

// editorAction runs an editor.insert action the app owns.
func (m Model) editorAction(id string) (Model, tea.Cmd) {
	q, _, ok := m.activeQuery()
	if !ok {
		return m, nil
	}
	switch id {
	case actMaximize:
		return m.withActiveQuery(q.ToggleMaximize(querytab.PaneEditor)), nil
	case actRun:
		m.status, m.statusKind = "", statusInfo
		q, cmd := q.Run()
		return m.withActiveQuery(q), cmd
	case actRunAll:
		m.status, m.statusKind = "", statusInfo
		q, cmd := q.RunAll()
		return m.withActiveQuery(q), cmd
	case actCancel:
		q, cmd := q.Cancel()
		return m.withActiveQuery(q), cmd
	case actHistory:
		return m.historyAction()
	case actQuickSearch:
		return m.quickSearchAction(), nil
	}
	return m, nil
}

// onQueryMsg routes a message to the query tab it names; an unknown tab (closed meanwhile) drops it.
func (m Model) onQueryMsg(msg querytab.Msg) (Model, tea.Cmd) {
	i := slices.IndexFunc(m.tabs, func(t workTab) bool { return t.query && t.q.ID() == msg.TabID() })
	if i < 0 {
		return m, nil
	}
	tabs := slices.Clone(m.tabs)
	var cmd tea.Cmd
	tabs[i].q, cmd = tabs[i].q.Update(msg)
	m.tabs = tabs
	return m, cmd
}

// onQueryStatus shows a short message of a query tab in the status bar.
func (m Model) onQueryStatus(msg querytab.StatusMsg) Model {
	m.status, m.statusKind = msg.Text, statusInfo
	if msg.Error {
		m.statusKind = statusError
	}
	return m
}

// QueryRunning reports whether the active query tab is running a statement (read-only view for
// tests).
func (m Model) QueryRunning() bool {
	q, _, ok := m.activeQuery()
	return ok && q.Running()
}

// QueryLoading reports whether the active query tab is reading a batch of rows (read-only view for
// tests).
func (m Model) QueryLoading() bool {
	q, _, ok := m.activeQuery()
	return ok && q.Loading()
}

// resultsKey gives a key of the results pane of a query tab to its grid when it takes it, else to
// the tabs scope and global.
func (m Model) resultsKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	q, i, _ := m.activeQuery()
	if q.ResultsCaptures(msg) {
		tabs := slices.Clone(m.tabs)
		var cmd tea.Cmd
		tabs[i].q, cmd = q.ResultsUpdate(msg)
		m.tabs = tabs
		return m, cmd
	}
	if id, ok := m.registry().Match(keymap.ScopeQuery, msg.String()); ok {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, resultPrefix)); err == nil && q.HasResult(n) {
			return m.withActiveQuery(q.SelectResult(n)), nil
		}
	}
	next, cmd := m.dispatch(msg, []keymap.Scope{keymap.ScopeTabs, keymap.ScopeGlobal}, tabHandlers)
	return next.(Model), cmd
}

// maximizePanel toggles the maximize of the focused pane; with the explorer focused it maximizes
// the editor and focuses it.
func (m Model) maximizePanel() Model {
	q, _, ok := m.activeQuery()
	if !ok {
		m.status, m.statusKind = "no query tab", statusInfo
		return m
	}
	switch m.focus {
	case panelExplorer:
		if q.Maximized() != querytab.PaneEditor {
			q = q.ToggleMaximize(querytab.PaneEditor)
		}
		m.focus = panelEditor
	case panelEditor:
		q = q.ToggleMaximize(querytab.PaneEditor)
	default:
		q = q.ToggleMaximize(querytab.PaneResults)
	}
	return m.withActiveQuery(q)
}

// focusPanel focuses p; a pane hidden by the maximize of the other one clears the maximize.
func (m Model) focusPanel(p panel) Model {
	if q, _, ok := m.activeQuery(); ok {
		if mx := q.Maximized(); (p == panelEditor && mx == querytab.PaneResults) || (p == panelResults && mx == querytab.PaneEditor) {
			m = m.withActiveQuery(q.ToggleMaximize(mx))
		}
	}
	m.focus = p
	return m
}

// editorKey routes a key with the editor of the active query tab focused: the keys of the shown
// completion popup, then the key a pending vim command waits for, then the app's editor actions,
// then the editor's own keys (text included), then the global keys. Whatever leaves the editor
// drops what is pending in it and closes the completion.
func (m Model) editorKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.popupShown() {
		if next, ok := m.completionKey(k); ok {
			return next, nil
		}
	}
	q, i, _ := m.activeQuery()
	ed := q.Editor()
	if ed.AwaitsKey() && ed.Captures(k) {
		return m.editorInput(i, k)
	}
	if h, ok := m.editorAppKey(ed.Mode(), k); ok {
		return h(m.closeCompletion().dropPending())
	}
	if ed.Captures(k) {
		return m.editorInput(i, k)
	}
	next, cmd := m.closeCompletion().dropPending().dispatch(k, []keymap.Scope{keymap.ScopeGlobal}, globalHandlers)
	return next.(Model), cmd
}

// commandMode reports whether keys are vim commands (NORMAL, VISUAL, V-LINE) in mode.
func commandMode(mode editor.Mode) bool {
	return mode != editor.ModePlain && mode != editor.ModeInsert
}

// editorAppKey is what the app does with k in the editor in mode; false when k is not its own.
func (m Model) editorAppKey(mode editor.Mode, k tea.KeyPressMsg) (handler, bool) {
	scope := keymap.ScopeEditorInsert
	if commandMode(mode) {
		scope = keymap.ScopeEditorNormal
	}
	id, ok := m.registry().Match(scope, k.String())
	switch {
	case !ok:
		return nil, false
	case slices.Contains(editorAppActions, id):
		return func(m Model) (Model, tea.Cmd) { return m.editorAction(id) }, true
	case !commandMode(mode):
		return nil, false
	}
	switch id {
	case actPrevTab, actNextTab:
		return tabHandlers[id], true
	case actLeader, actHelp, actNextPanel, actPrevPanel:
		return globalHandlers[id], true
	}
	return nil, false
}

// dropPending forgets the unfinished vim command of the active query tab; its mode and selection
// stay.
func (m Model) dropPending() Model {
	if q, _, ok := m.activeQuery(); ok {
		m = m.withActiveQuery(q.WithEditor(q.Editor().DropPending()))
	}
	return m
}

// onToolMsg handles the messages of the query editor and its tools; false when msg is not one.
func (m Model) onToolMsg(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case editor.YankMsg:
		return m, m.copyCmd(grid.CopyMsg{Text: msg.Text, What: yankedWhat(msg.Lines)}), true
	case editor.StatusMsg:
		m.status, m.statusKind = msg.Text, statusInfo
		return m, nil, true
	case completion.LoadedMsg:
		m, cmd := m.onCompletionLoaded(msg)
		return m, cmd, true
	case fileprompt.CancelledMsg:
		return m.closeModal(), nil, true
	case fileprompt.SubmittedMsg:
		if fp, ok := m.modal.(filePromptModal); ok && fp.save {
			m, cmd := m.closeModal().startSaveFile(msg.Path)
			return m, cmd, true
		}
		m, cmd := m.closeModal().startOpenFile(msg.Path)
		return m, cmd, true
	case fileOpenedMsg:
		m, cmd := m.onFileOpened(msg)
		return m, cmd, true
	case fileSavedMsg:
		m, cmd := m.onFileSaved(msg)
		return m, cmd, true
	case ExternalEditorMsg:
		return m, tea.ExecProcess(msg.Cmd, msg.Done), true
	case externalFailedMsg:
		m.externalOpen = false
		m.status, m.statusKind = "external editor failed: "+sqlfile.Reason(msg.err), statusError
		return m, nil, true
	case externalDoneMsg:
		m, cmd := m.onExternalDone(msg)
		return m, cmd, true
	}
	return m, nil, false
}

// yankedWhat names a yank of lines whole lines (0: part of a line) for the status line.
func yankedWhat(lines int) string {
	switch lines {
	case 0:
		return "text"
	case 1:
		return "1 line"
	}
	return strconv.Itoa(lines) + " lines"
}

// HelpLines returns the lines of the open help (read-only view for tests); nil when it is closed.
func (m Model) HelpLines() []string {
	if m.overlay != overlayHelp {
		return nil
	}
	return m.helpModal.Lines()
}

// updateEditor gives msg (a key or a paste) to the editor of the query tab at index i.
func (m Model) updateEditor(i int, msg tea.Msg) (Model, tea.Cmd) {
	tabs := slices.Clone(m.tabs)
	ed, cmd := tabs[i].q.Editor().Update(msg)
	tabs[i].q = tabs[i].q.WithEditor(ed)
	m.tabs = tabs
	return m, cmd
}

// firstKey is the first key of an action as a footer entry; empty when the action is unknown.
func firstKey(reg *keymap.Registry, scope keymap.Scope, id string) (key.Binding, bool) {
	for _, a := range reg.Actions(scope) {
		if a.ID == id && len(a.Keys) > 0 {
			return key.NewBinding(key.WithHelp(keymap.DisplayKey(a.Keys[0]), a.Desc)), true
		}
	}
	return key.Binding{}, false
}

// footerOf lists the first key of each (scope, action) pair that exists.
func footerOf(reg *keymap.Registry, items ...[2]string) []key.Binding {
	var out []key.Binding
	for _, it := range items {
		if b, ok := firstKey(reg, keymap.Scope(it[0]), it[1]); ok {
			out = append(out, b)
		}
	}
	return out
}

// editorFooter is the footer of a focused editor. Where text is typed it has no help entry: `?`
// types a question mark.
func (m Model) editorFooter() []key.Binding {
	in, g := string(keymap.ScopeEditorInsert), string(keymap.ScopeGlobal)
	if m.popupShown() {
		c := string(keymap.ScopeCompletion)
		return footerOf(m.registry(),
			[2]string{c, actAccept}, [2]string{c, actNextItem}, [2]string{c, actPrevItem}, [2]string{c, actClosePopup})
	}
	if q, _, ok := m.activeQuery(); ok && commandMode(q.Editor().Mode()) {
		n := string(keymap.ScopeEditorNormal)
		return footerOf(m.registry(),
			[2]string{n, actRun}, [2]string{n, "insert"}, [2]string{n, "search"}, [2]string{n, actRunAll},
			[2]string{n, actCancel}, [2]string{n, actLeader}, [2]string{n, actHelp}, [2]string{g, actFocusGrid})
	}
	return footerOf(m.registry(),
		[2]string{in, actRun}, [2]string{in, actRunAll}, [2]string{in, actCancel},
		[2]string{in, actHistory}, [2]string{in, actQuickSearch}, [2]string{g, actFocusGrid})
}

// resultsFooter is the footer of the results of a query tab.
func (m Model) resultsFooter() []key.Binding {
	g, gr := string(keymap.ScopeGlobal), string(keymap.ScopeGrid)
	reg := m.registry()
	var out []key.Binding
	pair := func(scope keymap.Scope, a, b, sep, desc string) {
		ka, _ := keyOf(reg, scope, a)
		kb, _ := keyOf(reg, scope, b)
		if ka != "" && kb != "" {
			out = append(out, key.NewBinding(key.WithHelp(ka+sep+kb, desc)))
		}
	}
	pair(keymap.ScopeGrid, actSortAsc, actSortDesc, "/", "sort")
	out = append(out, footerOf(reg, [2]string{gr, actCellView}, [2]string{gr, actCopy})...)
	pair(keymap.ScopeQuery, resultPrefix+"1", resultPrefix+"9", "-", "results")
	return append(out, footerOf(reg, [2]string{g, actFocusEditor}, [2]string{g, actHelp})...)
}

// queryHelp is the help sections of a query tab.
func (m Model) queryHelp(reg *keymap.Registry) []help.Section {
	editors := []help.Section{{Title: "Editor", Bindings: toBindings(reg.Bindings(keymap.ScopeEditorInsert))}}
	if m.opts.Settings.VimMode {
		editors = []help.Section{
			{Title: "Normal", Bindings: toBindings(reg.Bindings(keymap.ScopeEditorNormal))},
			{Title: "Insert", Bindings: editors[0].Bindings},
		}
	}
	editors = append(editors, help.Section{Title: "Completion", Bindings: toBindings(reg.Bindings(keymap.ScopeCompletion))})
	return append(editors, []help.Section{
		{Title: "Query", Bindings: toBindings(reg.Bindings(keymap.ScopeQuery))},
		{Title: "Results", Bindings: toBindings(reg.Bindings(keymap.ScopeGrid))},
		{Title: "Tabs", Bindings: toBindings(reg.Bindings(keymap.ScopeTabs))},
		{Title: "Global", Bindings: toBindings(reg.Bindings(keymap.ScopeGlobal))},
	}...)
}

// EditorText returns the text of the active query tab's editor (read-only view for tests).
func (m Model) EditorText() (string, bool) {
	q, _, ok := m.activeQuery()
	if !ok {
		return "", false
	}
	return q.Editor().Text(), true
}

// EditorCursor returns the 1-based line and column of the active query tab's editor cursor
// (read-only view for tests).
func (m Model) EditorCursor() (line, col int, ok bool) {
	q, _, ok := m.activeQuery()
	if !ok {
		return 0, 0, false
	}
	p := q.Editor().Cursor()
	return p.Line + 1, p.Col + 1, true
}
