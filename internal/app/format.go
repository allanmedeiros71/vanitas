package app

import (
	"math"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/sqlfmt"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

// sqlSpaces are the bytes SQL takes as whitespace (a no-break space is part of a word).
const sqlSpaces = " \t\n\r\f\v"

// formatSQL is leader f: it formats the selection of the active query tab, or its whole buffer,
// as one undo step (D-67).
func (m Model) formatSQL() Model {
	q, _, ok := m.activeQuery()
	if !ok {
		m.status, m.statusKind = "no query tab", statusInfo
		return m
	}
	ed := q.Editor()
	from, to, selected := ed.SelectionRange()
	text, _ := ed.Selection()
	if !selected {
		from, to = editor.Pos{}, editor.Pos{Line: ed.Lines() - 1, Col: math.MaxInt}
		text = ed.Text()
	}
	body := strings.Trim(text, sqlSpaces)
	if body == "" {
		m.status, m.statusKind = "nothing to format", statusInfo
		return m
	}
	name := ""
	if d, ok := dialectOf(m.driver); ok {
		name = d.Name()
	}
	out, err := sqlfmt.Format(body, name)
	if err != nil {
		m.status, m.statusKind = "cannot format: "+err.Error(), statusInfo
		return m
	}
	if selected { // the whitespace around a selection separates it from the rest of the buffer
		start := strings.Index(text, body)
		out = text[:start] + out + text[start+len(body):]
	}
	m.status, m.statusKind = "formatted", statusInfo
	return m.closeCompletion().withActiveQuery(q.WithEditor(ed.ReplaceRange(from, to, out, true).SetCursor(from)))
}
