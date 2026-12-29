package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// Minimum terminal size the shell lays out for.
const (
	minWidth  = 80
	minHeight = 24
)

// geometry is the cell budget of the shell regions for one window size.
type geometry struct {
	explorerW, mainW, bodyH, editorH, resultsH int
}

// layout splits a w x h window: one title row, the body, a status row and a footer row. The main
// area gives its first row to the tab bar line and splits the rest between Editor and Results.
func layout(w, h int, explorer bool) geometry {
	g := geometry{mainW: w, bodyH: max(0, h-3)}
	if explorer {
		g.explorerW = min(max(20, w/4), w)
		g.mainW = w - g.explorerW
	}
	rest := max(0, g.bodyH-1)
	g.editorH = rest / 2
	g.resultsH = rest - g.editorH
	return g
}

// fitLine truncates s to w cells and pads it with spaces to exactly w cells.
func fitLine(s string, w int) string {
	s = ansi.Truncate(s, w, "")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

func (m Model) tooSmall() bool { return m.width < minWidth || m.height < minHeight }

// smallView is the whole screen when the terminal is below the minimum size.
func (m Model) smallView() string {
	text := "Terminal too small: " + strconv.Itoa(m.width) + "x" + strconv.Itoa(m.height) +
		" (minimum " + strconv.Itoa(minWidth) + "x" + strconv.Itoa(minHeight) + ")"
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, text)
}

// body draws the explorer and main area, or the open overlay over them.
func (m Model) body(g geometry) string {
	if m.overlay == overlayHelp {
		return m.helpModal.View(m.width, g.bodyH)
	}
	if m.overlay == overlayPrompt {
		return m.prompt.View(m.width, g.bodyH)
	}
	if m.overlay == overlayModal {
		return m.modal.View(m.width, g.bodyH)
	}
	out := m.mainArea(g)
	if !m.explorerHidden {
		explorer := m.st.RenderPanel("Explorer", m.explorerView(g.explorerW-2, g.bodyH-2), g.explorerW, g.bodyH, m.focus == panelExplorer)
		out = lipgloss.JoinHorizontal(lipgloss.Top, explorer, out)
	}
	if m.overlay == overlayLeader {
		out = overlayBottomRight(out, m.leader.View())
	}
	return m.drawCompletion(g, out)
}

// drawCompletion draws the completion popup over the body: below the cursor line with its left
// edge at the start of the prefix, above the line or further left when it does not fit there. It
// needs the editor to have been drawn.
func (m Model) drawCompletion(g geometry, body string) string {
	q, _, ok := m.activeQuery()
	if !ok || !m.popupShown() || q.Maximized() == querytab.PaneResults {
		return body
	}
	cellX, row, ok := q.Editor().CellOf(m.completion.from)
	if !ok {
		return body
	}
	box := m.completion.popup.View(g.mainW, m.st)
	w, h := lipgloss.Width(box), lipgloss.Height(box)
	// the tab bar line and the top border of the editor come before its first row
	line := 2 + row
	x := max(g.explorerW, min(g.explorerW+1+cellX, m.width-w))
	y := line + 1
	if y+h > g.bodyH {
		y = max(0, line-h)
	}
	return overlayAt(body, box, x, y)
}

// mainArea is the tab bar line and the panels: the active table tab, or the phase 1 placeholders.
func (m Model) mainArea(g geometry) string {
	results := m.focus == panelResults
	if q, _, ok := m.activeQuery(); ok {
		pane := querytab.PaneNone
		switch m.focus {
		case panelEditor:
			pane = querytab.PaneEditor
		case panelResults:
			pane = querytab.PaneResults
		}
		return lipgloss.JoinVertical(lipgloss.Left, m.tabBar(g.mainW), q.View(g.mainW, g.bodyH-1, pane))
	}
	if m.hasTab() {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.tabBar(g.mainW),
			m.st.RenderPanel("Results", m.tabs[m.activeTab].table.View(g.mainW-2, g.bodyH-3), g.mainW, g.bodyH-1, results),
		)
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		fitLine(m.st.Muted.Render("No tabs open"), g.mainW),
		m.st.RenderPanel("Editor", m.st.Muted.Render("No query tab open"), g.mainW, g.editorH, m.focus == panelEditor),
		m.st.RenderPanel("Results", m.st.Muted.Render("No results"), g.mainW, g.resultsH, results),
	)
}

// overlayBottomRight draws top over the bottom-right corner of base.
func overlayBottomRight(base, top string) string {
	x := max(0, lipgloss.Width(base)-lipgloss.Width(top))
	y := max(0, lipgloss.Height(base)-lipgloss.Height(top))
	return overlayAt(base, top, x, y)
}

// overlayAt draws top over base with its first cell at x, y. Every line keeps its width, also
// when an edge of top cuts a wide character of base in half.
func overlayAt(base, top string, x, y int) string {
	lines := strings.Split(base, "\n")
	tw := lipgloss.Width(top)
	for i, t := range strings.Split(top, "\n") {
		row := y + i
		if row >= len(lines) {
			break
		}
		l := lines[row]
		rest := max(0, ansi.StringWidth(l)-x-tw)
		right := ansi.TruncateLeft(l, x+tw, "")
		if ansi.StringWidth(right) > rest {
			right = ansi.TruncateLeft(l, x+tw+1, "")
		}
		right = strings.Repeat(" ", max(0, rest-ansi.StringWidth(right))) + right
		lines[row] = fitLine(l, x) + t + right
	}
	return strings.Join(lines, "\n")
}
