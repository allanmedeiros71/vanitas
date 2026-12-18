package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/state"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

func ran(text string, ok bool) querytab.RanMsg {
	return querytab.RanMsg{Tab: 1, Text: text, Started: time.Now(), Elapsed: 5 * time.Millisecond, OK: ok}
}

func openStore(t *testing.T, path string) *state.Store {
	t.Helper()
	s, err := state.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func historyOf(t *testing.T, m Model, key string) []state.Entry {
	t.Helper()
	es, err := openStore(t, m.opts.Paths.State).History(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func texts(es []state.Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Text)
	}
	return strings.Join(out, "|")
}

func TestRanMsgIsRecordedWithOnlyTextTimeDurationAndOutcome(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-rec")
	m = send(m, ran("select 1", true), ran("select * from missing", false))
	es := historyOf(t, m, m.stateKey)
	if texts(es) != "select * from missing|select 1" || es[0].OK || !es[1].OK || es[1].Duration != 5*time.Millisecond || es[1].StartedAt.IsZero() {
		t.Errorf("entries %+v", es)
	}
}

func TestHistoryLimitKeepsTheNewestEntries(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-limit")
	m.opts.Settings.HistoryLimit = 2
	m = send(m, ran("select 1", true), ran("select 2", true), ran("select 3", true))
	if got := texts(historyOf(t, m, m.stateKey)); got != "select 3|select 2" {
		t.Errorf("history %q", got)
	}
}

func TestHistoryOffRecordsNothing(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-off")
	m.opts.Settings.History = false
	m = send(m, ran("select 1", true))
	if got := historyOf(t, m, m.stateKey); len(got) != 0 {
		t.Errorf("history %+v", got)
	}
	m = send(m, ctrlKey('h'))
	lines, ok := m.HistoryLines()
	if !ok || strings.Join(lines, "|") != "No history yet|History recording is off (settings: history)" {
		t.Errorf("lines %q open %v", lines, ok)
	}
}

func TestStatementsOfOneRunAreWrittenOldestFirstWhateverTheArrivalOrder(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-order")
	first := ran("select 1", true)
	second := ran("select 2", true)
	second.Started = first.Started.Add(time.Millisecond)
	_, cmd2 := edit(m, second)
	_, cmd1 := edit(m, first)
	cmd2()
	cmd1()
	if got := texts(historyOf(t, m, m.stateKey)); got != "select 2|select 1" {
		t.Errorf("history %q", got)
	}
}

func TestHistoryWithoutAConnectionSaysSo(t *testing.T) {
	t.Parallel()
	m := send(sized(newTestModel(t, testOptions(t, "vanitas")), 120, 40), ctrlKey('h'))
	if m.status != "not connected" || m.overlay != overlayNone {
		t.Errorf("status %q overlay %d", m.status, m.overlay)
	}
}

func TestCtrlHAndLeaderHOpenTheModal(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{"ctrl+h in the editor": nil, "ctrl+h in the explorer": {"alt+1"}, "leader": {"alt+1", "space", "h"}} {
		m := queryModel(t, "h-open")
		m = send(m, ran("select 1", true))
		m = presses(m, keys...)
		if name != "leader" {
			m = send(m, ctrlKey('h'))
		}
		lines, ok := m.HistoryLines()
		if !ok || len(lines) != 1 || !strings.HasSuffix(lines[0], "✓  select 1") {
			t.Errorf("%s: lines %q open %v", name, lines, ok)
		}
		if s := screen(m); !strings.Contains(s, "History — h-open") {
			t.Errorf("%s: no title:\n%s", name, s)
		}
		if m = presses(m, "esc"); m.overlay != overlayNone || m.Focused() == "" {
			t.Errorf("%s: esc left overlay %d", name, m.overlay)
		}
	}
}

func TestEnterInsertsIntoANewQueryTabWhenOnlyATableTabIsOpen(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("h-ins", ""))
	m = send(open(m, obj("public", "users")), ran("select name from teams", true))
	if titles, _ := m.Tabs(); strings.Join(titles, ",") != "users" {
		t.Fatalf("tabs %v", titles)
	}
	m = presses(send(m, ctrlKey('h')), "enter")
	titles, active := m.Tabs()
	text, _ := m.EditorText()
	if strings.Join(titles, ",") != "users,query 1" || active != 1 || text != "select name from teams" || m.Focused() != "Editor" || m.overlay != overlayNone {
		t.Errorf("tabs %v active %d text %q focus %s overlay %d", titles, active, text, m.Focused(), m.overlay)
	}
}

