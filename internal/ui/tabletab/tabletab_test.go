package tabletab_test

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// fakeConn serves a table of nRows rows (ids 1..nRows, ordered as asked by LIMIT/OFFSET only) and
// records how it was used.
type fakeConn struct {
	db.Conn
	mu       sync.Mutex
	readOnl  []bool
	ctxs     []context.Context
	sqls     []string
	execs    int
	nRows    int
	total    int
	pk       []string
	est      int64
	estKnown bool
	block    bool          // Query waits for the context to end
	gate     chan struct{} // when set, a COUNT waits for it to be closed or for its context to end
	stubborn bool          // a gated COUNT answers even after its context ended (a late result)
	badWhere string        // a page statement containing it fails
	began    chan struct{} // receives a value when a Query starts
}

func newConn(rows, total int) *fakeConn {
	return &fakeConn{nRows: rows, total: total, pk: []string{"id"}, began: make(chan struct{}, 1024)}
}

// gated is a connection whose COUNT waits until the test closes gate.
func gated(rows, total int) *fakeConn {
	c := newConn(rows, total)
	c.gate = make(chan struct{})
	return c
}

type fakeIntro struct {
	db.Introspector
	c *fakeConn
}

func (c *fakeConn) Introspector() db.Introspector { return fakeIntro{c: c} }

func (i fakeIntro) PrimaryKey(context.Context, db.ObjectRef) ([]string, error) { return i.c.pk, nil }

func (i fakeIntro) EstimatedRowCount(context.Context, db.ObjectRef) (int64, bool, error) {
	return i.c.est, i.c.estKnown, nil
}

var limitOffset = regexp.MustCompile(`LIMIT (\d+)(?: OFFSET (\d+))?`)

func (c *fakeConn) countCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.sqls {
		if strings.Contains(s, "COUNT(*)") {
			n++
		}
	}
	return n
}

// waitCount waits until n COUNT statements have started.
func (c *fakeConn) waitCount(t *testing.T, n int) {
	t.Helper()
	for range 1000 {
		if c.countCalls() >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d COUNT statements started, want %d", c.countCalls(), n)
}

func (c *fakeConn) BeginTx(ctx context.Context, readOnly bool) (db.Tx, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readOnl = append(c.readOnl, readOnly)
	c.ctxs = append(c.ctxs, ctx)
	return &fakeTx{c: c}, nil
}

func (c *fakeConn) snapshot() (readOnly []bool, ctxs []context.Context, sqls []string, execs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]bool(nil), c.readOnl...), append([]context.Context(nil), c.ctxs...),
		append([]string(nil), c.sqls...), c.execs
}

type fakeTx struct{ c *fakeConn }

func (t *fakeTx) Query(ctx context.Context, sql string, _ ...any) (db.Rows, error) {
	t.c.mu.Lock()
	t.c.sqls = append(t.c.sqls, sql)
	t.c.mu.Unlock()
	select {
	case t.c.began <- struct{}{}:
	default:
	}
	if t.c.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if strings.Contains(sql, "COUNT(*)") {
		if t.c.gate != nil {
			select {
			case <-t.c.gate:
			case <-ctx.Done():
				if !t.c.stubborn {
					return nil, ctx.Err()
				}
				<-t.c.gate
			}
		}
		return &fakeRows{cols: []db.Column{{Name: "count"}}, rows: [][]db.Value{{{Text: strconv.Itoa(t.c.total)}}}}, nil
	}
	if t.c.badWhere != "" && strings.Contains(sql, t.c.badWhere) {
		return nil, errors.New("no such column: " + t.c.badWhere)
	}
	limit, offset := t.c.nRows, 0
	if m := limitOffset.FindStringSubmatch(sql); m != nil {
		limit, _ = strconv.Atoi(m[1])
		offset, _ = strconv.Atoi(m[2])
	}
	n := max(0, min(limit, t.c.nRows-offset))
	rows := make([][]db.Value, n)
	for i := range rows {
		id := offset + i + 1
		rows[i] = []db.Value{{Text: strconv.Itoa(id)}, {Text: "user " + strconv.Itoa(id)}}
	}
	return &fakeRows{cols: []db.Column{{Name: "id"}, {Name: "name"}}, rows: rows}, nil
}

