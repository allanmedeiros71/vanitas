package app

import (
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/help"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
)

// Action ids of the table and tabs scopes used by the footer and the key routing.
const (
	actWhere      = "where"
	actNextPage   = "next_page"
	actPrevPage   = "prev_page"
	actCount      = "count"
	actRecords    = "records"
	actIndexes    = "indexes"
	actCellView   = "cell_view"
	actCopy       = "copy"
	actSortAsc    = "sort_asc"
	actSortDesc   = "sort_desc"
	actPrevTab    = "prev_tab"
	actNextTab    = "next_tab"
	actFirstTab   = "first_tab"
	actLastTab    = "last_tab"
	actCloseTab   = "close_tab"
	ellipsis      = "…"
	tabsTitle     = "Table"
	tabBarPadding = 2 // the spaces around a tab title
)

// tabHandlers are the keys of the main area that no tab captured: the tabs scope, then global.
var tabHandlers = func() map[string]handler {
	h := maps.Clone(globalHandlers)
	h[actPrevTab] = func(m Model) (Model, tea.Cmd) { return m.selectTab(m.activeTab - 1), nil }
	h[actNextTab] = func(m Model) (Model, tea.Cmd) { return m.selectTab(m.activeTab + 1), nil }
	h[actFirstTab] = func(m Model) (Model, tea.Cmd) { return m.selectTab(0), nil }
	h[actLastTab] = func(m Model) (Model, tea.Cmd) { return m.selectTab(len(m.tabs) - 1), nil }
	h[actCloseTab] = func(m Model) (Model, tea.Cmd) { return m.closeTab(), nil }
	return h
}()

// workTab is a tab of the main area: a table tab or a query tab.
type workTab struct {
	query bool           // true: a query tab
	table tabletab.Model // set when !query
	q     querytab.Model // set when query
}

// close releases what the tab holds.
func (t workTab) close() {
	if t.query {
		t.q.Close()
		return
	}
	t.table.Close()
}

// hasTab reports whether a table tab is active.
func (m Model) hasTab() bool { return len(m.tabs) > 0 && !m.tabs[m.activeTab].query }

// mainPanel is the panel the editor key reaches: a table tab replaces the editor placeholder, a
// query tab has its own editor.
func (m Model) mainPanel() panel {
	if m.hasTab() {
		return panelResults
	}
	return panelEditor
}

// Tabs returns the titles of the open table tabs and the index of the active one (read-only view
// for tests).
func (m Model) Tabs() (titles []string, active int) { return m.tabTitles(), m.activeTab }

// GridSnapshot returns the grid of the active table tab (read-only view for tests).
func (m Model) GridSnapshot() (grid.Snapshot, bool) {
	if q, _, ok := m.activeQuery(); ok {
		return q.Snapshot()
	}
	if !m.hasTab() {
		return grid.Snapshot{}, false
	}
	return m.tabs[m.activeTab].table.Snapshot(), true
}

// tabTitles names the tabs: a query tab its title; a table tab the object name, qualified by its
// schema when another table tab has the same name.
func (m Model) tabTitles() []string {
	count := map[string]int{}
	for _, t := range m.tabs {
		if !t.query {
			count[t.table.Object().Name]++
		}
	}
	out := make([]string, len(m.tabs))
	for i, t := range m.tabs {
		if t.query {
			out[i] = safe.Text(t.q.Title())
			continue
		}
		o := t.table.Object()
		title := o.Name
		if count[o.Name] > 1 {
			q := o.Schema
			if q == "" {
				q = o.Database
			}
			title = q + "." + o.Name
		}
		out[i] = safe.Text(title)
	}
	return out
}