func TestEnterInsertsAtTheCursorOfTheLastQueryTab(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-last")
	m = paste(m, "-- x ")
	m = send(open(m, obj("public", "users")), ran("select 1", true))
	m = presses(send(m, ctrlKey('h')), "enter")
	titles, active := m.Tabs()
	text, _ := m.EditorText()
	if strings.Join(titles, ",") != "query 1,users" || active != 0 || text != "-- x select 1" {
		t.Errorf("tabs %v active %d text %q", titles, active, text)
	}
}

func TestInsertWithoutAConnectionOpensNothing(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, testOptions(t, "vanitas")).insertIntoEditor("select 1")
	if len(m.tabs) != 0 || m.status != "not connected" {
		t.Errorf("tabs %d status %q", len(m.tabs), m.status)
	}
}

func TestYCopiesTheEntry(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-copy")
	m = send(m, ran("select 7", true), ctrlKey('h'))
	m = presses(m, "y")
	if text, _ := m.Status(); text != "copied query" {
		t.Errorf("status %q", text)
	}
}

func TestDDeletesOneEntryForGood(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-del")
	m = send(m, ran("select 1", true), ran("select 2", true), ctrlKey('h'))
	m = presses(m, "d")
	if lines, _ := m.HistoryLines(); len(lines) != 1 || !strings.HasSuffix(lines[0], "select 1") {
		t.Errorf("lines %q", lines)
	}
	if got := texts(historyOf(t, m, m.stateKey)); got != "select 1" {
		t.Errorf("stored %q", got)
	}
}

func TestDeleteAllAsksAndOnlyEmptiesTheOpenConnection(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-all")
	m = send(m, ran("select 1", true), ran("select 2", true))
	other := openStore(t, m.opts.Paths.State)
	if err := other.AddHistory(context.Background(), "other", state.Entry{Text: "select 'other'", StartedAt: time.Now(), OK: true}, 10); err != nil {
		t.Fatal(err)
	}
	m = presses(send(m, ctrlKey('h')), "D")
	if s := screen(m); m.overlay != overlayConfirm || !strings.Contains(s, "Delete all history of h-all?") {
		t.Fatalf("overlay %d:\n%s", m.overlay, s)
	}
	m = presses(m, "n")
	if lines, ok := m.HistoryLines(); !ok || len(lines) != 2 || m.overlay != overlayModal {
		t.Errorf("after n: lines %q open %v overlay %d", lines, ok, m.overlay)
	}
	m = presses(m, "D", "y")
	if lines, _ := m.HistoryLines(); strings.Join(lines, "|") != "No history yet" || m.overlay != overlayModal {
		t.Errorf("after y: lines %q overlay %d", lines, m.overlay)
	}
	if got := historyOf(t, m, m.stateKey); len(got) != 0 {
		t.Errorf("stored %+v", got)
	}
	if got := texts(historyOf(t, m, "other")); got != "select 'other'" {
		t.Errorf("the other connection has %q", got)
	}
	m = presses(m, "esc")
	if m.overlay != overlayNone || m.confirming != confirmConnection {
		t.Errorf("overlay %d confirming %d", m.overlay, m.confirming)
	}
}

