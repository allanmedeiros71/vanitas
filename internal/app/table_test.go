package app

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
)

// tabConn is a connection whose tables have 5 rows; with block set a read waits for its context.
type tabConn struct {
	*fakeConn
	block bool
	began chan struct{}
	mu    sync.Mutex
	ctxs  []context.Context
}

func (c *tabConn) BeginTx(ctx context.Context, _ bool) (db.Tx, error) {
	c.mu.Lock()
	c.ctxs = append(c.ctxs, ctx)
	c.mu.Unlock()
	return tabTx{c}, nil
}

type tabTx struct{ c *tabConn }

func (t tabTx) Query(ctx context.Context, sql string, _ ...any) (db.Rows, error) {
	select {
	case t.c.began <- struct{}{}:
	default:
	}
	if t.c.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if strings.Contains(sql, "COUNT(*)") {
		return &tabRows{cols: []db.Column{{Name: "n"}}, rows: [][]db.Value{{{Text: "5"}}}}, nil
	}
	rows := make([][]db.Value, 5)
	for i := range rows {
		rows[i] = []db.Value{{Text: strconv.Itoa(i + 1)}}
	}
	return &tabRows{cols: []db.Column{{Name: "id"}}, rows: rows}, nil
}

func (tabTx) Exec(context.Context, string, ...any) (db.ExecResult, error) {
	return db.ExecResult{}, errors.New("read-only")
}
func (tabTx) Commit() error   { return nil }
func (tabTx) Rollback() error { return nil }

type tabRows struct {
	cols []db.Column
	rows [][]db.Value
}

func (r *tabRows) Columns() []db.Column { return r.cols }

func (r *tabRows) Next(_ context.Context, n int) ([][]db.Value, error) {
	if len(r.rows) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(r.rows))
	out := r.rows[:n]
	r.rows = r.rows[n:]
	return out, nil
}

func (r *tabRows) Close() error { return nil }

type tabDriver struct{}

func (tabDriver) Name() string { return "faketab" }

func (tabDriver) Dialect() dialect.Dialect { return dialect.SQLite() }

var (
	tabMu    sync.Mutex
	tabConns = map[string]*tabConn{}
)

func (tabDriver) Open(_ context.Context, cfg db.Config) (db.Conn, error) {
	c := &tabConn{
		fakeConn: &fakeConn{info: db.ServerInfo{Product: "Fake", Version: "1.0", Database: cfg.Database}},
		block:    cfg.Host == "block",
		began:    make(chan struct{}, 16),
	}
	tabMu.Lock()
	tabConns[cfg.Name] = c
	tabMu.Unlock()
	return c, nil
}

func init() { db.Register("faketab", tabDriver{}) }

func tabTarget(name, host string) conn.Target {
	return conn.Target{Conn: conn.Connection{Name: name, Driver: "faketab", Host: host, Database: "app", Temporary: true}}
}

func tabConnFor(name string) *tabConn {
	tabMu.Lock()
	defer tabMu.Unlock()
	return tabConns[name]
}

func obj(schema, name string) db.Object {
	return db.Object{Database: "app", Schema: schema, Name: name, Kind: db.ObjectTable}
}

func open(m Model, objs ...db.Object) Model {
	for _, o := range objs {
		m = send(m, explorer.OpenMsg{Object: o, Driver: "faketab"})
	}
	return m
}

func tabBarLine(m Model) string { return strings.Split(screen(m), "\n")[1] }

func TestOpeningTheSameObjectTwiceFocusesItsTab(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-same", ""))
	m = open(m, obj("public", "users"), obj("public", "orders"))
	m.focus = panelExplorer
	m = open(m, obj("public", "users"))
	titles, active := m.Tabs()
	if len(titles) != 2 || titles[active] != "users" {
		t.Fatalf("tabs %v active %d", titles, active)
	}
	if m.Focused() != "Results" {
		t.Errorf("focus %s, want Results", m.Focused())
	}
	snap, ok := m.GridSnapshot()
	if !ok || len(snap.Rows) != 5 || snap.Columns[0] != "id" {
		t.Errorf("grid %v %v", ok, snap.Columns)
	}
	if s := screen(m); !strings.Contains(s, "1–5 of 5") || strings.Contains(s, "No tabs open") {
		t.Errorf("screen:\n%s", s)
	}
}