// onTableMsg routes the messages of the table tabs: opening, their reads, their status and what
// their grid asks for; any other message is the explorer's.
func (m Model) onTableMsg(msg tea.Msg) (Model, tea.Cmd) {
	if next, cmd, ok := m.onToolMsg(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case explorer.OpenMsg:
		return m.onOpen(msg)
	case tabletab.Msg:
		return m.onTabMsg(msg)
	case tabletab.StatusMsg:
		return m.onTabStatus(msg), nil
	case querytab.StatusMsg:
		return m.onQueryStatus(msg), nil
	case grid.SortMsg, grid.CopyMsg:
		return m.onGridMsg(msg)
	case copiedMsg:
		m.status, m.statusKind = "copied "+msg.what, statusSuccess
		return m, nil
	}
	return m.onExplorerMsg(msg)
}

// onOpen opens the table tab of an object, or focuses the tab that already shows it.
func (m Model) onOpen(msg explorer.OpenMsg) (Model, tea.Cmd) {
	if m.session.conn == nil {
		return m, nil
	}
	m.focus = panelResults
	m.status, m.statusKind = "", statusInfo
	for i, t := range m.tabs {
		if t.query {
			continue
		}
		o := t.table.Object()
		if o.Database == msg.Object.Database && o.Schema == msg.Object.Schema && o.Name == msg.Object.Name {
			m.activeTab = i
			return m, nil
		}
	}
	d, ok := db.Lookup(msg.Driver)
	if !ok {
		m.status, m.statusKind = "unknown driver "+msg.Driver, statusError
		return m, nil
	}
	m.nextTabID++
	tab := tabletab.New(tabletab.Config{
		ID:       m.nextTabID,
		Object:   msg.Object,
		Conn:     m.session.conn,
		Dialect:  d.Dialect(),
		PageSize: m.opts.Settings.PageSize,
		Grid:     grid.Options{MaxColumnWidth: m.opts.Settings.MaxColumnWidth, Zebra: m.opts.Settings.Zebra},
		Styles:   m.st,
		Registry: m.registry(),
	})
	m.tabs = append(slices.Clone(m.tabs), workTab{table: tab})
	m.activeTab = len(m.tabs) - 1
	return m, tab.Init()
}

// onTabMsg routes a message to the tab it names (tabletab.Msg and querytab.Msg are the same
// interface, and tab ids are unique across both kinds); an unknown tab (closed meanwhile) drops it.
func (m Model) onTabMsg(msg tabletab.Msg) (Model, tea.Cmd) {
	i := slices.IndexFunc(m.tabs, func(t workTab) bool { return !t.query && t.table.ID() == msg.TabID() })
	if i < 0 {
		return m.onQueryMsg(msg)
	}
	if _, ok := msg.(tabletab.PageMsg); ok {
		m.status, m.statusKind = "", statusInfo // a message about the previous page is stale
	}
	return m.updateTab(i, msg)
}

func (m Model) updateTab(i int, msg tea.Msg) (Model, tea.Cmd) {
	tabs := slices.Clone(m.tabs)
	var cmd tea.Cmd
	tabs[i].table, cmd = tabs[i].table.Update(msg)
	m.tabs = tabs
	return m, cmd
}

// onTabStatus shows a short message of a tab in the status bar.
func (m Model) onTabStatus(msg tabletab.StatusMsg) Model {
	m.status, m.statusKind = msg.Text, statusInfo
	if msg.Error {
		m.statusKind = statusError
	}
	return m
}

// onGridMsg handles what the grid asks for: a sort goes to the active tab, a copy to the
// clipboard.
func (m Model) onGridMsg(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case grid.SortMsg:
		if q, _, ok := m.activeQuery(); ok {
			q, cmd := q.Update(msg)
			return m.withActiveQuery(q), cmd
		}
		if m.hasTab() {
			return m.updateTab(m.activeTab, msg)
		}
	case grid.CopyMsg:
		return m, m.copyCmd(msg)
	}
	return m, nil
}

// copyCmd copies the text off the update loop; when the system clipboard cannot be used it also
// sends the OSC 52 sequence. The text lives only in the closure, never in the model or the log.
func (m Model) copyCmd(msg grid.CopyMsg) tea.Cmd {
	copier := m.opts.Clipboard
	return func() tea.Msg {
		done := copiedMsg{what: msg.What}
		if !copier.Copy(msg.Text) {
			return done
		}
		return tea.BatchMsg{
			tea.Raw(ansi.SetSystemClipboard(msg.Text)),
			func() tea.Msg { return done },
		}
	}
}

