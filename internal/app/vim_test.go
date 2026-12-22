package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

const (
	normalFooter = "enter run  i insert  / search  alt+enter run all  ctrl+c cancel  ␣ menu  ? help  alt+3 results"
	insertFooter = "ctrl+enter run  alt+enter run all  ctrl+c cancel  ctrl+h history  ctrl+p search  alt+3 results"
)

var (
	escKey      = tea.KeyPressMsg{Code: tea.KeyEscape}
	enterKey    = tea.KeyPressMsg{Code: tea.KeyEnter}
	altEnterKey = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	shiftTabKey = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	altOne      = press("alt+1")
)

// normalModel is a query tab in NORMAL holding text, the cursor on the first character.
func normalModel(t *testing.T, name, text string) Model {
	t.Helper()
	m := send(queryModel(t, name), tea.PasteMsg{Content: text}, escKey)
	return presses(m, "g", "g", "0")
}

func statusOf(m Model) string {
	s, _ := m.Status()
	return s
}

func modeOf(m Model) editor.Mode {
	q, _, _ := m.activeQuery()
	return q.Editor().Mode()
}

func textOf(m Model) string {
	text, _ := m.EditorText()
	return text
}

func TestStatusBarShowsTheMode(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "v-status")
	for _, step := range []struct {
		keys []tea.Msg
		want string
	}{
		{nil, "INSERT"},
		{[]tea.Msg{escKey}, "NORMAL"},
		{[]tea.Msg{press("v")}, "VISUAL"},
		{[]tea.Msg{escKey, press("V")}, "V-LINE"},
	} {
		m = send(m, step.keys...)
		if got := statusOf(m); got != step.want {
			t.Errorf("status %q, want %q", got, step.want)
		}
	}
	m = send(m, escKey, press("i"), tea.PasteMsg{Content: "select 1"}, escKey, enterKey)
	waitFor(t, "the rows", func() bool { return !m.QueryRunning() })
	if got := statusOf(m); !strings.HasPrefix(got, "NORMAL · ") || !strings.Contains(got, "3 rows") {
		t.Errorf("status after a run %q", got)
	}
	m = presses(m, "alt+3")
	if got := statusOf(m); strings.Contains(got, "NORMAL") {
		t.Errorf("status with the results focused %q", got)
	}
}

func TestPlainEditorWhenVimModeIsOff(t *testing.T) {
	t.Parallel()
	opts := testOptions(t, "vanitas")
	opts.Settings.VimMode = false
	tg := tabTarget("v-off", "")
	opts.Start.Target = &tg
	m := sized(newTestModel(t, opts), 120, 40)
	m = send(runCmd(m, m.Init()), ctrlKey('t'))
	m = send(m, tea.PasteMsg{Content: "select 1"}, escKey)
	m = presses(m, "x")
	if got := statusOf(m); got != "" {
		t.Errorf("status %q", got)
	}
	if got := textOf(m); got != "select 1x" {
		t.Errorf("text %q", got)
	}
	if got := footerText(m); got != insertFooter {
		t.Errorf("footer %q", got)
	}
	m = presses(m, "alt+3", "?")
	lines := strings.Join(m.HelpLines(), "\n")
	if !strings.Contains(lines, "Editor") || strings.Contains(lines, "Normal") || strings.Contains(lines, "Insert\n") {
		t.Errorf("help %q", lines)
	}
}

func TestEditorFooterFollowsTheMode(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "v-footer")
	if got := footerText(m); got != insertFooter {
		t.Errorf("INSERT footer %q", got)
	}
	for _, keys := range [][]tea.Msg{{escKey}, {press("v")}, {escKey, press("V")}} {
		m = send(m, keys...)
		if got := footerText(m); got != normalFooter {
			t.Errorf("%v footer %q", modeOf(m), got)
		}
	}
}

