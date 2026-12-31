package fileprompt

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	back  = tea.KeyPressMsg{Code: tea.KeyBackspace}
)

func newPrompt(t *testing.T, value string) Model {
	t.Helper()
	th, _, err := theme.Load("dracula", nil)
	if err != nil {
		t.Fatal(err)
	}
	return New("Open SQL file", value, theme.NewStyles(th, false), keymap.Defaults())
}

func submitted(t *testing.T, m Model) string {
	t.Helper()
	_, cmd := m.Update(enter)
	if cmd == nil {
		t.Fatal("enter did nothing")
	}
	msg, ok := cmd().(SubmittedMsg)
	if !ok {
		t.Fatalf("enter gave %T", cmd())
	}
	return msg.Path
}

func TestTypingPastingAndErasing(t *testing.T) {
	t.Parallel()
	m := newPrompt(t, "")
	m, _ = m.Update(tea.KeyPressMsg{Code: 'é', Text: "é"})
	m, _ = m.Update(back)
	m, _ = m.Update(back) // nothing left
	m, _ = m.Update(tea.PasteMsg{Content: "a\r\nb.sql"})
	if got := submitted(t, m); got != "ab.sql" {
		t.Errorf("path %q", got)
	}
	before := m
	m, _ = m.Update(back)
	m, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if a, b := submitted(t, before), submitted(t, m); a != "ab.sql" || b != "ab.sqx" {
		t.Errorf("copies share the input: %q and %q", a, b)
	}
}

func TestPrefilledValue(t *testing.T) {
	t.Parallel()
	if got := submitted(t, newPrompt(t, "/tmp/a.sql")); got != "/tmp/a.sql" {
		t.Errorf("path %q", got)
	}
}

func TestBlankPathIsNotSubmitted(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"", "   "} {
		if _, cmd := newPrompt(t, v).Update(enter); cmd != nil {
			t.Errorf("%q: enter gave %T", v, cmd())
		}
	}
}

func TestEscCancels(t *testing.T) {
	t.Parallel()
	_, cmd := newPrompt(t, "a").Update(esc)
	if cmd == nil {
		t.Fatal("esc did nothing")
	}
	if msg, ok := cmd().(CancelledMsg); !ok {
		t.Errorf("esc gave %T", msg)
	}
}

func TestViewKeepsTheEndOfALongPath(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{
		"narrow runes": "/start/" + strings.Repeat("d", 100) + "/end.sql",
		"wide runes":   "/start/" + strings.Repeat("表", 60) + "/end.sql",
		"odd cut":      "/start/" + strings.Repeat("表", 60) + "x/end.sql",
	} {
		for _, width := range []int{120, 40} {
			v := newPrompt(t, path).View(width, 20)
			plain := ansi.Strip(v)
			if !strings.Contains(plain, "Open SQL file") || !strings.Contains(plain, "Path: ") ||
				!strings.Contains(plain, "/end.sql") || strings.Contains(plain, "/start/") {
				t.Errorf("%s at %d:\n%s", name, width, plain)
			}
			if w, h := lipgloss.Width(v), lipgloss.Height(v); w != width || h != 20 {
				t.Errorf("%s: view is %dx%d, want %dx20", name, w, h, width)
			}
			lines := 0
			for _, l := range strings.Split(plain, "\n") {
				if strings.TrimSpace(l) != "" {
					lines++
				}
			}
			if lines != 4 {
				t.Errorf("%s: the box has %d lines, want 4:\n%s", name, lines, plain)
			}
		}
	}
}

func TestViewBoxIs60Wide(t *testing.T) {
	t.Parallel()
	for _, line := range strings.Split(ansi.Strip(newPrompt(t, "a.sql").View(120, 20)), "\n") {
		if box := strings.TrimSpace(line); box != "" && ansi.StringWidth(box) != 60 {
			t.Errorf("box line %q is %d wide", box, ansi.StringWidth(box))
		}
	}
}

func TestViewEscapesControlCharacters(t *testing.T) {
	t.Parallel()
	v := newPrompt(t, "a\x1b]52;c.sql").View(120, 20)
	if strings.Contains(v, "\x1b]52") || !strings.Contains(ansi.Strip(v), `a\x1b]52;c.sql`) {
		t.Errorf("view %q", v)
	}
}

func TestViewTooSmall(t *testing.T) {
	t.Parallel()
	m := newPrompt(t, "a")
	if m.View(5, 20) != "" || m.View(20, 4) != "" {
		t.Error("drawn in an area with no room")
	}
}
