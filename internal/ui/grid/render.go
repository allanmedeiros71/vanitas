package grid

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
)

const colSep = " │ "

var colSepWidth = lipgloss.Width(colSep)

// truncate cuts s to width cells: width-1 cells and an ellipsis, never splitting a wide rune.
func truncate(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

func pad(s string, width int) string {
	if n := width - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// span returns the width of columns from..to inclusive with their separators.
func (m Model) span(from, to int) int {
	w := 0
	for c := from; c <= to; c++ {
		w += m.widths[c]
		if c > from {
			w += colSepWidth
		}
	}
	return w
}

// fitFirstCol moves the first visible column, by whole columns, so the current one is visible.
func (m Model) fitFirstCol(width int) int {
	first := min(m.vw.firstCol, m.col)
	for first < m.col && m.span(first, m.col) > width {
		first++
	}
	return first
}

// visibleCols returns the columns from first that fit in width (at least one).
func (m Model) visibleCols(first, width int) []int {
	out := []int{first}
	for c := first + 1; c < len(m.cols) && m.span(first, c) <= width; c++ {
		out = append(out, c)
	}
	return out
}

// View draws the grid in exactly height lines of at most width cells.
func (m Model) View(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	lines := m.gridLines(width, height)
	if m.cv {
		lines = m.overlayCellView(lines, width, height)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines[:height], "\n")
}

func (m Model) gridLines(width, height int) []string {
	var lines []string
	if m.find.typing || m.find.text != "" {
		lines = append(lines, ansi.Truncate(m.st.Accent.Render("Find: "+safe.Text(m.find.text)), width, ""))
	}
	body := max(height-len(lines)-1, 0)
	m.vw.visRows = body
	if len(m.cols) == 0 {
		return lines
	}
	first := m.fitFirstCol(width)
	m.vw.firstCol = first
	cols := m.visibleCols(first, width)
	lines = append(lines, m.headerLine(cols, width))
	m.vw.rowOff = windowOffset(m.vw.rowOff, m.row, body)
	for r := m.vw.rowOff; r < len(m.shown) && r < m.vw.rowOff+body; r++ {
		lines = append(lines, m.rowLine(r, cols, width))
	}
	return lines
}

func windowOffset(off, cur, visible int) int {
	if visible <= 0 {
		return 0
	}
	off = min(off, cur)
	if cur >= off+visible {
		off = cur - visible + 1
	}
	return max(off, 0)
}

func (m Model) headerLine(cols []int, width int) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		w := min(m.widths[c], width)
		parts[i] = m.st.Header.Render(pad(truncate(safe.Text(m.cols[c].Name), w), w))
	}
	return strings.Join(parts, colSep)
}

func (m Model) rowLine(r int, cols []int, width int) string {
	base := lipgloss.NewStyle()
	null := m.st.Null
	zebra := m.opts.Zebra && r%2 == 1
	if zebra {
		base = m.st.Zebra
		null = null.Inherit(m.st.Zebra)
	}
	var b strings.Builder
	used := 0
	for i, c := range cols {
		if i > 0 {
			b.WriteString(base.Render(colSep))
			used += colSepWidth
		}
		w := min(m.widths[c], width)
		used += w
		cell := m.cell(r, c)
		text := pad(truncate(cell.Text, w), w)
		switch {
		case r == m.row && c == m.col:
			b.WriteString(m.st.Selected.Render(text))
		case cell.Null:
			b.WriteString(null.Render(text))
		default:
			b.WriteString(base.Render(text))
		}
	}
	if zebra && used < width {
		b.WriteString(base.Render(strings.Repeat(" ", width-used)))
	}
	return b.String()
}