// Status returns the status line as shown and whether it is in the error style (read-only view
// for tests).
func (m Model) Status() (text string, isError bool) {
	text = m.status
	if m.hasTab() || m.activeQueryOK() {
		text = m.tabStatus()
	}
	return safe.Text(strings.Join(strings.Fields(text), " ")), m.statusKind == statusError
}

// tabKey sends a key of the main area to the active tab when it takes it, else to the tabs scope
// and global.
func (m Model) tabKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.activeQueryOK() {
		return m.resultsKey(msg)
	}
	if m.hasTab() && m.tabs[m.activeTab].table.Captures(msg) {
		return m.updateTab(m.activeTab, msg)
	}
	next, cmd := m.dispatch(msg, []keymap.Scope{keymap.ScopeTabs, keymap.ScopeGlobal}, tabHandlers)
	return next.(Model), cmd
}

// selectTab activates tab i, without wrapping.
func (m Model) selectTab(i int) Model {
	m.activeTab = min(max(i, 0), len(m.tabs)-1)
	return m.fixFocus()
}

// fixFocus moves the focus off the editor when the active tab is a table tab, which has none.
func (m Model) fixFocus() Model {
	if m.hasTab() && m.focus == panelEditor {
		m.focus = panelResults
	}
	return m
}

// closeTab closes the active tab; it never asks, there is nothing pending to lose.
func (m Model) closeTab() Model {
	i := m.activeTab
	m.tabs[i].close()
	m.tabs = slices.Delete(slices.Clone(m.tabs), i, i+1)
	m.activeTab = max(min(i, len(m.tabs)-1), 0)
	return m.fixFocus()
}

// closeTabs closes every tab of both kinds (disconnect, connection switch).
func (m Model) closeTabs() Model {
	for _, t := range m.tabs {
		t.close()
	}
	m.tabs, m.activeTab = nil, 0
	return m
}

// closeTabsWait closes every tab on exit: the query tabs share budget to cancel their runs and
// close their sessions.
func (m Model) closeTabsWait(budget time.Duration) {
	deadline := time.Now().Add(budget)
	for _, t := range m.tabs {
		if t.query {
			t.q.CloseWait(time.Until(deadline))
		} else {
			t.table.Close()
		}
	}
}

// onConnectedTabs closes the tabs of the old connection when a new one was opened.
func (m Model) onConnectedTabs(msg connectResultMsg) (Model, tea.Cmd) {
	if msg.err == nil {
		m = m.closeTabs()
		m.driver = msg.target.Conn.Driver
	}
	return m.onConnected(msg)
}

// tabBar is the line above the main panel: one segment per tab, the tabs farthest from the active
// one replaced by an ellipsis when they do not fit.
func (m Model) tabBar(width int) string {
	titles := m.tabTitles()
	widths := make([]int, len(titles))
	for i, t := range titles {
		widths[i] = lipgloss.Width(t) + tabBarPadding
	}
	n := len(titles)
	fits := func(lo, hi int) bool {
		total := 0
		for _, w := range widths[lo : hi+1] {
			total += w
		}
		if lo > 0 {
			total++
		}
		if hi < n-1 {
			total++
		}
		return total <= width
	}
	lo, hi := m.activeTab, m.activeTab
	for moved := true; moved; {
		moved = false
		if lo > 0 && fits(lo-1, hi) {
			lo--
			moved = true
		}
		if hi < n-1 && fits(lo, hi+1) {
			hi++
			moved = true
		}
	}
	var b strings.Builder
	if lo > 0 {
		b.WriteString(m.st.Muted.Render(ellipsis))
	}
	for i := lo; i <= hi; i++ {
		style := m.st.TabInactive
		if i == m.activeTab {
			style = m.st.TabActive
		}
		b.WriteString(style.Render(" " + titles[i] + " "))
	}
	if hi < n-1 {
		b.WriteString(m.st.Muted.Render(ellipsis))
	}
	return fitLine(b.String(), width)
}

