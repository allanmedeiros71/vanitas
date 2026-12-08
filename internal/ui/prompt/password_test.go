package prompt

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func newPrompt(t *testing.T) Model {
	t.Helper()
	th, _, err := theme.Load(theme.Names()[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	return New("Password for local", theme.NewStyles(th, false), keymap.Defaults())
}

func typed(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func view(m Model) string { return ansi.Strip(m.View(100, 30)) }

func TestViewMasksEveryRune(t *testing.T) {
	t.Parallel()
	const secret = "pä55-wörd"
	m := typed(newPrompt(t), secret)
	v := view(m)
	if strings.Contains(v, secret) {
		t.Fatalf("view shows the password:\n%s", v)
	}
	for _, r := range secret {
		if strings.ContainsRune(v, r) && !strings.ContainsRune("Password for local", r) {
			t.Fatalf("view shows %q:\n%s", r, v)
		}
	}
	if got := strings.Count(v, "•"); got != len([]rune(secret)) {
		t.Fatalf("%d bullets for %d runes:\n%s", got, len([]rune(secret)), v)
	}
	if !strings.Contains(v, "Password for local") {
		t.Fatalf("title missing:\n%s", v)
	}
}

func TestBackspaceAndPaste(t *testing.T) {
	t.Parallel()
	m := typed(newPrompt(t), "abc")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.PasteMsg{Content: "x\ny\r"})
	if got, want := strings.Count(view(m), "•"), 4; got != want {
		t.Fatalf("%d bullets, want %d (ab + xy)", got, want)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := cmd().(SubmittedMsg).Value; got != "abxy" {
		t.Fatalf("submitted %q", got)
	}
	empty := newPrompt(t)
	empty, _ = empty.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if strings.Count(view(empty), "•") != 0 {
		t.Fatal("backspace on an empty input drew a bullet")
	}
}

func TestSubmitAndCancel(t *testing.T) {
	t.Parallel()
	m := typed(newPrompt(t), "pw")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got, ok := cmd().(SubmittedMsg); !ok || got.Value != "pw" {
		t.Fatalf("enter gave %#v", got)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, ok := cmd().(CancelledMsg); !ok {
		t.Fatal("esc did not cancel")
	}
	if _, cmd = m.Update(tea.WindowSizeMsg{}); cmd != nil {
		t.Fatal("a non-key message produced a command")
	}
}

func TestEditingDoesNotAliasEarlierModels(t *testing.T) {
	t.Parallel()
	a := typed(newPrompt(t), "ab")
	b := typed(a, "c")
	c := typed(a, "d")
	_, cmd := b.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := cmd().(SubmittedMsg).Value; got != "abc" {
		t.Fatalf("b submitted %q", got)
	}
	_, cmd = c.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := cmd().(SubmittedMsg).Value; got != "abd" {
		t.Fatalf("c submitted %q", got)
	}
}

func TestViewSmallAreaAndLongPassword(t *testing.T) {
	t.Parallel()
	m := newPrompt(t)
	if got := m.View(4, 4); got != "" {
		t.Fatalf("tiny area drew %q", got)
	}
	long := typed(m, strings.Repeat("a", 200))
	for _, line := range strings.Split(view(long), "\n") {
		if w := len([]rune(line)); w > 100 {
			t.Fatalf("line of %d cells", w)
		}
	}
}
