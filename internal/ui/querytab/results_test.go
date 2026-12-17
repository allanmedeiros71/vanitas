package querytab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
)

// log records what the fake session did, in order.
type log struct {
	mu sync.Mutex
	ev []string
}

func (l *log) add(s string) {
	l.mu.Lock()
	l.ev = append(l.ev, s)
	l.mu.Unlock()
}

func (l *log) events() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.ev)
}

// logRows delivers n rows and logs Next and Close.
type logRows struct {
	log    *log
	name   string
	cols   []db.Column
	n      int
	closed bool
}

func (r *logRows) Columns() []db.Column { return r.cols }

func (r *logRows) Next(_ context.Context, n int) ([][]db.Value, error) {
	r.log.add("next " + r.name + " " + strconv.Itoa(n))
	if r.n == 0 {
		return nil, io.EOF
	}
	k := min(n, r.n)
	out := make([][]db.Value, k)
	for i := range out {
		out[i] = []db.Value{{Text: strconv.Itoa(i)}}
	}
	r.n -= k
	return out, nil
}

func (r *logRows) Close() error { r.log.add("close " + r.name); r.closed = true; return nil }

// scripted runs a statement by its first word: select N rows | create | insert | fail.
func scripted(l *log, rows map[string]int) func(context.Context, string) (db.Result, error) {
	return func(_ context.Context, sql string) (db.Result, error) {
		l.add("run " + sql)
		switch {
		case strings.HasPrefix(sql, "fail"):
			return db.Result{}, errors.New("no such table: missing_table")
		case strings.HasPrefix(sql, "create"):
			return db.Result{}, nil
		case strings.HasPrefix(sql, "insert"):
			return db.Result{RowsAffected: 2}, nil
		}
		return db.Result{Rows: &logRows{log: l, name: sql, cols: []db.Column{{Name: "id"}}, n: rows[sql]}}, nil
	}
}

func listTab(t *testing.T, l *log, rows map[string]int, text string) Model {
	t.Helper()
	sess := &fakeSession{run: scripted(l, rows)}
	return typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, text)
}

func runAll(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m, cmd := m.RunAll()
	return finish(t, m, cmd)
}

func viewText(m Model) string { return ansi.Strip(m.View(100, 30, PaneResults)) }

func TestRunAllGivesResultsAndASummary(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 2, "select 2": 3},
		"select 1; create table t (id int); insert into t values (1), (2); select 2;")
	m, cmd := runAll(t, m)
	if cmd != nil {
		t.Error("no error, no status")
	}
	if v := viewText(m); !strings.Contains(v, "1 result 1  2 result 2  3 summary") ||
		!strings.Contains(v, "ran 4 of 4 statements") || !strings.Contains(v, "insert into t values (1), (2)  2 rows affected · ") {
		t.Errorf("view:\n%s", v)
	}
	if _, ok := m.Snapshot(); ok {
		t.Error("the summary is active, it has no grid")
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "ran 4 of 4 statements · ") {
		t.Errorf("segments %v", seg)
	}
	if m.HasResult(4) || m.HasResult(0) || !m.HasResult(3) {
		t.Error("HasResult")
	}
	m = m.SelectResult(2)
	if snap, ok := m.Snapshot(); !ok || len(snap.Rows) != 3 {
		t.Errorf("result 2: %v %d", ok, len(snap.Rows))
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "3 rows · ") {
		t.Errorf("segments %v", seg)
	}
	m = m.SelectResult(9)
	if snap, _ := m.Snapshot(); len(snap.Rows) != 3 {
		t.Error("a missing sub-tab must not change the active one")
	}
	m.CloseWait(time.Second)
}

