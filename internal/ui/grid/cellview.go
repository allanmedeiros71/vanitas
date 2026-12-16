package grid

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
)

const maxModalWidth = 100

// cellViewKey handles a key while the cell view is open; every key is consumed.
func (m Model) cellViewKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	s := k.String()
	if m.is(keymap.ScopeHelp, s, actClose) {
		m.cv = false
		return m, nil
	}
	switch id, _ := m.reg.Match(keymap.ScopeGrid, s); id {
	case actDown:
		m.vw.cvOff++
	case actUp:
		m.vw.cvOff = max(m.vw.cvOff-1, 0)
	case actCopy:
		msg := CopyMsg{Text: rawValue(m.value(m.row, m.col)), What: "cell"}
		return m, func() tea.Msg { return msg }
	}
	return m, nil
}

// cellViewBody wraps the full value to width cells per line.
func (m Model) cellViewBody(width int) []string {
	v := m.value(m.row, m.col)
	if v.Null {
		return []string{m.st.Null.Render("NULL")}
	}
	var out []string
	for _, line := range strings.Split(safe.Multiline(v.Display()), "\n") {
		out = append(out, strings.Split(ansi.Hardwrap(line, width, true), "\n")...)
	}
	return out
}

// overlayCellView draws the modal centred over lines.
func (m Model) overlayCellView(lines []string, width, height int) []string {
	mw := min(width-4, maxModalWidth)
	if mw < 3 || height < 5 || len(m.shown) == 0 || len(m.cols) == 0 {
		return lines
	}
	inner := mw - 2
	body := m.cellViewBody(inner)
	mh := min(height-2, len(body)+3)
	visible := mh - 3
	m.vw.cvOff = min(m.vw.cvOff, max(len(body)-visible, 0))
	body = body[m.vw.cvOff:min(m.vw.cvOff+visible, len(body))]

	col := m.cols[m.col]
	title := m.st.ModalTitle.Render(truncate(safe.Text(col.Name+" ("+col.DBType+")"), inner))
	content := []string{pad(title, inner)}
	for i := range visible {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		content = append(content, pad(line, inner))
	}
	modal := strings.Split(m.st.Modal.Render(strings.Join(content, "\n")), "\n")

	x, y := (width-mw)/2, (height-mh)/2
	for len(lines) < height {
		lines = append(lines, "")
	}
	for i, ml := range modal {
		base := pad(lines[y+i], width)
		lines[y+i] = ansi.Truncate(base, x, "") + ml + ansi.TruncateLeft(base, x+mw, "")
	}
	return lines
}
