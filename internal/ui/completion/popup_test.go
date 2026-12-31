package completion

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func popupItems(n int) []sqlcomplete.Item {
	out := make([]sqlcomplete.Item, n)
	for i := range out {
		out[i] = sqlcomplete.Item{Name: fmt.Sprintf("item%d", i+1), Kind: "table"}
	}
	return out
}

func popupStyles(t *testing.T, noColor bool) theme.Styles {
	t.Helper()
	th, _, err := theme.Load("dracula", nil)
	if err != nil {
		t.Fatal(err)
	}
	return theme.NewStyles(th, noColor)
}

func selectedName(p Popup) string {
	it, _ := p.Selected()
	return it.Name
}

func TestClosedPopup(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]Popup{"zero": {}, "no items": Open(nil), "refreshed away": Open(popupItems(2)).Refresh(nil)} {
		_, ok := p.Selected()
		if p.Visible() || ok || p.View(40, popupStyles(t, false)) != "" || p.Next().Prev().Visible() {
			t.Errorf("%s: the popup is not closed", name)
		}
	}
}

func TestPopupShowsEightRowsAndScrolls(t *testing.T) {
	t.Parallel()
	st := popupStyles(t, false)
	p := Open(popupItems(9))
	view := ansi.Strip(p.View(40, st))
	if lipgloss.Height(view) != 10 || strings.Contains(view, "item9") {
		t.Fatalf("want 8 rows in a border without the ninth:\n%s", view)
	}
	for range 8 {
		p = p.Next()
	}
	view = ansi.Strip(p.View(40, st))
	if selectedName(p) != "item9" || !strings.Contains(view, "item9") || strings.Contains(view, "item1 ") {
		t.Fatalf("the ninth is not shown:\n%s", view)
	}
	if p = p.Next(); selectedName(p) != "item1" || !strings.Contains(p.View(40, st), "item1") {
		t.Errorf("next on the last selects %q", selectedName(p))
	}
	if p = p.Prev(); selectedName(p) != "item9" {
		t.Errorf("prev on the first selects %q", selectedName(p))
	}
	if p = p.Prev(); !strings.Contains(p.View(40, st), "item9") {
		t.Error("the window moved while the selection stayed inside it")
	}
}

func TestPopupRefreshKeepsTheSelectedItem(t *testing.T) {
	t.Parallel()
	p := Open(popupItems(12)).Prev() // item12
	p = p.Refresh(popupItems(12)[10:])
	if selectedName(p) != "item12" || !strings.Contains(p.View(40, popupStyles(t, false)), "item11") {
		t.Fatalf("selected %q", selectedName(p))
	}
	if p = p.Refresh(popupItems(3)); selectedName(p) != "item1" {
		t.Errorf("a gone item leaves %q selected, want the first", selectedName(p))
	}
	other := []sqlcomplete.Item{{Name: "item1", Kind: "view"}, {Name: "item1", Kind: "table"}}
	if it, _ := p.Refresh(other).Selected(); it.Kind != "table" {
		t.Errorf("the kind is not part of the identity: %v", it)
	}
}

func TestPopupViewFitsAndEscapesNames(t *testing.T) {
	t.Parallel()
	st := popupStyles(t, false)
	p := Open([]sqlcomplete.Item{{Name: "a\x1b]52;c;x\x07", Kind: "column"}, {Name: strings.Repeat("long", 20), Kind: "table"}})
	view := p.View(24, st)
	if strings.Contains(view, "\x1b]52;") {
		t.Fatalf("an escape sequence reaches the view: %q", view)
	}
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "…") || !strings.Contains(plain, `\x1b]52;`) {
		t.Errorf("want an escaped name and a cut one:\n%s", plain)
	}
	for _, l := range strings.Split(plain, "\n") {
		if ansi.StringWidth(l) != 24 {
			t.Errorf("line %q is %d cells wide, want 24", l, ansi.StringWidth(l))
		}
	}
}

func TestPopupSelectedRowIsReverseWithoutColour(t *testing.T) {
	t.Parallel()
	lines := strings.Split(Open(popupItems(2)).View(40, popupStyles(t, true)), "\n")
	if !strings.Contains(lines[1], "\x1b[7m") || strings.Contains(lines[2], "\x1b[7m") {
		t.Errorf("rows %q and %q", lines[1], lines[2])
	}
}