func TestRunAllStopsAtTheFirstError(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1, "select 3": 1}, "select 1; fail it; select 3;")
	m, cmd := runAll(t, m)
	if s := statusOf(t, cmd); !s.Error || !strings.Contains(s.Text, "no such table: missing_table") {
		t.Errorf("status %+v", s)
	}
	v := viewText(m)
	for _, want := range []string{"1 result 1  2 summary", "ran 2 of 3 statements", "2. fail it  no such table: missing_table"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "3 result") || slices.Contains(l.events(), "run select 3") {
		t.Errorf("the third statement ran or shows:\n%s", v)
	}
	m.CloseWait(time.Second)
}

func TestRunAllErrorReplacesThePreviousResults(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1}, "select 1; select 1;")
	m, _ = runAll(t, m)
	m = m.WithEditor(m.Editor().SetText("fail a; select 1;"))
	m, _ = runAll(t, m)
	if v := viewText(m); !strings.Contains(v, "ran 1 of 2 statements") || strings.Contains(v, "result 1") {
		t.Errorf("view:\n%s", v)
	}
	m.CloseWait(time.Second)
}

func TestRunAllTwoSelectsHaveNoSummary(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1, "select 2": 1}, "select 1; select 2;")
	m, _ = runAll(t, m)
	v := viewText(m)
	if !strings.Contains(v, "1 result 1  2 result 2") || strings.Contains(v, "summary") {
		t.Errorf("view:\n%s", v)
	}
	if snap, ok := m.Snapshot(); !ok || len(snap.Rows) != 1 {
		t.Error("the first result is active")
	}
	m.CloseWait(time.Second)
}

func TestSingleStatementHasNoSubTabLine(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1}, "select 1;")
	m, _ = runAll(t, m)
	if v := viewText(m); strings.Contains(v, "result 1") || strings.Contains(v, "summary") {
		t.Errorf("view:\n%s", v)
	}
	if m.HasResult(1) {
		t.Error("one sub-tab cannot be selected by number")
	}
	m.CloseWait(time.Second)
}

func TestSummaryLineIsOneLineOfSixtyRunesAndSafe(t *testing.T) {
	t.Parallel()
	long := "update t set a = '" + strings.Repeat("é", 70) + "'"
	got := summaryLine(1, outcome{stmt: "select  1\n  from\tdual", affected: 0})
	if !strings.HasPrefix(got, "1. select 1 from dual  0 rows affected · ") {
		t.Errorf("line %q", got)
	}
	line := summaryLine(2, outcome{stmt: long, affected: 1})
	want := "2. " + string([]rune(long)[:60]) + "  1 row affected · "
	if !strings.HasPrefix(line, want) {
		t.Errorf("line %q", line)
	}
	esc := summaryLine(3, outcome{stmt: "select '\x1b]0;x\x07'", err: errors.New("bad \x1b[2J\nthing")})
	if strings.ContainsAny(esc, "\x1b\x07\n") || !strings.Contains(esc, `\x1b]0;x\x07`) {
		t.Errorf("unsafe summary line %q", esc)
	}
	if rows := summaryLine(4, outcome{stmt: "select 1", isRows: true, rows: make([][]db.Value, 1000), truncated: true}); !strings.Contains(rows, "1000+ rows · ") {
		t.Errorf("line %q", rows)
	}
	if rows := summaryLine(5, outcome{stmt: "select 1", isRows: true, rows: make([][]db.Value, 1)}); !strings.Contains(rows, "1 row · ") {
		t.Errorf("line %q", rows)
	}
}

func TestSummaryIsCutAtThePanelHeight(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, nil, "create a; create b; create c; create d; create e; create f;")
	m, _ = runAll(t, m)
	v := ansi.Strip(m.View(80, 8, PaneResults))
	if strings.Contains(v, "ran 6 of 6 statements") || !strings.Contains(v, "1. create a") {
		t.Errorf("view:\n%s", v)
	}
	m.CloseWait(time.Second)
}

// key presses the grid key s in the results and feeds back what it asks for.
func key(t *testing.T, m Model, s string) (Model, tea.Cmd) {
	t.Helper()
	k := tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	if !m.ResultsCaptures(k) {
		t.Fatalf("the grid does not take %q", s)
	}
	return m.ResultsUpdate(k)
}

