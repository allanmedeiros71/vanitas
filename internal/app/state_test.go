package app

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/state"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

func TestStateKey(t *testing.T) {
	t.Parallel()
	abs, err := filepath.Abs("./seed.db")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		c    conn.Connection
		want string
	}{
		{"saved", conn.Connection{Name: "notes", Driver: "sqlite", Path: "x.db"}, "notes"},
		{"sqlite file", conn.Connection{Name: "./seed.db", Driver: "sqlite", Path: "./seed.db", Temporary: true}, abs},
		{"postgres without the password", conn.Connection{Driver: "postgres", User: "u", Host: "db.example", Port: 5433, Database: "app", Temporary: true}, "postgres://u@db.example:5433/app"},
		{"mysql defaults", conn.Connection{Driver: "mysql", User: "u", Host: "h", Database: "app", Temporary: true}, "mysql://u@h:3306/app"},
		{"no host, no user", conn.Connection{Driver: "postgres", Database: "app", Temporary: true}, "postgres://localhost:5432/app"},
	} {
		if got := stateKey(tc.c); got != tc.want {
			t.Errorf("%s: key %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStateKeyOfAParsedURLNeverHoldsThePassword(t *testing.T) {
	t.Parallel()
	tg, err := conn.ParseTarget("postgres://u:secret@db.example:5433/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := stateKey(tg.Conn); got != "postgres://u@db.example:5433/app" {
		t.Fatalf("key %q", got)
	}
}

// edit feeds msg to m without running the commands: the debounce tick would sleep for a second.
func edit(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func paste(m Model, text string) Model {
	m, _ = edit(m, tea.PasteMsg{Content: text})
	return m
}

func tick(t *testing.T, m Model, gen int) Model {
	t.Helper()
	return send(m, persistTickMsg{gen: gen})
}

func savedBuffers(t *testing.T, m Model) []state.Buffer {
	t.Helper()
	s, err := state.Open(context.Background(), m.opts.Paths.State)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	bufs, err := s.LoadBuffers(context.Background(), m.stateKey)
	if err != nil {
		t.Fatal(err)
	}
	return bufs
}

func TestConnectingCreatesNoStateFile(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("st-nofile", ""))
	if _, err := os.Stat(m.opts.Paths.State); !os.IsNotExist(err) {
		t.Fatalf("state.db after connecting: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.opts.Paths.State); !os.IsNotExist(err) {
		t.Fatalf("state.db after closing without tabs: %v", err)
	}
}

func TestEditsSaveOnlyOnTheLatestTick(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-debounce")
	if got := savedBuffers(t, m); len(got) != 1 || got[0].Text != "" {
		t.Fatalf("after opening the tab: %+v", got)
	}
	m = paste(m, "select 1")
	first := m.persistGen
	m = paste(m, "\nfrom t")
	if m.persistGen <= first {
		t.Fatalf("generation %d after %d", m.persistGen, first)
	}
	m = tick(t, m, first)
	if got := savedBuffers(t, m); got[0].Text != "" {
		t.Fatalf("a stale tick saved %q", got[0].Text)
	}
	m = tick(t, m, m.persistGen)
	got := savedBuffers(t, m)
	if len(got) != 1 || got[0].Text != "select 1\nfrom t" || got[0].Line != 1 || got[0].Col != 6 || !got[0].Active {
		t.Fatalf("saved %+v", got)
	}
}

func TestSavedTabsKeepOrderAndTheActiveOne(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-order")
	m = paste(m, "one")
	m, _ = edit(m, ctrlKey('t'))
	m = paste(m, "two")
	m = tick(t, m, m.persistGen)
	got := savedBuffers(t, m)
	if len(got) != 2 || got[0].Text != "one" || got[1].Text != "two" || got[0].Active || !got[1].Active || got[1].Title != "query 2" {
		t.Fatalf("saved %+v", got)
	}
}

func TestDisconnectSavesTheTextTypedJustBefore(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-disc")
	key := m.stateKey
	m = paste(m, "select 'just typed'")
	m = presses(m, "alt+3", "space", "x")
	if m.stateKey != "" {
		t.Fatalf("key %q after disconnecting", m.stateKey)
	}
	m.stateKey = key
	if got := savedBuffers(t, m); len(got) != 1 || got[0].Text != "select 'just typed'" {
		t.Fatalf("saved %+v", got)
	}
}

func TestSwitchSavesTheOldTabsAndRestoresTheNewOnes(t *testing.T) {
	// not parallel: it compares the process-wide count of open sessions, which parallel tests change

	m := send(started(t, tabTarget("st-sw1", "one")), ctrlKey('t'))
	oldKey := m.stateKey
	m = paste(m, "select 'in the old one'")
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "st-sw2", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("st-sw2", "two"), name: "st-sw2", conn: c, info: c.ServerInfo()})
	if m.stateKey == oldKey || len(m.tabs) != 0 {
		t.Fatalf("key %q tabs %d after the switch", m.stateKey, len(m.tabs))
	}
	newKey := m.stateKey
	m.stateKey = oldKey
	if got := savedBuffers(t, m); len(got) != 1 || got[0].Text != "select 'in the old one'" {
		t.Fatalf("saved %+v", got)
	}
	m.stateKey = newKey
	// back to the first connection: its tab comes back, nothing runs
	before := querytab.OpenSessions()
	c1, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "st-sw1", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("st-sw1", "one"), name: "st-sw1", conn: c1, info: c1.ServerInfo()})
	if text, ok := m.EditorText(); !ok || text != "select 'in the old one'" {
		t.Fatalf("restored %q %v", text, ok)
	}
	if querytab.OpenSessions() != before {
		t.Fatalf("restoring opened a session: %d, was %d", querytab.OpenSessions(), before)
	}
}

