package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

func ctrlKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

func tabTitlesOf(m Model) []string {
	titles, _ := m.Tabs()
	return titles
}

func footerText(m Model) string { return strings.TrimSpace(ansi.Strip(m.footer())) }

func queryModel(t *testing.T, name string) Model {
	t.Helper()
	return send(started(t, tabTarget(name, "")), ctrlKey('t'))
}

func TestCtrlTOpensQueryTabsWithTheLowestFreeNumber(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-open")
	m = send(m, ctrlKey('t'))
	titles, active := m.Tabs()
	if strings.Join(titles, ",") != "query 1,query 2" || active != 1 || m.Focused() != "Editor" {
		t.Fatalf("tabs %v active %d focus %s", titles, active, m.Focused())
	}
	m = presses(m, "alt+3", "[", "alt+3", "X")
	if got := strings.Join(tabTitlesOf(m), ","); got != "query 2" {
		t.Fatalf("tabs after closing query 1: %s", got)
	}
	m = send(m, ctrlKey('t'))
	if got := strings.Join(tabTitlesOf(m), ","); got != "query 2,query 1" {
		t.Errorf("tabs %s, want the lowest free number reused", got)
	}
}

func TestCtrlTWithoutConnectionSaysSo(t *testing.T) {
	t.Parallel()
	m := sized(newTestModel(t, testOptions(t, "vanitas")), 120, 40)
	m = send(m, ctrlKey('t'))
	if m.status != "not connected" || len(m.tabs) != 0 {
		t.Errorf("status %q tabs %d", m.status, len(m.tabs))
	}
}

func TestTableAndQueryTabsSwitch(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("q-mix", ""))
	m = open(m, obj("public", "users"))
	m = send(m, ctrlKey('t'))
	if m.Focused() != "Editor" {
		t.Fatalf("focus %s after ctrl+t", m.Focused())
	}
	m = presses(m, "alt+3", "[")
	if _, active := m.Tabs(); active != 0 || m.Focused() != "Results" {
		t.Fatalf("active %d focus %s on the table tab", active, m.Focused())
	}
	m = presses(m, "]")
	if _, active := m.Tabs(); active != 1 {
		t.Errorf("active %d, want the query tab", active)
	}
	m = presses(m, "alt+2")
	if m.Focused() != "Editor" {
		t.Fatalf("focus %s, want Editor", m.Focused())
	}
	if m = m.selectTab(0); m.Focused() != "Results" {
		t.Errorf("selecting the table tab left the focus on %s", m.Focused())
	}
	if _, ok := m.GridSnapshot(); !ok {
		t.Error("no grid on the table tab")
	}
	if got := m.alt2(); got != "Results" {
		t.Errorf("alt+2 on a table tab reaches %s", got)
	}
}

// alt2 is the panel alt+2 reaches.
func (m Model) alt2() string { return panelNames[m.mainPanel()] }

func TestCloseKeysCloseBothKinds(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-close")
	m = presses(m, "alt+3", "X")
	if len(m.tabs) != 0 {
		t.Fatalf("X left %d tabs", len(m.tabs))
	}
	m = open(m, obj("public", "users"))
	m = send(m, ctrlKey('t'))
	m = presses(m, "alt+1", "space", "x")
	if len(m.tabs) != 0 {
		t.Errorf("space x left %d tabs", len(m.tabs))
	}
}

func TestEditorTypesSpaceAndQuestionMark(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-type")
	m = presses(m, "space", "?")
	if text, _ := m.EditorText(); text != " ?" {
		t.Errorf("editor text %q", text)
	}
	if m.overlay != overlayNone {
		t.Errorf("an overlay opened: %d", m.overlay)
	}
	if line, col, ok := m.EditorCursor(); !ok || line != 1 || col != 3 {
		t.Errorf("cursor %d:%d %v", line, col, ok)
	}
	m = send(m, tea.PasteMsg{Content: "ab\ncd"})
	if text, _ := m.EditorText(); text != " ?ab\ncd" {
		t.Errorf("after paste %q", text)
	}
}

func TestEditorAltOneFocusesExplorer(t *testing.T) {
	t.Parallel()
	m := presses(queryModel(t, "q-alt1"), "alt+1")
	if m.Focused() != "Explorer" {
		t.Errorf("focus %s", m.Focused())
	}
}

func TestSearchKeyOpensTheQuickSearchFromTheExplorer(t *testing.T) {
	t.Parallel()
	// ctrl+h opens the history modal since T-04-09 and ctrl+p the quick search since T-04-10
	m := presses(queryModel(t, "q-quiet"), "alt+1")
	m = send(m, ctrlKey('p'))
	if _, open := m.QuickSearchLines(); !open || m.statusKind == statusError || m.overlay != overlayModal {
		t.Errorf("status %q kind %d overlay %d", m.status, m.statusKind, m.overlay)
	}
}

func TestRunAllKeysDoNotTypeInTheEditor(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-runall")
	m = send(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl | tea.ModShift}, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if text, _ := m.EditorText(); text != "" {
		t.Errorf("editor text %q", text)
	}
	_, cmd := m.editorAction(actRunAll)
	if cmd == nil {
		t.Fatal("run_all on an empty buffer must say so")
	}
	if s, ok := cmd().(querytab.StatusMsg); !ok || s.Text != "nothing to run" {
		t.Errorf("run_all status %+v", s)
	}
}