// msgsOf runs cmd and returns the messages it produces, batches flattened.
func msgsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, msgsOf(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestStreamingLoadsOneThousandRowsAtATime(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 2500}, "select 1")
	m, _ = runAll(t, m)
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "1000+ rows · ") {
		t.Fatalf("segments %v", seg)
	}
	m, cmd := key(t, m, "G")
	if !m.Loading() {
		t.Fatal("the cursor on the last row must start a load")
	}
	if _, again := key(t, m, "G"); again != nil {
		t.Error("a second load must not start while one is pending")
	}
	var more tea.Msg
	for _, msg := range msgsOf(cmd) {
		if _, ok := msg.(moreMsg); ok {
			more = msg
		}
	}
	if more == nil {
		t.Fatal("no moreMsg")
	}
	m, _ = m.Update(more)
	if seg := m.StatusSegments(); m.Loading() || len(seg) != 1 || !strings.HasPrefix(seg[0], "2000+ rows · ") {
		t.Fatalf("loading %v segments %v", m.Loading(), seg)
	}
	if snap, _ := m.Snapshot(); len(snap.Rows) != 2000 || snap.Row != 999 {
		t.Errorf("rows %d row %d", len(snap.Rows), snap.Row)
	}
	m, cmd = key(t, m, "G")
	for _, msg := range msgsOf(cmd) {
		m, _ = m.Update(msg)
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "2500 rows · ") {
		t.Errorf("segments %v", seg)
	}
	if ev := l.events(); ev[len(ev)-1] != "close select 1" || slices.Index(ev, "next select 1 1000") < 0 {
		t.Errorf("events %v", ev)
	}
	if _, cmd = key(t, m, "G"); cmd != nil {
		t.Error("nothing left to load")
	}
	m.CloseWait(time.Second)
}

func TestStreamingExactBatchEndsWithAnEmptyRead(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1000}, "select 1")
	m, _ = runAll(t, m)
	m, cmd := key(t, m, "G")
	for _, msg := range msgsOf(cmd) {
		m, _ = m.Update(msg)
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "1000 rows · ") {
		t.Errorf("segments %v", seg)
	}
	m.CloseWait(time.Second)
}

func TestStaleMoreIsDropped(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 2500}, "select 1")
	m, _ = runAll(t, m)
	m, _ = key(t, m, "G")
	next, cmd := m.Update(moreMsg{tab: 1, seq: m.seq + 1})
	if cmd != nil || !next.Loading() {
		t.Error("a batch of an older run must be dropped")
	}
	idle, _ := listTab(t, l, nil, "").Update(moreMsg{tab: 1})
	if idle.Loading() {
		t.Error("a batch nobody asked for must be dropped")
	}
	m.CloseWait(time.Second)
}

func TestStreamingError(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 2500}, "select 1")
	m, _ = runAll(t, m)
	m, _ = key(t, m, "G")
	m, cmd := m.Update(moreMsg{tab: 1, seq: m.seq, eof: true, err: errors.New("lost connection")})
	if s := statusOf(t, cmd); !s.Error || s.Text != "lost connection" {
		t.Errorf("status %+v", s)
	}
	if seg := m.StatusSegments(); m.Loading() || len(seg) != 1 || !strings.HasPrefix(seg[0], "1000+ rows · ") {
		t.Errorf("loading %v segments %v", m.Loading(), seg)
	}
	m.CloseWait(time.Second)
}