func TestNormalKeysReachTheApp(t *testing.T) {
	t.Parallel()
	m := normalModel(t, "v-app", "SELECT 1")
	m = send(m, ctrlKey('t'), escKey)
	m = presses(m, "[")
	if _, active := m.Tabs(); active != 0 {
		t.Fatalf("[ left tab %d active", active)
	}
	m = presses(m, "]")
	if _, active := m.Tabs(); active != 1 {
		t.Fatalf("] left tab %d active", active)
	}
	m = presses(m, "[", "X")
	if len(m.tabs) != 2 || textOf(m) != "SELECT 1" {
		t.Fatalf("X: %d tabs, text %q", len(m.tabs), textOf(m))
	}
	m = presses(m, "?")
	lines := m.HelpLines()
	if len(lines) == 0 || !strings.Contains(lines[0], "Help — Editor") {
		t.Fatalf("help %q", lines)
	}
	joined, at := strings.Join(lines, "\n"), 0
	for _, title := range []string{"Normal", "Insert", "Query", "Results", "Tabs", "Global"} {
		i := strings.Index(joined[at:], "\n"+title+"\n")
		if i < 0 {
			t.Fatalf("section %s is missing or out of order:\n%s", title, joined)
		}
		at += i + 1
	}
	m = send(m, escKey)
	if m.HelpLines() != nil {
		t.Fatal("help lines after closing")
	}
	m = send(m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.Focused() != "Results" {
		t.Errorf("tab focused %s", m.Focused())
	}
	m = send(presses(m, "alt+2"), shiftTabKey)
	if m.Focused() != "Explorer" {
		t.Errorf("shift+tab focused %s", m.Focused())
	}
}

func TestPendingCommandTakesTheNextKey(t *testing.T) {
	t.Parallel()
	m := normalModel(t, "v-pending", "one two")
	m = presses(m, "d", "?")
	if m.overlay != overlayNone || textOf(m) != "one two" {
		t.Fatalf("d ?: overlay %d text %q", m.overlay, textOf(m))
	}
	m = send(presses(m, "d"), altOne)
	if m.Focused() != "Explorer" {
		t.Fatalf("d alt+1 focused %s", m.Focused())
	}
	m = presses(m, "alt+2", "w")
	if _, col, _ := m.EditorCursor(); col != 5 || textOf(m) != "one two" {
		t.Errorf("w after a dropped operator: column %d text %q", col, textOf(m))
	}
}

func TestNormalRunsAllAndCancels(t *testing.T) {
	t.Parallel()
	m := normalModel(t, "v-runall", "SELECT 1; SELECT 2")
	send(m, altEnterKey)
	waitFor(t, "both statements", func() bool {
		s := sessionOf(tabConnFor("v-runall"))
		return s != nil && len(s.statements()) == 2
	})

	m = normalModel(t, "v-cancel", "select sleep(30)")
	next, cmd := m.Update(enterKey)
	m = next.(Model)
	go func() { // the run, as the program would run it
		if b, ok := cmd().(tea.BatchMsg); ok {
			if inner, ok := b[0]().(tea.BatchMsg); ok {
				inner[0]()
			}
		}
	}()
	waitFor(t, "the session", func() bool { return sessionOf(tabConnFor("v-cancel")) != nil })
	s := sessionOf(tabConnFor("v-cancel"))
	select {
	case <-s.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the statement never started")
	}
	m = send(m, ctrlKey('c'))
	if m.QueryRunning() {
		t.Error("still running after ctrl+c")
	}
	waitFor(t, "the run to end", func() bool { return s.ctxDone.Load() == 1 })
	m.Close() //nolint:errcheck // releases the session
}

func TestVisualSelectionSurvivesRunAndHelp(t *testing.T) {
	t.Parallel()
	m := normalModel(t, "v-keep", "select 1")
	m = presses(m, "v", "l", "?")
	m = send(m, escKey, enterKey)
	if got := modeOf(m); got != editor.ModeVisual {
		t.Errorf("mode %v", got)
	}
}

func TestOnlyYankReachesTheClipboard(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	m := normalModel(t, "v-clip", "first\nsecond")
	m.opts.Clipboard = clipboard.Copier{System: rec}
	m = presses(m, "y", "y")
	if rec.text != "first\n" || statusOf(m) != "NORMAL · copied 1 line" {
		t.Fatalf("clipboard %q status %q", rec.text, statusOf(m))
	}
	rec.text = ""
	m = presses(m, "d", "d", "x", "c", "w")
	if rec.text != "" {
		t.Fatalf("delete and change wrote %q", rec.text)
	}
	m = send(m, escKey)
	m = send(m, tea.PasteMsg{Content: "a b\nc"})
	m = presses(m, "g", "g", "0", "y", "l")
	if rec.text == "" || statusOf(m) != "NORMAL · copied text" {
		t.Errorf("clipboard %q status %q", rec.text, statusOf(m))
	}
	m = presses(m, "2", "y", "y")
	if got := statusOf(m); got != "NORMAL · copied 2 lines" {
		t.Errorf("status %q", got)
	}
}

func TestRegisterIsSharedByTabsAndKeptOverAReconnect(t *testing.T) {
	t.Parallel()
	m := normalModel(t, "v-reg", "first\nsecond")
	m = presses(m, "d", "d")
	m = send(m, ctrlKey('t'), escKey)
	m = presses(m, "p")
	if got := textOf(m); got != "\nfirst" {
		t.Fatalf("query 2 holds %q", got)
	}
	c, err := db.Open(context.Background(), db.Config{Driver: "faketab", Name: "v-reg", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: tabTarget("v-reg", ""), name: "v-reg", conn: c, info: c.ServerInfo()})
	m = presses(m, "p")
	if got := strings.Count(textOf(m), "first"); got != 2 {
		t.Errorf("after the reconnect %q", textOf(m))
	}
}

func TestStartModes(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "v-start")
	if got := modeOf(m); got != editor.ModeInsert {
		t.Fatalf("new tab in %v", got)
	}
	sel := explorer.SelectMsg{Object: db.Object{Database: "main", Name: "t", Kind: db.ObjectTable}, Driver: "qs-sqlite", Path: []string{"t"}}
	m = send(m, sel)
	if got := modeOf(m); got != editor.ModeNormal {
		t.Errorf("tab opened with s in %v", got)
	}
	for _, how := range []string{"explorer i", "history"} {
		m = send(m, escKey)
		m = presses(m, "g", "g", "0", "v", "$")
		if how == "history" {
			m = send(m, ran("zz", true), ctrlKey('h'))
			m = send(m, enterKey)
		} else {
			m = send(m, explorer.InsertMsg{Driver: "qs-sqlite", Path: []string{"zz"}})
		}
		if got := modeOf(m); got != editor.ModeInsert || textOf(m) != "zz" {
			t.Errorf("%s: mode %v text %q", how, got, textOf(m))
		}
	}
}

