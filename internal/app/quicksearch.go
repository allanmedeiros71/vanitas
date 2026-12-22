package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
	"github.com/allanmedeiros71/vanitas/internal/ui/quicksearch"
)

// selectLimit is the row limit of the statement the explorer's s key writes.
const selectLimit = 100

// quickSearchModal adapts the quick search to the app's modal overlay.
type quickSearchModal struct{ q quicksearch.Model }

func (a quickSearchModal) Update(msg tea.Msg) (modal, tea.Cmd) {
	q, cmd := a.q.Update(msg)
	return quickSearchModal{q}, cmd
}

func (a quickSearchModal) View(width, height int) string { return a.q.View(width, height) }
func (a quickSearchModal) Scope() keymap.Scope           { return keymap.ScopeQuickSearch }

// quickSearchAction opens the palette over what the explorer has loaded.
func (m Model) quickSearchAction() Model {
	if m.session.conn == nil {
		m.status, m.statusKind = "not connected", statusInfo
		return m
	}
	entries := m.explorer.Entries()
	items := make([]quicksearch.Item, len(entries))
	for i, e := range entries {
		items[i] = quicksearch.Item{Name: e.Name, Kind: e.Kind, Path: e.Path, Object: e.Object}
	}
	return m.openModal(quickSearchModal{quicksearch.New(quicksearch.Config{
		Items: items, Styles: m.st, Registry: m.registry(),
	})})
}

// onQuickSearchMsg handles what the palette and the explorer's s and i keys ask for; ok is false
// for any other message.
func (m Model) onQuickSearchMsg(msg tea.Msg) (next Model, cmd tea.Cmd, ok bool) {
	switch msg := msg.(type) {
	case quicksearch.ClosedMsg:
		return m.closeModal(), nil, true
	case quicksearch.OpenMsg:
		switch msg.Item.Kind {
		case "table", "view", "column":
			next, cmd = m.closeModal().onOpen(explorer.OpenMsg{Object: msg.Item.Object, Driver: m.driver})
			return next, cmd, true
		}
		m.status, m.statusKind = "nothing to open for "+msg.Item.Kind, statusInfo
		return m, nil, true
	case explorer.SelectMsg:
		next, cmd = m.selectFrom(msg)
		return next, cmd, true
	case explorer.InsertMsg:
		d, found := dialectOf(msg.Driver)
		if !found {
			m.status, m.statusKind = "unknown driver "+msg.Driver, statusError
			return m, nil, true
		}
		m.status, m.statusKind = "", statusInfo
		return m.insertIntoEditor(objectName(d, msg.Path)), nil, true
	case explorer.HintMsg:
		m.status, m.statusKind = msg.Text, statusInfo
		return m, nil, true
	}
	return m, nil, false
}

// dialectOf is the dialect of a registered driver.
func dialectOf(driver string) (dialect.Dialect, bool) {
	drv, ok := db.Lookup(driver)
	if !ok || drv.Dialect() == nil {
		return nil, false
	}
	return drv.Dialect(), true
}

// objectName joins the path parts with ".", quoting each one that needs it (S-04-02).
func objectName(d dialect.Dialect, path []string) string {
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = p
		if sqlparse.NeedsQuote(p, d.Name()) {
			parts[i] = d.QuoteIdent(p)
		}
	}
	return strings.Join(parts, ".")
}

// selectFrom opens a query tab with SELECT * FROM <name> LIMIT 100 and runs it.
func (m Model) selectFrom(msg explorer.SelectMsg) (Model, tea.Cmd) {
	d, ok := dialectOf(msg.Driver)
	if !ok {
		m.status, m.statusKind = "unknown driver "+msg.Driver, statusError
		return m, nil
	}
	database := ""
	if d.Name() == "postgres" {
		database = msg.Object.Database // the session opens in the object's database (D-56)
	}
	text := "SELECT * FROM " + objectName(d, msg.Path) + " " + d.LimitOffset(selectLimit, 0)
	n := len(m.tabs)
	m = m.openQueryTab(database, text)
	q, _, ok := m.activeQuery()
	if len(m.tabs) == n || !ok {
		return m, nil
	}
	q, cmd := q.Run()
	return m.withActiveQuery(q), cmd
}

// QuickSearchLines returns the lines of the open quick search as shown, with its empty-state line
// when no match is shown (read-only view for tests); false when it is not open.
func (m Model) QuickSearchLines() ([]string, bool) {
	qm, ok := m.modal.(quickSearchModal)
	if !ok || m.overlay != overlayModal {
		return nil, false
	}
	return append(qm.q.Lines(), qm.q.Notices()...), true
}

// ExplorerLoads is the number of loads the explorer has started (read-only view for tests).
func (m Model) ExplorerLoads() int { return m.explorer.Loads() }