func TestFirstResultOfAListIsCutAndClosedBeforeTheNextStatement(t *testing.T) {
	t.Parallel()
	l := &log{}
	sess := &fakeSession{run: scripted(l, map[string]int{"select 1": 1500, "select 2": 5})}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1; select 2;")
	m, _ = runAll(t, m)
	ev := l.events()
	i, j, k := slices.Index(ev, "close select 1"), slices.Index(ev, "run select 2"), slices.Index(ev, "next select 1 1000")
	if k < 0 || i < k || j < i {
		t.Errorf("events %v", ev)
	}
	if sess.cancelled.Load() != 1 {
		t.Errorf("session cancels %d", sess.cancelled.Load())
	}
	m = m.SelectResult(1)
	if snap, _ := m.Snapshot(); len(snap.Rows) != 1000 {
		t.Errorf("rows %d", len(snap.Rows))
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "1000+ rows · ") {
		t.Errorf("segments %v", seg)
	}
	if _, cmd := key(t, m, "G"); cmd != nil || m.Loading() {
		t.Error("a cut result does not load more")
	}
	m.CloseWait(time.Second)
}

func TestRunWithASelectionRunsEveryStatement(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1, "select 2": 1}, "select 1; select 2;")
	ed := m.Editor()
	ed = ed.SetCursor(ed.Cursor())
	for range len("select 1; select 2;") {
		ed, _ = ed.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	}
	m = m.WithEditor(ed)
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	if !strings.Contains(viewText(m), "1 result 1  2 result 2") || !slices.Contains(l.events(), "run select 2") {
		t.Errorf("events %v\n%s", l.events(), viewText(m))
	}
	m.CloseWait(time.Second)
}

func TestRunAllNothingToRunAndBusy(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, nil, " -- just a comment")
	if _, cmd := m.RunAll(); statusOf(t, cmd).Text != "nothing to run" {
		t.Error("nothing to run")
	}
	m = listTab(t, l, map[string]int{"select 1": 1}, "select 1")
	m, _ = m.RunAll()
	if _, cmd := m.RunAll(); statusOf(t, cmd).Text != "a query is already running" {
		t.Error("a second run must be refused")
	}
	m.CloseWait(time.Second)
}

func sortMsg(col string) tea.Msg { return grid.SortMsg{Column: col} }

// sortTab runs a query whose first column has the given kind and text values; "-" is NULL.
func sortTab(t *testing.T, kind db.Kind, vals ...string) Model {
	t.Helper()
	rows := make([][]db.Value, len(vals))
	for i, v := range vals {
		rows[i] = []db.Value{{Text: v, Null: v == "-"}}
	}
	sess := &fakeSession{run: func(context.Context, string) (db.Result, error) {
		return db.Result{Rows: &sliceRows{cols: []db.Column{{Name: "id", Kind: kind}}, rows: rows}}, nil
	}}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1")
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	return m
}

type sliceRows struct {
	cols []db.Column
	rows [][]db.Value
}

func (r *sliceRows) Columns() []db.Column { return r.cols }
func (r *sliceRows) Next(context.Context, int) ([][]db.Value, error) {
	out := r.rows
	r.rows = nil
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}
func (r *sliceRows) Close() error { return nil }

// column is the text of the first column of the grid, NULL as "-".
func column(m Model) string {
	snap, _ := m.Snapshot()
	out := make([]string, len(snap.Rows))
	for i, r := range snap.Rows {
		out[i] = r[0].Full
		if r[0].Null {
			out[i] = "-"
		}
	}
	return strings.Join(out, ",")
}

// sortBy presses K or J and feeds the grid's SortMsg back, as the app does.
func sortBy(t *testing.T, m Model, k string) Model {
	t.Helper()
	m, cmd := key(t, m, k)
	for _, msg := range msgsOf(cmd) {
		m, _ = m.Update(msg)
	}
	return m
}