// Not parallel: it replaces the default logger, and the parallel tests only start after it ends.
func TestVimSendsNothingSensitiveToTheDebugLog(t *testing.T) {
	rec := &logRecorder{}
	old := slog.Default()
	slog.SetDefault(slog.New(rec))
	t.Cleanup(func() { slog.SetDefault(old) })

	m := normalModel(t, "v-log", "zz-secret-line\nsecond")
	m = presses(m, "y", "y", "d", "d", "/")
	m = send(m, tea.PasteMsg{Content: "zz-secret-pattern"}, enterKey)
	m = presses(m, "p")
	m = tick(t, m, m.persistGen)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.logs) == 0 {
		t.Fatal("the logRecorder saw no record: the test checks nothing")
	}
	for _, l := range rec.logs {
		if strings.Contains(l, "zz-secret") {
			t.Errorf("the log holds the text: %s", l)
		}
	}
}

func TestEscapeSequencesAreDrawnEscaped(t *testing.T) {
	t.Parallel()
	const hostile = "\x1b]52;c;eA==\x07"
	m := normalModel(t, "v-esc", "select '"+hostile+"'")
	m = presses(m, "/")
	m = send(m, tea.PasteMsg{Content: hostile})
	if got := statusOf(m); !strings.HasPrefix(got, "/") || !strings.HasSuffix(got, "▏") {
		t.Fatalf("status while searching %q", got)
	}
	if v := m.View().Content; strings.Contains(v, "\x1b]52") {
		t.Errorf("the view holds a raw sequence: %q", v)
	}
}