func TestSwitchingAndClosingTabs(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-nav", ""))
	m = open(m, obj("public", "teams"), obj("public", "users"), obj("public", "orders"))
	for _, tc := range []struct{ key, want string }{
		{"[", "users"}, {"{", "teams"}, {"[", "teams"}, {"]", "users"}, {"}", "orders"}, {"]", "orders"},
	} {
		m = presses(m, tc.key)
		if titles, a := m.Tabs(); titles[a] != tc.want {
			t.Fatalf("after %q the active tab is %q, want %q", tc.key, titles[a], tc.want)
		}
	}
	m = presses(m, "[", "X")
	titles, a := m.Tabs()
	if len(titles) != 2 || titles[a] != "orders" {
		t.Fatalf("after closing users: %v active %d", titles, a)
	}
	m = presses(m, "X", "X")
	if _, ok := m.GridSnapshot(); ok {
		t.Fatal("a grid remains after the last tab closed")
	}
	if s := screen(m); !strings.Contains(s, "No tabs open") || !strings.Contains(s, "No query tab open") {
		t.Errorf("placeholders missing:\n%s", s)
	}
}

func TestTabsWithTheSameNameAreQualified(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-dup", ""))
	m = open(m, obj("a", "events"), obj("b", "events"), obj("b", "users"))
	if titles, _ := m.Tabs(); strings.Join(titles, ",") != "a.events,b.events,users" {
		t.Fatalf("titles %v", titles)
	}
	m = open(m, db.Object{Database: "app", Name: "events"})
	if titles, _ := m.Tabs(); titles[3] != "app.events" {
		t.Errorf("a schema-less object is qualified by its database: %v", titles)
	}
}

func TestTabBarOverflowDropsTheFarthestTabs(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-many", ""))
	for i := range 20 {
		m = open(m, obj("public", "table_number_"+strconv.Itoa(i)))
	}
	mainW := layout(120, 40, true).mainW
	m = presses(m, "{")
	line := tabBarLine(m)
	// the explorer column is 30 cells; the tab bar is the rest of the line
	bar := string([]rune(line)[120-mainW:])
	if w := len([]rune(bar)); w != mainW {
		t.Errorf("tab bar is %d cells, main area %d", w, mainW)
	}
	bar = strings.TrimRight(bar, " ")
	if !strings.Contains(bar, "table_number_0") || !strings.HasSuffix(strings.TrimRight(bar, " "), "…") || strings.HasPrefix(bar, "…") {
		t.Errorf("first tab active: %q", bar)
	}
	for range 10 {
		m = presses(m, "]")
	}
	line = tabBarLine(m)
	if !strings.Contains(line, "table_number_10") || strings.Count(line, "…") < 2 {
		t.Errorf("middle tab active: %q", line)
	}
	m = presses(m, "}")
	line = tabBarLine(m)
	if !strings.Contains(line, "table_number_19") || strings.HasSuffix(strings.TrimRight(line, " "), "…") {
		t.Errorf("last tab active: %q", line)
	}
	lines := strings.Split(screen(m), "\n")
	for i, l := range lines {
		if w := len([]rune(l)); w != 120 {
			t.Fatalf("line %d is %d cells", i, w)
		}
	}
}

func TestTabNameIsSanitised(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-esc", ""))
	m = open(m, obj("public", "bad\x1b[31mname"))
	if titles, _ := m.Tabs(); titles[0] != `bad\x1b[31mname` {
		t.Fatalf("title %q", titles[0])
	}
	if strings.Contains(m.View().Content, "\x1b[31m") {
		t.Error("the escape reached the terminal")
	}
	if !strings.Contains(screen(m), `bad\x1b[31mname`) {
		t.Errorf("the visible escape is missing:\n%s", screen(m))
	}
}