func (t *fakeTx) Exec(context.Context, string, ...any) (db.ExecResult, error) {
	t.c.mu.Lock()
	t.c.execs++
	t.c.mu.Unlock()
	return db.ExecResult{}, nil
}

func (t *fakeTx) Commit() error   { return nil }
func (t *fakeTx) Rollback() error { return nil }

type fakeRows struct {
	cols []db.Column
	rows [][]db.Value
}

func (r *fakeRows) Columns() []db.Column { return r.cols }

func (r *fakeRows) Next(_ context.Context, n int) ([][]db.Value, error) {
	if len(r.rows) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(r.rows))
	out := r.rows[:n]
	r.rows = r.rows[n:]
	return out, nil
}

func (r *fakeRows) Close() error { return nil }

func newTab(c db.Conn) tabletab.Model {
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		panic(err)
	}
	return tabletab.New(tabletab.Config{
		ID:       7,
		Object:   db.Object{Schema: "main", Name: "users", Kind: db.ObjectTable},
		Conn:     c,
		Dialect:  dialect.SQLite(),
		PageSize: 40,
		Styles:   theme.NewStyles(th, true),
		Registry: keymap.Defaults(),
	})
}

// run executes cmd and feeds its messages back; it returns the status messages it saw.
func run(m tabletab.Model, cmd tea.Cmd) (tabletab.Model, []tabletab.StatusMsg) {
	var statuses []tabletab.StatusMsg
	var step func(tea.Cmd)
	step = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				step(c)
			}
		case tabletab.StatusMsg:
			statuses = append(statuses, msg)
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			step(next)
		}
	}
	step(cmd)
	return m, statuses
}

func TestInitReadsFirstPageInAReadOnlyTransaction(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab := newTab(c)
	run(tab, tab.Init())
	readOnly, _, sqls, execs := c.snapshot()
	if len(readOnly) != 2 || !readOnly[0] || !readOnly[1] {
		t.Errorf("transactions read-only = %v, want two true", readOnly)
	}
	if execs != 0 {
		t.Errorf("%d Exec calls, want none", execs)
	}
	if len(sqls) != 2 || !strings.HasSuffix(sqls[0], `ORDER BY "id" ASC LIMIT 40`) || !strings.Contains(sqls[1], "COUNT(*)") {
		t.Errorf("statements %q", sqls)
	}
}

// openPage reads the first page and returns the tab with the Cmd the page started, not yet run.
func openPage(tab tabletab.Model) (tabletab.Model, tea.Cmd) {
	return tab.Update(tab.Init()().(tea.BatchMsg)[0]())
}

// feed runs one Cmd and feeds its message to the tab.
func feed(tab tabletab.Model, cmd tea.Cmd) (tabletab.Model, tea.Cmd) { return tab.Update(cmd()) }

// async runs cmd in a goroutine; its message arrives on the channel.
func async(cmd tea.Cmd) <-chan tea.Msg {
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	return ch
}

func receive(t *testing.T, ch <-chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("the command never returned")
		return nil
	}
}

func segment(tab tabletab.Model) string { return strings.Join(tab.StatusSegments(), " · ") }

func TestStatusCountsThenShowsTheExactTotal(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab := newTab(c)
	if tab.Loading() != true || tab.StatusSegments() != nil {
		t.Fatal("a new tab should be loading and show no rows segment")
	}
	// the page arrives first, the count later
	tab, count := openPage(tab)
	if got := tab.StatusSegments(); len(got) != 1 || got[0] != "1–40 of counting…" {
		t.Fatalf("segments %q", got)
	}
	if tab.Loading() {
		t.Error("still loading after the page")
	}
	tab, _ = feed(tab, count)
	if got := tab.StatusSegments(); len(got) != 1 || got[0] != "1–40 of 100" {
		t.Fatalf("segments %q", got)
	}
	if snap := tab.Snapshot(); len(snap.Rows) != 40 || snap.Rows[0][0].Text != "1" || snap.Columns[1] != "name" {
		t.Errorf("snapshot columns %v rows %d", snap.Columns, len(snap.Rows))
	}
}