func TestClientSortByKind(t *testing.T) {
	t.Parallel()
	m := sortTab(t, db.KindInteger, "10", "9", "2", "-")
	if got := column(m); got != "10,9,2,-" {
		t.Fatalf("arrival %s", got)
	}
	m = sortBy(t, m, "K")
	if got := column(m); got != "2,9,10,-" {
		t.Errorf("K: %s", got)
	}
	if seg := m.StatusSegments(); len(seg) != 2 || seg[1] != "sort: id asc" {
		t.Errorf("segments %v", seg)
	}
	m = sortBy(t, m, "J")
	if got := column(m); got != "10,9,2,-" {
		t.Errorf("J: %s", got)
	}
	if seg := m.StatusSegments(); len(seg) != 2 || seg[1] != "sort: id desc" {
		t.Errorf("segments %v", seg)
	}
	m = sortBy(t, m, "J")
	if got := column(m); got != "10,9,2,-" || len(m.StatusSegments()) != 1 {
		t.Errorf("J again: %s %v", got, m.StatusSegments())
	}
	m.CloseWait(time.Second)
}

func TestClientSortRestoresTheArrivalOrder(t *testing.T) {
	t.Parallel()
	m := sortTab(t, db.KindInteger, "3", "1", "2")
	m = sortBy(t, sortBy(t, m, "K"), "K")
	if got := column(m); got != "3,1,2" {
		t.Errorf("restored: %s", got)
	}
	m.CloseWait(time.Second)
}

func TestClientSortTextAndOthers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind db.Kind
		in   []string
		asc  string
	}{
		{db.KindText, []string{"b", "a", "B", "-"}, "B,a,b,-"},
		{db.KindFloat, []string{"1.5", "abc", "-2", "-"}, "-2,1.5,abc,-"},
		{db.KindDecimal, []string{"10.50", "9.99", "x"}, "9.99,10.50,x"},
		{db.KindBool, []string{"true", "false", "t", "0"}, "false,0,true,t"},
	} {
		m := sortTab(t, tc.kind, tc.in...)
		m = sortBy(t, m, "K")
		if got := column(m); got != tc.asc {
			t.Errorf("kind %d: %s want %s", tc.kind, got, tc.asc)
		}
		m.CloseWait(time.Second)
	}
}

func TestSortIgnoresWhatItCannotSort(t *testing.T) {
	t.Parallel()
	m := sortTab(t, db.KindInteger, "2", "1")
	same, _ := m.Update(sortMsg("nope"))
	if column(same) != "2,1" {
		t.Error("an unknown column must not sort")
	}
	l := &log{}
	s := listTab(t, l, nil, "create a; create b;")
	s, _ = runAll(t, s)
	if next, _ := s.Update(sortMsg("id")); fmt.Sprint(next.subs) != fmt.Sprint(s.subs) {
		t.Error("a summary has nothing to sort")
	}
	m.CloseWait(time.Second)
	s.CloseWait(time.Second)
}

func TestRowsAppendedAfterASortAreMerged(t *testing.T) {
	t.Parallel()
	l := &log{}
	// 1,000 rows "0".."999" as text kind, then 5 more "0".."4"
	m := listTab(t, l, map[string]int{"select 1": 1005}, "select 1")
	m, _ = runAll(t, m)
	m = sortBy(t, m, "J")
	m, cmd := key(t, m, "G")
	for _, msg := range msgsOf(cmd) {
		m, _ = m.Update(msg)
	}
	snap, _ := m.Snapshot()
	if len(snap.Rows) != 1005 || snap.Rows[0][0].Full != "999" {
		t.Errorf("rows %d first %q", len(snap.Rows), snap.Rows[0][0].Full)
	}
	if seg := m.StatusSegments(); len(seg) != 2 || !strings.HasPrefix(seg[0], "1005 rows · ") || seg[1] != "sort: id desc" {
		t.Errorf("segments %v", seg)
	}
	m.CloseWait(time.Second)
}

func TestCancelHidesTheSegmentUntilTheNextResult(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1}, "select 1")
	m, _ = runAll(t, m)
	m, _ = m.Run()
	m, _ = m.Cancel()
	if len(m.StatusSegments()) != 0 {
		t.Errorf("segments %v", m.StatusSegments())
	}
	m.CloseWait(time.Second)
}
