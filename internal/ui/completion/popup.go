package completion

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// maxRows is how many items the popup shows at once.
const maxRows = 8

// Popup is the list of suggestions under the cursor; its zero value is closed.
type Popup struct {
	items    []sqlcomplete.Item
	sel, top int
}

// Open shows items with the first selected; without items the popup is closed.
func Open(items []sqlcomplete.Item) Popup { return Popup{items: items} }

// Visible reports whether there is something to show.
func (p Popup) Visible() bool { return len(p.items) > 0 }

// Refresh replaces the items, keeping the selected one (name and kind) when it is still there.
func (p Popup) Refresh(items []sqlcomplete.Item) Popup {
	old, ok := p.Selected()
	next := Popup{items: items, top: p.top}
	if ok {
		i := slices.IndexFunc(items, func(it sqlcomplete.Item) bool { return it.Name == old.Name && it.Kind == old.Kind })
		next.sel = max(i, 0)
	}
	return next.scrolled()
}

// Next selects the following item, wrapping to the first.
func (p Popup) Next() Popup { return p.move(1) }

// Prev selects the item before, wrapping to the last.
func (p Popup) Prev() Popup { return p.move(-1) }

func (p Popup) move(d int) Popup {
	if n := len(p.items); n > 0 {
		p.sel = (p.sel + d + n) % n
	}
	return p.scrolled()
}

// scrolled moves the window of rows so that it holds the selection.
func (p Popup) scrolled() Popup {
	p.top = min(p.top, p.sel, max(0, len(p.items)-maxRows))
	p.top = max(p.top, p.sel-maxRows+1)
	return p
}

// Selected is the selected item; false when the popup is closed.
func (p Popup) Selected() (sqlcomplete.Item, bool) {
	if !p.Visible() {
		return sqlcomplete.Item{}, false
	}
	return p.items[p.sel], true
}

// Items are all the suggestions, shown or scrolled out.
func (p Popup) Items() []sqlcomplete.Item { return p.items }

// View renders the box, at most maxW cells wide; "" when the popup is closed.
func (p Popup) View(maxW int, st theme.Styles) string {
	if !p.Visible() {
		return ""
	}
	shown := p.items[p.top:min(p.top+maxRows, len(p.items))]
	names := make([]string, len(shown))
	nameW, kindW := 0, 0
	for _, it := range shown {
		kindW = max(kindW, lipgloss.Width(it.Kind))
	}
	room := max(1, maxW-st.Modal.GetHorizontalFrameSize()-kindW-2)
	for i, it := range shown {
		names[i] = ansi.Truncate(safe.Text(it.Name), room, "…")
		nameW = max(nameW, lipgloss.Width(names[i]))
	}
	rows := make([]string, len(shown))
	for i, it := range shown {
		name := names[i] + strings.Repeat(" ", nameW-lipgloss.Width(names[i])) + "  "
		kind := it.Kind + strings.Repeat(" ", kindW-lipgloss.Width(it.Kind))
		if p.top+i == p.sel {
			rows[i] = st.Selected.Render(name + kind)
		} else {
			rows[i] = name + st.Muted.Render(kind)
		}
	}
	return st.Modal.Render(strings.Join(rows, "\n"))
}