// seeded is a model whose state.db holds buffers and two history entries for each name.
func seeded(t *testing.T, names ...string) Model {
	t.Helper()
	m := newTestModel(t, testOptions(t, "vanitas"))
	s := openStore(t, m.opts.Paths.State)
	ctx := context.Background()
	for _, n := range names {
		if err := s.SaveBuffers(ctx, n, []state.Buffer{{Title: "query 1", Text: "select 1", Active: true}}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{"select 1", "select 2"} {
			if err := s.AddHistory(ctx, n, state.Entry{Text: q, StartedAt: time.Now(), OK: true}, 10); err != nil {
				t.Fatal(err)
			}
		}
	}
	return m
}

func rowsOf(t *testing.T, m Model, key string) (bufs, hist int) {
	t.Helper()
	s := openStore(t, m.opts.Paths.State)
	b, err := s.LoadBuffers(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.History(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	return len(b), len(h)
}

func TestDeletingAConnectionForgetsItsHistoryAndBuffers(t *testing.T) {
	t.Parallel()
	m := seeded(t, "notes", "other")
	m, cmd := m.onDeleted(deletedMsg{name: "notes"})
	m = runCmd(m, cmd)
	if b, h := rowsOf(t, m, "notes"); b != 0 || h != 0 {
		t.Errorf("notes keeps %d buffers, %d entries", b, h)
	}
	if b, h := rowsOf(t, m, "other"); b != 1 || h != 2 {
		t.Errorf("other has %d buffers, %d entries", b, h)
	}
	if _, cmd := m.onDeleted(deletedMsg{name: "x", err: errors.New("boom")}); cmd != nil {
		t.Error("a failed delete must forget nothing")
	}
}

func TestDeletingTheOpenConnectionStopsTheSessionWritingUnderItsName(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-gone")
	key := m.stateKey
	m, _ = edit(m, ran("select queued", true)) // queued, not yet written
	m = paste(m, "select 1")
	m = send(m, deletedMsg{name: key})
	if m.stateKey != "" {
		t.Fatalf("state key %q after deleting the open connection", m.stateKey)
	}
	m = send(m, ran("select after", true), persistTickMsg{gen: m.persistGen})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if b, h := rowsOf(t, m, key); b != 0 || h != 0 {
		t.Errorf("state.db keeps %d buffers, %d entries for the deleted connection", b, h)
	}
}

func TestRenamingAConnectionMovesItsHistoryAndBuffers(t *testing.T) {
	t.Parallel()
	m := seeded(t, "notes")
	m = send(m, connSavedMsg{name: "notes2", oldName: "notes"})
	if b, h := rowsOf(t, m, "notes2"); b != 1 || h != 2 {
		t.Errorf("notes2 has %d buffers, %d entries", b, h)
	}
	if b, h := rowsOf(t, m, "notes"); b != 0 || h != 0 {
		t.Errorf("notes keeps %d buffers, %d entries", b, h)
	}
}

func TestRenamingTheOpenConnectionFollowsItsKey(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "h-rn")
	old := m.stateKey
	m = send(m, ran("select 1", true))
	m = paste(m, "select 9")
	m = send(m, connSavedMsg{name: "h-rn2", oldName: old})
	if m.stateKey != "h-rn2" {
		t.Fatalf("state key %q", m.stateKey)
	}
	if got := texts(historyOf(t, m, "h-rn2")); got != "select 1" {
		t.Errorf("history under the new name %q", got)
	}
	if b, h := rowsOf(t, m, old); b != 0 || h != 0 {
		t.Errorf("the old name keeps %d buffers, %d entries", b, h)
	}
	bufs := savedBuffers(t, m)
	if len(bufs) != 1 || bufs[0].Text != "select 9" {
		t.Errorf("buffers under the new name %+v", bufs)
	}
	m = send(m, ctrlKey('h'))
	if lines, ok := m.HistoryLines(); !ok || len(lines) != 1 {
		t.Errorf("the history is not listed after the rename: %q", lines)
	}
}

func TestRenamingWithoutAStateFileCreatesNone(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, testOptions(t, "vanitas"))
	m = send(m, connSavedMsg{name: "b", oldName: "a"})
	if _, err := os.Stat(m.opts.Paths.State); !os.IsNotExist(err) {
		t.Errorf("state.db after a rename: %v", err)
	}
}

func TestAFailedSaveMovesNothing(t *testing.T) {
	t.Parallel()
	m := seeded(t, "notes")
	next, cmd := m.onConnSaved(connSavedMsg{name: "notes2", oldName: "notes", err: errors.New("bad name")})
	if cmd != nil || next.stateKey != m.stateKey {
		t.Error("a failed save must not rename anything")
	}
	if b, h := rowsOf(t, m, "notes"); b != 1 || h != 2 {
		t.Errorf("notes has %d buffers, %d entries", b, h)
	}
	if _, cmd := m.onConnSaved(connSavedMsg{name: "notes", oldName: "notes"}); cmd != nil {
		t.Error("keeping the name must move nothing")
	}
	if _, cmd := m.onConnSaved(connSavedMsg{name: "new"}); cmd != nil {
		t.Error("a new connection has nothing to move")
	}
}
