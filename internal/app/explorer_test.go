package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

func TestExplorerShowsTheTreeAndTakesItsKeys(t *testing.T) {
	t.Parallel()
	m := started(t, target("ex-tree", "up", "app"))
	m = presses(m, "j", "l")
	s := screen(m)
	for _, want := range []string{"▾ app", "▾ public", "(empty)"} {
		if !strings.Contains(s, want) {
			t.Fatalf("explorer lacks %q:\n%s", want, s)
		}
	}
	// a key the explorer does not take still reaches the global scope
	if m = presses(m, "?"); m.overlay != overlayHelp {
		t.Fatal("? did not open the help")
	}
}

func TestExplorerFooterComesFromTheRegistry(t *testing.T) {
	t.Parallel()
	const want = "enter open  l/h expand/collapse  / filter  R reload  ␣ menu  ? help"
	m := started(t, target("ex-foot", "up", "app"))
	if got := strings.TrimRight(ansi.Strip(m.footer()), " "); got != want {
		t.Fatalf("footer %q, want %q", got, want)
	}
	lines := strings.Split(screen(m), "\n")
	if got := strings.TrimRight(lines[len(lines)-1], " "); got != want {
		t.Fatalf("screen footer %q", got)
	}
}

func TestExplorerLoadErrorShowsInTheStatusBar(t *testing.T) {
	t.Parallel()
	m := started(t, target("ex-err", "up", "app"))
	m = send(m, explorer.LoadedMsg{Gen: m.explorerGen, Label: "public\x1b]0;x\x07", Err: errors.New("boom")})
	if m.statusKind != statusError {
		t.Fatalf("status kind %v", m.statusKind)
	}
	if s := screen(m); !strings.Contains(s, `could not load public\x1b]0;x\x07: boom`) {
		t.Fatalf("status missing:\n%s", s)
	}
	if strings.Contains(m.View().Content, "\x07") {
		t.Fatal("the status bar passes a control character through")
	}
}

func TestExplorerIsDroppedOnDisconnectAndLateMessagesAreIgnored(t *testing.T) {
	t.Parallel()
	m := started(t, target("ex-drop", "up", "app"))
	old := m.explorerGen
	m = presses(m, "space", "x")
	if s := screen(m); !strings.Contains(s, "No connection") || strings.Contains(s, "▾ app") {
		t.Fatalf("explorer still shown:\n%s", s)
	}
	m = send(m, explorer.LoadedMsg{Gen: old, Label: "app", Err: errors.New("late")}, explorer.TickMsg{Gen: old})
	if strings.Contains(m.status, "late") || m.statusKind == statusError {
		t.Fatalf("a late message changed the status: %q", m.status)
	}
}
