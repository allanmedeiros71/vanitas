package editor

import (
	"slices"
	"strings"
)

// Pos is a position in the buffer: 0-based line, rune column.
type Pos struct{ Line, Col int }

// maxUndo is the number of undo steps kept.
const maxUndo = 1000

// buffer is the text as a slice of lines. An edit replaces only the lines it touches.
type buffer struct{ lines [][]rune }

// normalize turns "\r\n" and "\r" into "\n".
func normalize(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func splitLines(s string) [][]rune {
	parts := strings.Split(normalize(s), "\n")
	out := make([][]rune, len(parts))
	for i, p := range parts {
		out[i] = []rune(p)
	}
	return out
}

func newBuffer(s string) buffer { return buffer{lines: splitLines(s)} }

func (b *buffer) lineLen(i int) int { return len(b.lines[i]) }

// clamp returns p moved into the buffer.
func (b *buffer) clamp(p Pos) Pos {
	p.Line = min(max(p.Line, 0), len(b.lines)-1)
	p.Col = min(max(p.Col, 0), len(b.lines[p.Line]))
	return p
}

func (b *buffer) String() string {
	parts := make([]string, len(b.lines))
	for i, l := range b.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// text returns the text between from and to (from is not after to).
func (b *buffer) text(from, to Pos) string {
	if from.Line == to.Line {
		return string(b.lines[from.Line][from.Col:to.Col])
	}
	var sb strings.Builder
	sb.WriteString(string(b.lines[from.Line][from.Col:]))
	for i := from.Line + 1; i < to.Line; i++ {
		sb.WriteByte('\n')
		sb.WriteString(string(b.lines[i]))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(b.lines[to.Line][:to.Col]))
	return sb.String()
}

// offset is the byte offset of p in the joined text.
func (b *buffer) offset(p Pos) int {
	n := 0
	for i := range p.Line {
		n += len(string(b.lines[i])) + 1
	}
	return n + len(string(b.lines[p.Line][:p.Col]))
}

// replace swaps the text between from and to for ins and returns what it removed and the
// position right after the inserted text.
func (b *buffer) replace(from, to Pos, ins string) (string, Pos) {
	removed := b.text(from, to)
	insLines := splitLines(ins)
	n := len(insLines)
	head, tail := b.lines[from.Line][:from.Col], b.lines[to.Line][to.Col:]
	first := make([]rune, 0, len(head)+len(insLines[0])+len(tail))
	first = append(append(first, head...), insLines[0]...)
	newLines := insLines
	newLines[0] = first
	end := Pos{from.Line + n - 1, len(newLines[n-1])}
	newLines[n-1] = append(newLines[n-1], tail...)
	b.lines = slices.Replace(b.lines, from.Line, to.Line+1, newLines...)
	return removed, end
}

// endOf is the position after inserting ins at at.
func endOf(at Pos, ins string) Pos {
	parts := strings.Split(normalize(ins), "\n")
	last := len([]rune(parts[len(parts)-1]))
	if len(parts) == 1 {
		return Pos{at.Line, at.Col + last}
	}
	return Pos{at.Line + len(parts) - 1, last}
}

// before reports whether a is strictly before b.
func before(a, b Pos) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
}

// step is one undo step: what was removed and inserted at a position, and the cursor around it.
// u and ctrl+r in NORMAL take every step of a group and put the cursor at the home of the first.
type step struct {
	at              Pos
	removed, insert string
	before, after   Pos
	group           uint64
	home            Pos
}