func TestEmptyTableShowsZeroRows(t *testing.T) {
	t.Parallel()
	c := newConn(0, 0)
	tab, _ := run(newTab(c), newTab(c).Init())
	if got := tab.StatusSegments(); len(got) != 1 || got[0] != "0 rows" {
		t.Fatalf("segments %q", got)
	}
}

func TestReadErrorKeepsRowsAndReportsTheMessage(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, count := openPage(newTab(c))
	tab, cmd := tab.Update(tabletab.PageMsg{Tab: 7, Seq: 1, Err: errors.New("SQLSTATE 42P01: relation missing")})
	st, ok := cmd().(tabletab.StatusMsg)
	if !ok || !st.Error || st.Tab != 7 || st.Text != "SQLSTATE 42P01: relation missing" {
		t.Fatalf("status %#v", st)
	}
	if n := len(tab.Snapshot().Rows); n != 40 {
		t.Errorf("rows after an error: %d, want 40", n)
	}
	failed := count().(tabletab.CountMsg)
	failed.Err = errors.New("count failed")
	_, cmd = tab.Update(failed)
	if st, ok := cmd().(tabletab.StatusMsg); !ok || !st.Error || st.Text != "count failed" {
		t.Fatalf("count status %#v", st)
	}
}

func TestFailedCountShowsHowManyRowsWereSeen(t *testing.T) {
	t.Parallel()
	tab, count := openPage(newTab(newConn(100, 100)))
	failed := count().(tabletab.CountMsg)
	failed.Err = errors.New("x")
	tab, _ = tab.Update(failed)
	if got := segment(tab); got != "1–40 of 40+" {
		t.Fatalf("segments %q", got)
	}
}

func TestOutdatedResultsAreDropped(t *testing.T) {
	t.Parallel()
	tab := newTab(newConn(1, 1))
	tab, _ = tab.Update(tabletab.PageMsg{Tab: 7, Seq: 99, Cols: []db.Column{{Name: "id"}}, Rows: [][]db.Value{{{Text: "1"}}}})
	tab, _ = tab.Update(tabletab.CountMsg{Tab: 7, Seq: 99, N: 5})
	if !tab.Loading() || len(tab.Snapshot().Rows) != 0 {
		t.Error("an outdated page was applied")
	}
	if tab.StatusSegments() != nil {
		t.Errorf("segments %q", tab.StatusSegments())
	}
}

func TestCloseCancelsARunningReadAndDropsItsLateResult(t *testing.T) {
	t.Parallel()
	c := newConn(5, 5)
	c.block = true
	tab := newTab(c)
	page := tab.Init()().(tea.BatchMsg)[0]
	done := make(chan tea.Msg, 1)
	go func() { done <- page() }()
	select {
	case <-c.began:
	case <-time.After(5 * time.Second):
		t.Fatal("the read never started")
	}
	tab.Close()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the read was not cancelled")
	}
	_, ctxs, _, _ := c.snapshot()
	if len(ctxs) != 1 || ctxs[0].Err() == nil {
		t.Error("the read's context is not cancelled")
	}
	if pm, ok := msg.(tabletab.PageMsg); !ok || pm.Err == nil {
		t.Fatalf("the cancelled read returned %#v", msg)
	}
	// a result that arrives after Close changes nothing
	tab, _ = tab.Update(tabletab.PageMsg{Tab: 7, Seq: 1, Cols: []db.Column{{Name: "id"}}, Rows: [][]db.Value{{{Text: "1"}}}})
	if len(tab.Snapshot().Rows) != 0 {
		t.Error("a late page was applied after Close")
	}
}