// tabStatus is the status bar with an active tab: the vim mode of a focused editor, the short
// message, then the tab's segments. While a search pattern is typed it is the whole text.
func (m Model) tabStatus() string {
	var parts []string
	// a modal owns the keyboard: the editor behind it is not focused
	if q, _, ok := m.activeQuery(); ok && m.focus == panelEditor && m.overlay != overlayModal {
		if pattern, searching := q.Editor().Searching(); searching {
			return "/" + pattern + "▏"
		}
		if mode := q.Editor().Mode().String(); mode != "" {
			parts = append(parts, mode)
		}
	}
	if m.status != "" {
		parts = append(parts, m.status)
	}
	if t := m.tabs[m.activeTab]; t.query {
		parts = append(parts, t.q.StatusSegments()...)
	} else {
		parts = append(parts, t.table.StatusSegments()...)
	}
	return strings.Join(parts, " · ")
}

// keyOf returns the shortest key of an action and its description.
func keyOf(reg *keymap.Registry, scope keymap.Scope, id string) (k, desc string) {
	for _, a := range reg.Actions(scope) {
		if a.ID != id || len(a.Keys) == 0 {
			continue
		}
		best := a.Keys[0]
		for _, c := range a.Keys {
			if len(c) < len(best) {
				best = c
			}
		}
		return keymap.DisplayKey(best), a.Desc
	}
	return "", ""
}

// tableFooter lists the keys of a focused table tab from the registry.
func (m Model) tableFooter() []key.Binding {
	reg := m.registry()
	var out []key.Binding
	add := func(k, d string) {
		if k != "" {
			out = append(out, key.NewBinding(key.WithHelp(k, d)))
		}
	}
	pair := func(scope keymap.Scope, a, b, sep, desc string) {
		ka, _ := keyOf(reg, scope, a)
		kb, _ := keyOf(reg, scope, b)
		if ka != "" && kb != "" {
			add(ka+sep+kb, desc)
		}
	}
	add(keyOf(reg, keymap.ScopeTable, actWhere))
	pair(keymap.ScopeGrid, actSortAsc, actSortDesc, "/", "sort")
	pair(keymap.ScopeTable, actNextPage, actPrevPage, "/", "page")
	add(keyOf(reg, keymap.ScopeTable, actCount))
	add(keyOf(reg, keymap.ScopeGrid, actCellView))
	add(keyOf(reg, keymap.ScopeGrid, actCopy))
	pair(keymap.ScopeTable, actRecords, actIndexes, "-", "views")
	add(keyOf(reg, keymap.ScopeGlobal, actHelp))
	return out
}

// panelFooter is the footer of the focused panel when it has one of its own: the explorer
// (connected), a table tab or a query tab; nil otherwise.
func (m Model) panelFooter() []key.Binding {
	_, _, query := m.activeQuery()
	switch {
	case m.focus == panelExplorer && m.session.conn != nil:
		return m.explorerFooter()
	case m.focus == panelResults && m.hasTab():
		return m.tableFooter()
	case m.focus == panelEditor && query:
		return m.editorFooter()
	case m.focus == panelResults && query:
		return m.resultsFooter()
	}
	return nil
}

// tableHelp is the help of a focused table tab: its title and sections.
func (m Model) tableHelp(reg *keymap.Registry) (string, []help.Section) {
	return tabsTitle, []help.Section{
		{Title: "Table", Bindings: toBindings(reg.Bindings(keymap.ScopeTable))},
		{Title: "Results", Bindings: toBindings(reg.Bindings(keymap.ScopeGrid))},
		{Title: "Tabs", Bindings: toBindings(reg.Bindings(keymap.ScopeTabs))},
		{Title: "Global", Bindings: toBindings(reg.Bindings(keymap.ScopeGlobal))},
	}
}