func TestReconnectingToTheSameKeySavesBeforeItRestores(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-same")
	m = paste(m, "select 'typed before the reconnect'")
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "st-same", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("st-same", ""), name: "st-same", conn: c, info: c.ServerInfo()})
	if text, _ := m.EditorText(); text != "select 'typed before the reconnect'" {
		t.Fatalf("restored %q", text)
	}
}

func TestRestoredTabsStartInNormalEmptyOnesToo(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-vim")
	m = paste(m, "select 1")
	m, _ = edit(m, ctrlKey('t'))
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "st-vim", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("st-vim", ""), name: "st-vim", conn: c, info: c.ServerInfo()})
	if len(m.tabs) != 2 {
		t.Fatalf("restored %d tabs", len(m.tabs))
	}
	for i, tab := range m.tabs {
		if got := tab.q.Editor().Mode(); got != editor.ModeNormal {
			t.Errorf("restored tab %d in %v", i, got)
		}
	}
}

func TestClosingTheLastQueryTabAndQuittingForgetsTheBuffer(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-forget")
	m = paste(m, "select 1")
	m = tick(t, m, m.persistGen)
	if got := savedBuffers(t, m); len(got) != 1 {
		t.Fatalf("saved %+v", got)
	}
	m = presses(m, "alt+3", "X")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if got := savedBuffers(t, m); len(got) != 0 {
		t.Fatalf("still saved %+v", got)
	}
}

func TestExitFlushesTheLastEdit(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-exit")
	m = paste(m, "select 'last second'")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if got := savedBuffers(t, m); len(got) != 1 || got[0].Text != "select 'last second'" {
		t.Fatalf("saved %+v", got)
	}
}

func TestTableTabActiveSavesTheLastQueryTabAsActive(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-table")
	m = paste(m, "select 1")
	m = open(m, obj("public", "users"))
	got := m.snapshot()
	if len(got) != 1 || !got[0].Active {
		t.Fatalf("snapshot %+v", got)
	}
}