func TestDisconnectClosesTabsAndCancelsTheirReads(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-block", "block"))
	c := tabConnFor("tt-block")
	next, cmd := m.Update(explorer.OpenMsg{Object: obj("public", "users"), Driver: "faketab"})
	m = next.(Model)
	batch := cmd().(tea.BatchMsg)
	done := make(chan tea.Msg, 1)
	go func() { done <- batch[0]() }()
	select {
	case <-c.began:
	case <-time.After(5 * time.Second):
		t.Fatal("the read never started")
	}
	m = presses(m, "space", "x")
	select {
	case msg := <-done:
		// the late result of the closed tab is dropped
		if m2 := send(m, msg); len(m2.tabs) != 0 {
			t.Error("a tab came back")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read was not cancelled")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.ctxs) != 1 || c.ctxs[0].Err() == nil {
		t.Error("the read context is not cancelled")
	}
	if !strings.Contains(screen(m), "No tabs open") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestSwitchingConnectionClosesTheTabs(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-sw1", ""))
	m = open(m, obj("public", "users"))
	// a failed switch keeps the tabs
	m = send(m, connectResultMsg{target: tabTarget("x", "down"), name: "x", err: errors.New("down")})
	if titles, _ := m.Tabs(); len(titles) != 1 {
		t.Fatalf("a failed connection closed the tabs: %v", titles)
	}
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "tt-sw2", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("tt-sw2", ""), name: "tt-sw2", conn: c, info: c.ServerInfo()})
	if titles, _ := m.Tabs(); len(titles) != 0 {
		t.Fatalf("tabs after the switch: %v", titles)
	}
}