func TestMaximizeToggles(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-max")
	m = send(m, ctrlKey('w'))
	if s := screen(m); !strings.Contains(s, "─Editor") || strings.Contains(s, "─Results") {
		t.Fatalf("editor not alone:\n%s", s)
	}
	m = send(m, ctrlKey('w'))
	if s := screen(m); !strings.Contains(s, "─Editor") || !strings.Contains(s, "─Results") {
		t.Fatalf("panels not restored:\n%s", s)
	}
	// results maximized: alt+2 brings the editor back
	m = presses(m, "alt+3", "space", "m")
	if s := screen(m); strings.Contains(s, "─Editor") || !strings.Contains(s, "─Results") {
		t.Fatalf("results not alone:\n%s", s)
	}
	if m = presses(m, "alt+2"); !strings.Contains(screen(m), "─Editor") || m.Focused() != "Editor" {
		t.Errorf("alt+2 did not clear the maximize (focus %s)", m.Focused())
	}
	m = presses(m, "alt+1", "space", "m")
	if m.Focused() != "Editor" || strings.Contains(screen(m), "─Results") {
		t.Errorf("space m from the explorer: focus %s", m.Focused())
	}
	if m = presses(m, "tab"); strings.Contains(screen(m), "─Results") {
		t.Error("tab reached a hidden pane")
	}
}

func TestQueryKeysWithoutQueryTab(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("q-none", ""))
	m = open(m, obj("public", "users"))
	for _, k := range []string{"a", "m", "z"} {
		m.status = ""
		got := presses(m, "space", k)
		if got.status != "no query tab" {
			t.Errorf("space %s: status %q", k, got.status)
		}
	}
}

func TestQueryFooters(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-foot")
	want := "ctrl+enter run  alt+enter run all  ctrl+c cancel  ctrl+h history  ctrl+p search  alt+3 results"
	if got := footerText(m); got != want {
		t.Errorf("editor footer %q", got)
	}
	m = presses(m, "alt+3")
	if got := footerText(m); got != "K/J sort  v view  y copy  1-9 results  alt+2 editor  ? help" {
		t.Errorf("results footer %q", got)
	}
}

func TestQueryHelp(t *testing.T) {
	t.Parallel()
	m := presses(queryModel(t, "q-help"), "alt+3", "?")
	s := screen(m)
	for range 200 { // the help scrolls: collect every page
		m = send(m, tea.KeyPressMsg{Code: tea.KeyDown})
		s += screen(m)
	}
	for _, want := range []string{"Help — Results", "Normal", "Insert", "Completion", "Query", "Results", "Tabs", "Global"} {
		if !strings.Contains(s, want) {
			t.Errorf("help does not show %q:\n%s", want, s)
		}
	}
}

func TestTabsOfBothKindsKeepTheirTitles(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("q-titles", ""))
	m = open(m, obj("a", "events"), obj("b", "events"))
	m = send(m, ctrlKey('t'))
	if got := strings.Join(tabTitlesOf(m), ","); got != "a.events,b.events,query 1" {
		t.Errorf("titles %s", got)
	}
	if _, ok := m.GridSnapshot(); ok {
		t.Error("a query tab has no grid snapshot yet")
	}
	if _, _, ok := open(started(t, tabTarget("q-titles2", ""))).EditorCursor(); ok {
		t.Error("cursor without a query tab")
	}
	if _, ok := open(started(t, tabTarget("q-titles3", ""))).EditorText(); ok {
		t.Error("text without a query tab")
	}
}

// fakeModal records what it receives.
type fakeModal struct {
	keys   []string
	pastes []string
}

func (f *fakeModal) Update(msg tea.Msg) (modal, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		f.keys = append(f.keys, msg.String())
	case tea.PasteMsg:
		f.pastes = append(f.pastes, msg.Content)
	}
	return f, nil
}

func (f *fakeModal) View(width, height int) string {
	return strings.Repeat(strings.Repeat("M", width)+"\n", height-1) + strings.Repeat("M", width)
}

func (f *fakeModal) Scope() keymap.Scope { return keymap.ScopeHistory }

func TestModalOwnsTheKeyboard(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "q-modal")
	f := &fakeModal{}
	m = m.openModal(f)
	m = send(m, press("x"), ctrlKey('t'), tea.PasteMsg{Content: "pasted"})
	if strings.Join(f.keys, ",") != "x,ctrl+t" || len(f.pastes) != 1 || f.pastes[0] != "pasted" {
		t.Errorf("modal got keys %v pastes %v", f.keys, f.pastes)
	}
	if text, _ := m.EditorText(); text != "" || len(m.tabs) != 1 {
		t.Errorf("the modal leaked keys: text %q tabs %d", text, len(m.tabs))
	}
	if s := screen(m); !strings.Contains(s, strings.Repeat("M", 120)) {
		t.Errorf("the modal is not the body:\n%s", s)
	}
	if got := footerText(m); !strings.Contains(got, "insert") || !strings.Contains(got, "esc close") {
		t.Errorf("modal footer %q", got)
	}
	m.focus = panelResults
	m = m.closeModal()
	if m.overlay != overlayNone || m.Focused() != "Editor" || m.modal != nil {
		t.Errorf("after close: overlay %d focus %s", m.overlay, m.Focused())
	}
	if next := m.closeModal(); next.Focused() != "Editor" {
		t.Error("closing without a modal changed the focus")
	}
}