func TestACorruptStateFileIsReportedAndLeftUntouched(t *testing.T) {
	// not parallel: it compares the process-wide count of open sessions, which parallel tests change

	tg := tabTarget("st-corrupt", "")
	opts := testOptions(t, "vanitas")
	opts.Start.Target = &tg
	if err := os.WriteFile(opts.Paths.State, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := sized(newTestModel(t, opts), 120, 40)
	m = runCmd(m, m.Init())
	if !strings.Contains(screen(m), "could not open state.db") {
		t.Fatalf("no warning:\n%s", screen(m))
	}
	if strings.Contains(screen(m), "state.db: state.db") {
		t.Fatalf("the prefix was not stripped:\n%s", screen(m))
	}
	before := querytab.OpenSessions()
	m = send(m, ctrlKey('t'))
	m = paste(m, "select 1")
	m = tick(t, m, m.persistGen)
	if titles, _ := m.Tabs(); len(titles) != 1 {
		t.Fatalf("tabs %v", titles)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(opts.Paths.State)
	if err != nil || string(got) != "not a database" {
		t.Fatalf("state.db is now %q (%v)", got, err)
	}
	if querytab.OpenSessions() != before {
		t.Fatalf("sessions %d, was %d", querytab.OpenSessions(), before)
	}
}

func TestAHolderWithoutAPathAndANilHolderDoNothing(t *testing.T) {
	t.Parallel()
	var h *stateHolder
	if s, err := h.get(true); s != nil || err != nil {
		t.Fatalf("nil holder: %v %v", s, err)
	}
	h.close()
	if h.fail(fmt.Errorf("x")) != nil || h.saveCmd("k", nil) != nil || h.restoreCmd("k") != nil {
		t.Fatal("a nil holder produced work")
	}
	h = &stateHolder{}
	if s, err := h.get(true); s != nil || err != nil {
		t.Fatalf("holder without path: %v %v", s, err)
	}
}

func TestAClosedHolderIsNotReopened(t *testing.T) {
	t.Parallel()
	h := &stateHolder{path: t.TempDir() + "/state.db"}
	if s, err := h.get(true); s == nil || err != nil {
		t.Fatalf("open: %v %v", s, err)
	}
	h.close()
	if s, err := h.get(true); s != nil || err != nil {
		t.Fatalf("after close: %v %v", s, err)
	}
}

func TestAFailureIsReportedOnce(t *testing.T) {
	t.Parallel()
	h := &stateHolder{}
	if _, ok := h.fail(fmt.Errorf("state.db: boom")).(stateErrMsg); !ok {
		t.Fatal("the first failure was not reported")
	}
	if h.fail(fmt.Errorf("state.db: boom")) != nil {
		t.Fatal("the second failure was reported again")
	}
}

// logRecorder keeps every slog record so a test can look for text that must never be logged.
type logRecorder struct {
	mu   sync.Mutex
	logs []string
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *logRecorder) Handle(_ context.Context, rec slog.Record) error {
	line := rec.Message
	rec.Attrs(func(a slog.Attr) bool {
		line += " " + a.Key + "=" + a.Value.String()
		return true
	})
	r.mu.Lock()
	r.logs = append(r.logs, line)
	r.mu.Unlock()
	return nil
}
func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *logRecorder) WithGroup(string) slog.Handler      { return r }

// withFile gives the active query tab a file, as opening one does, without touching the text. The
// tabs are cloned so the model the test came from keeps its own.
func withFile(m Model, path string) Model {
	m.tabs = slices.Clone(m.tabs)
	m.tabs[m.activeTab].q = m.tabs[m.activeTab].q.WithFile(path)
	return m
}

// startedWithState starts the app on tg with state.db already holding bufs for it.
func startedWithState(t *testing.T, tg conn.Target, bufs []state.Buffer) Model {
	t.Helper()
	opts := testOptions(t, "vanitas")
	opts.Start.Target = &tg
	s, err := state.Open(context.Background(), opts.Paths.State)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBuffers(context.Background(), stateKey(tg.Conn), bufs); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	m := sized(newTestModel(t, opts), 120, 40)
	return runCmd(m, m.Init())
}

func TestANewPathAloneSchedulesASaveAndClosingTheTabRemovesTheRow(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "st-path")
	m = paste(m, "select 1")
	m = tick(t, m, m.persistGen)
	gen := m.persistGen
	next := withFile(m, "/work/report.sql")
	updated, cmd := next.afterUpdate(m, nil, nil)
	next = updated.(Model)
	if next.persistGen != gen+1 || cmd == nil {
		t.Fatalf("generation %d after %d, cmd %v", next.persistGen, gen, cmd)
	}
	if got := savedBuffers(t, next); got[0].Path != "" {
		t.Fatalf("saved before the tick: %+v", got)
	}
	next = tick(t, next, next.persistGen)
	got := savedBuffers(t, next)
	if len(got) != 1 || got[0].Path != "/work/report.sql" || got[0].Title != "report.sql" || got[0].Text != "select 1" {
		t.Fatalf("saved %+v", got)
	}
	next = presses(next, "alt+3", "X")
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if got := savedBuffers(t, next); len(got) != 0 {
		t.Fatalf("still saved %+v", got)
	}
}

