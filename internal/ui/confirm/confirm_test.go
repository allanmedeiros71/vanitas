package confirm

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func newModel(t *testing.T) Model {
	t.Helper()
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	return New(`Delete connection "x"?`, "The saved password is removed from the keyring too.", theme.NewStyles(th, false), keymap.Defaults())
}

func TestKeys(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key  tea.KeyPressMsg
		want tea.Msg
	}{
		{tea.KeyPressMsg{Code: 'y', Text: "y"}, YesMsg{}},
		{tea.KeyPressMsg{Code: 'n', Text: "n"}, NoMsg{}},
		{tea.KeyPressMsg{Code: tea.KeyEscape}, NoMsg{}},
		{tea.KeyPressMsg{Code: 'x', Text: "x"}, nil},
	} {
		_, cmd := newModel(t).Update(tc.key)
		var got tea.Msg
		if cmd != nil {
			got = cmd()
		}
		if got != tc.want {
			t.Errorf("key %q gave %v, want %v", tc.key.String(), got, tc.want)
		}
	}
	if _, cmd := newModel(t).Update(tea.WindowSizeMsg{}); cmd != nil {
		t.Error("a non-key message produced a command")
	}
}

func TestViewShowsTitleAndBody(t *testing.T) {
	t.Parallel()
	v := ansi.Strip(newModel(t).View(100, 20))
	for _, want := range []string{`Delete connection "x"?`, "The saved password is removed from the keyring too."} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if newModel(t).View(3, 3) != "" {
		t.Error("a window too small must draw nothing")
	}
}