func TestViewShowsLoadingThenTheGrid(t *testing.T) {
	t.Parallel()
	c := newConn(3, 3)
	tab := newTab(c)
	loading := ansi.Strip(tab.View(80, 10))
	lines := strings.Split(loading, "\n")
	if len(lines) != 10 || lines[0] != "1 Records  2 Columns  3 Constraints  4 FKs  5 Indexes"+strings.Repeat(" ", 80-53) ||
		!strings.HasPrefix(lines[1], "⠋ Loading users…") {
		t.Fatalf("loading view:\n%s", loading)
	}
	tab, _ = tab.Update(tabletab.TickMsg{Tab: 7})
	if !strings.HasPrefix(ansi.Strip(tab.View(80, 10)), "1 Records") ||
		!strings.Contains(ansi.Strip(tab.View(80, 10)), "⠙ Loading users…") {
		t.Error("the spinner did not advance")
	}
	tab, _ = run(tab, tab.Init())
	got := ansi.Strip(tab.View(80, 10))
	if strings.Contains(got, "Loading") || !strings.Contains(got, "user 3") || !strings.Contains(got, "name") {
		t.Fatalf("grid view:\n%s", got)
	}
	if len(strings.Split(got, "\n")) != 10 {
		t.Errorf("view is not 10 lines:\n%s", got)
	}
	if one := tab.View(80, 1); !strings.Contains(ansi.Strip(one), "1 Records") || strings.Contains(one, "\n") {
		t.Errorf("one-line view %q", one)
	}
	if tab.View(0, 5) != "" || tab.View(5, 0) != "" {
		t.Error("an empty area must draw nothing")
	}
}

func TestTickStopsWhenNothingIsPending(t *testing.T) {
	t.Parallel()
	tab := newTab(newConn(1, 1))
	_, cmd := tab.Update(tabletab.TickMsg{Tab: 7})
	if cmd == nil {
		t.Fatal("no tick while loading")
	}
	tab, _ = run(tab, tab.Init())
	if _, cmd = tab.Update(tabletab.TickMsg{Tab: 7}); cmd != nil {
		t.Error("the spinner keeps ticking after the reads")
	}
}

func TestCapturesGridAndTableKeys(t *testing.T) {
	t.Parallel()
	tab := newTab(newConn(1, 1))
	for _, k := range []string{"j", "/", ">", "<", "#", "1", "D", "ctrl+f", "K"} {
		if !tab.Captures(key(k)) {
			t.Errorf("%q is not captured", k)
		}
	}
	for _, k := range []string{"X", "[", "q"} {
		if tab.Captures(key(k)) {
			t.Errorf("%q is captured", k)
		}
	}
}

func key(s string) tea.KeyPressMsg {
	special := map[string]tea.KeyPressMsg{
		"ctrl+f":    {Code: 'f', Mod: tea.ModCtrl},
		"esc":       {Code: tea.KeyEscape},
		"enter":     {Code: tea.KeyEnter},
		"backspace": {Code: tea.KeyBackspace},
		"ctrl+q":    {Code: 'q', Mod: tea.ModCtrl},
	}
	if k, ok := special[s]; ok {
		return k
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func TestFindReplacesTheRowsSegment(t *testing.T) {
	t.Parallel()
	c := newConn(40, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	for _, k := range []string{"ctrl+f", "3", "9"} {
		tab, _ = tab.Update(key(k))
	}
	got := tab.StatusSegments()
	if len(got) != 1 || got[0] != "1 of 40 rows match" {
		t.Fatalf("segments %q", got)
	}
	tab, _ = tab.Update(key("esc"))
	if got := tab.StatusSegments(); got[0] != "1–40 of 100" {
		t.Errorf("segments after esc %q", got)
	}
}

func TestKeysMoveTheGridCursor(t *testing.T) {
	t.Parallel()
	c := newConn(40, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = tab.Update(key("j"))
	tab, _ = tab.Update(key("l"))
	if s := tab.Snapshot(); s.Row != 1 || s.Col != 1 {
		t.Errorf("cursor row %d col %d", s.Row, s.Col)
	}
	if tab.Object().Name != "users" || tab.ID() != 7 {
		t.Errorf("object %v id %d", tab.Object(), tab.ID())
	}
}