func TestARestoredTabKeepsItsFileWithoutReadingIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	other := filepath.Join(dir, "other.sql")
	if err := os.WriteFile(other, []byte("not the buffer"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(other, past, past); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"existing": other,
		"missing":  filepath.Join(dir, "gone.sql"),
	} {
		m := startedWithState(t, tabTarget("st-file-"+name, ""), []state.Buffer{
			{Title: "query 1", Text: "select 'saved'", Path: path, Active: true},
		})
		titles, _ := m.Tabs()
		if len(titles) != 1 || titles[0] != filepath.Base(path) {
			t.Fatalf("%s: tabs %v", name, titles)
		}
		if text, _ := m.EditorText(); text != "select 'saved'" {
			t.Errorf("%s: editor %q", name, text)
		}
		if got := m.snapshot(); got[0].Path != path {
			t.Errorf("%s: snapshot path %q", name, got[0].Path)
		}
	}
	if got, _ := os.ReadFile(other); string(got) != "not the buffer" {
		t.Errorf("file content %q", got)
	}
	if fi, err := os.Stat(other); err != nil || !fi.ModTime().Equal(past) {
		t.Errorf("file mtime %v, %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.sql")); !os.IsNotExist(err) {
		t.Errorf("the missing file was created: %v", err)
	}
}

func TestAnEscapeInARestoredPathIsDrawnEscaped(t *testing.T) {
	t.Parallel()
	m := startedWithState(t, tabTarget("st-esc", ""), []state.Buffer{
		{Title: "query 1", Path: "/work/a\x1b]52;c;x.sql", Active: true},
	})
	if raw := m.View().Content; strings.Contains(raw, "\x1b]52") {
		t.Fatalf("the screen holds a raw OSC 52:\n%q", raw)
	}
}

func TestAVersion1StateDBWithoutBuffersIsReportedAndTabsStillOpen(t *testing.T) {
	t.Parallel()
	tg := tabTarget("st-v1", "")
	opts := testOptions(t, "vanitas")
	opts.Start.Target = &tg
	raw, err := sql.Open("sqlite", opts.Paths.State)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE history (id INTEGER)", "PRAGMA user_version = 1"} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	m := sized(newTestModel(t, opts), 120, 40)
	m = runCmd(m, m.Init())
	if !strings.Contains(screen(m), "could not open state.db") {
		t.Fatalf("no warning:\n%s", screen(m))
	}
	m = send(m, ctrlKey('t'))
	m = paste(m, "select 1")
	m = tick(t, m, m.persistGen)
	if titles, _ := m.Tabs(); len(titles) != 1 {
		t.Fatalf("tabs %v", titles)
	}
	if strings.Count(m.status, "could not open state.db") > 1 {
		t.Fatalf("status %q", m.status)
	}
}

// Not parallel: it replaces the default logger, and the parallel tests only start after it ends.
func TestNothingSensitiveReachesTheDebugLog(t *testing.T) {
	rec := &logRecorder{}
	old := slog.Default()
	slog.SetDefault(slog.New(rec))
	t.Cleanup(func() { slog.SetDefault(old) })

	m := queryModel(t, "st-log")
	m = withFile(m, "/work/zz-path-zz.sql")
	m = paste(m, "select 'zz-secret-sql-zz'")
	m = send(m, ctrlKey('r'))
	m = tick(t, m, m.persistGen)
	m = paste(m, "\n-- select sleep(30) zz-second-zz")
	m = send(m, ctrlKey('c'))
	m = tick(t, m, m.persistGen)
	// a reconnect saves the tabs and restores them
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "st-log", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("st-log", ""), name: "st-log", conn: c, info: c.ServerInfo()})
	if text, _ := m.EditorText(); !strings.Contains(text, "zz-secret-sql-zz") {
		t.Fatalf("restored %q", text)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.logs) == 0 {
		t.Fatal("the logRecorder saw no record: the test checks nothing")
	}
	for _, l := range rec.logs {
		for _, bad := range []string{"zz-secret-sql-zz", "zz-second-zz", "zz-path-zz"} {
			if strings.Contains(l, bad) {
				t.Errorf("the log holds %q: %s", bad, l)
			}
		}
	}
}