func TestTableFooterAndHelp(t *testing.T) {
	t.Parallel()
	const want = "/ where  K/J sort  >/< page  # count  v view  y copy  1-5 views  ? help"
	m := started(t, tabTarget("tt-foot", ""))
	m = open(m, obj("public", "users"))
	if got := strings.TrimRight(ansi.Strip(m.footer()), " "); got != want {
		t.Fatalf("footer %q, want %q", got, want)
	}
	lines := strings.Split(screen(m), "\n")
	if got := strings.TrimRight(lines[len(lines)-1], " "); got != want {
		t.Fatalf("screen footer %q", got)
	}
	m = presses(m, "?")
	top := screen(m)
	for _, w := range []string{"Help — Table", "Table", "Results", "where"} {
		if !strings.Contains(top, w) {
			t.Errorf("help lacks %q:\n%s", w, top)
		}
	}
	for range 60 {
		m = send(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	bottom := screen(m)
	for _, w := range []string{"Tabs", "close tab", "Global", "help"} {
		if !strings.Contains(bottom, w) {
			t.Errorf("help lacks %q after scrolling:\n%s", w, bottom)
		}
	}
	m = send(m, press("esc"))
	m = presses(m, "alt+1")
	if got := strings.TrimRight(ansi.Strip(m.footer()), " "); got == want {
		t.Error("the table footer shows while the explorer has the focus")
	}
}

func TestFocusWithTabsOpen(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-focus", ""))
	m = open(m, obj("public", "users"))
	m = presses(m, "alt+1", "alt+2")
	if m.Focused() != "Results" {
		t.Errorf("alt+2 focused %s", m.Focused())
	}
	m = presses(m, "alt+1", "tab")
	if m.Focused() != "Results" {
		t.Errorf("tab focused %s", m.Focused())
	}
	m = presses(m, "tab")
	if m.Focused() != "Explorer" {
		t.Errorf("second tab focused %s", m.Focused())
	}
	m = presses(m, "shift+tab")
	if m.Focused() != "Results" {
		t.Errorf("shift+tab focused %s", m.Focused())
	}
	// hide the explorer: the main area is the only panel
	m = presses(m, "space", "e")
	if !m.explorerHidden {
		t.Fatal("the explorer is still visible")
	}
	if got := m.visible(); len(got) != 1 || got[0] != panelResults {
		t.Errorf("visible panels %v", got)
	}
	m = presses(m, "alt+1")
	m = presses(m, "space", "e")
	if m.Focused() != "Results" {
		t.Errorf("hiding the explorer moved the focus to %s", m.Focused())
	}
}

func TestStatusBarShowsTheMessageThenTheRows(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-status", ""))
	m = open(m, obj("public", "users"))
	row := func() string { lines := strings.Split(screen(m), "\n"); return strings.TrimSpace(lines[len(lines)-2]) }
	if got := row(); got != "1–5 of 5" {
		t.Fatalf("status %q", got)
	}
	m = send(m, tabletab.StatusMsg{Tab: 1, Text: "SQLSTATE 42: no\ntable", Error: true})
	if got := row(); got != "SQLSTATE 42: no table · 1–5 of 5" || m.statusKind != statusError {
		t.Errorf("status %q kind %v", got, m.statusKind)
	}
	m = send(m, tabletab.StatusMsg{Tab: 1, Text: "note"})
	if m.statusKind != statusInfo {
		t.Errorf("kind %v", m.statusKind)
	}
	// opening a table clears the short message
	m = open(m, obj("public", "orders"))
	if got := row(); got != "1–5 of 5" {
		t.Errorf("status after opening %q", got)
	}
}

func TestSortGoesToTheActiveTabAndStatusReportsTheLine(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-sort", ""))
	if text, isErr := m.Status(); text != "connected to tt-sort · Fake 1.0" || isErr {
		t.Errorf("status without tabs %q %v", text, isErr)
	}
	m = open(m, obj("public", "users"))
	m = send(m, grid.SortMsg{Column: "id", Desc: true})
	if text, isErr := m.Status(); text != "1–5 of 5 · sort: id desc" || isErr {
		t.Errorf("status %q %v", text, isErr)
	}
	m = send(m, tabletab.StatusMsg{Tab: 1, Text: "boom\nagain", Error: true})
	if text, isErr := m.Status(); text != "boom again · 1–5 of 5 · sort: id desc" || !isErr {
		t.Errorf("status %q %v", text, isErr)
	}
	// the next page read replaces the stale message
	m = send(m, grid.SortMsg{Column: "id", Desc: true})
	if text, isErr := m.Status(); text != "1–5 of 5" || isErr {
		t.Errorf("status after the second sort %q %v", text, isErr)
	}
	var none Model
	if next, cmd := none.onGridMsg(grid.SortMsg{Column: "id"}); cmd != nil || len(next.tabs) != 0 {
		t.Error("a sort without tabs did something")
	}
}

func TestUnknownTabMessagesAndDriversAreDropped(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("tt-drop", ""))
	m = send(m, tabletab.PageMsg{Tab: 99, Seq: 1})
	m = send(m, explorer.OpenMsg{Object: obj("public", "users"), Driver: "nosuchdriver"})
	if titles, _ := m.Tabs(); len(titles) != 0 || m.statusKind != statusError || !strings.Contains(m.status, "nosuchdriver") {
		t.Errorf("tabs %v status %q", titles, m.status)
	}
	m = send(m, explorer.OpenMsg{Object: obj("public", "users"), Driver: "faketab"})
	m = send(m, tabletab.PageMsg{Tab: 99, Seq: 1})
	if snap, _ := m.GridSnapshot(); len(snap.Rows) != 5 {
		t.Error("a message of an unknown tab changed the grid")
	}
	if _, ok := newTestModel(t, testOptions(t, "vanitas")).GridSnapshot(); ok {
		t.Error("a model without tabs has a grid")
	}
	var none Model
	if next, _ := none.onOpen(explorer.OpenMsg{Driver: "faketab"}); len(next.tabs) != 0 {
		t.Error("a tab opened without a connection")
	}
	if next, cmd := m.onGridMsg(nil); cmd != nil || len(next.tabs) != 1 {
		t.Error("onGridMsg changed something")
	}
}
