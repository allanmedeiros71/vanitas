// Package sqlparse splits an SQL buffer into statements and finds the statement under the
// cursor. It is a single-pass lexer that only knows what hides a ';' (strings, quoted
// identifiers, comments, Postgres dollar quoting); it does not parse SQL.
package sqlparse

import (
	"strings"
	"unicode/utf8"
)

// Statement is one statement of a buffer: Text is trimmed of the whitespace and comments
// around it (comments inside it stay) and has no terminating ';'. Start and End are the
// byte offsets of Text in the buffer (End exclusive).
type Statement struct {
	Text       string
	Start, End int
}

type dialectKind int

const (
	kindSQLite dialectKind = iota
	kindPostgres
	kindMySQL
)

func kindOf(dialect string) dialectKind {
	switch dialect {
	case "postgres":
		return kindPostgres
	case "mysql":
		return kindMySQL
	default:
		return kindSQLite
	}
}

// segment is the buffer between two top-level terminators (the ';' included). first and last
// delimit its significant bytes (no surrounding whitespace or comments); first is -1 when the
// segment holds no statement.
type segment struct {
	start, end  int
	first, last int
}

func (s segment) statement(sql string) (Statement, bool) {
	if s.first < 0 {
		return Statement{}, false
	}
	return Statement{Text: sql[s.first:s.last], Start: s.first, End: s.last}, true
}

// Split returns the non-empty statements of sql, in order.
func Split(sql, dialect string) []Statement {
	var out []Statement
	for _, seg := range scan(sql, kindOf(dialect)) {
		if st, ok := seg.statement(sql); ok {
			out = append(out, st)
		}
	}
	return out
}

// At returns the statement under the cursor, a byte offset between bytes. A cursor right after
// a terminating ';' belongs to that statement; on a blank or comment-only line it finds nothing.
func At(sql, dialect string, offset int) (Statement, bool) {
	segs := scan(sql, kindOf(dialect))
	offset = max(0, min(offset, len(sql)))
	for _, s := range segs[:len(segs)-1] { // the last segment has no terminating ';'
		if s.end == offset {
			if st, ok := s.statement(sql); ok {
				return st, true
			}
		}
	}
	idx := segmentAt(segs, offset)
	if st, ok := segs[idx].statement(sql); ok {
		return st, true
	}
	if offset > 0 {
		return segs[segmentAt(segs, offset-1)].statement(sql)
	}
	return Statement{}, false
}

// segmentAt is the index of the segment holding the byte at p (the last one for p == len).
func segmentAt(segs []segment, p int) int {
	for i, s := range segs {
		if p >= s.start && p < s.end {
			return i
		}
	}
	return len(segs) - 1
}

// Offset converts a 1-based line and rune column to a byte offset. A column past the end of
// the line gives the end of the line; a line past the end gives len(sql).
func Offset(sql string, line, col int) int {
	pos := 0
	for l := 1; l < line; l++ {
		nl := strings.IndexByte(sql[pos:], '\n')
		if nl < 0 {
			return len(sql)
		}
		pos += nl + 1
	}
	for c := 1; c < col && pos < len(sql) && sql[pos] != '\n'; c++ {
		_, size := utf8.DecodeRuneInString(sql[pos:])
		pos += size
	}
	return pos
}

// scan cuts sql at every top-level ';'. The last segment always exists, empty or not.
func scan(sql string, k dialectKind) []segment {
	var segs []segment
	cur := segment{first: -1}
	for i := 0; i < len(sql); {
		c := sql[i]
		switch c {
		case ';':
			cur.end = i + 1
			segs = append(segs, cur)
			cur = segment{start: i + 1, first: -1}
			i++
		case ' ', '\t', '\n', '\r', '\f', '\v':
			i++
		default:
			next, comment := token(sql, i, k)
			if !comment {
				if cur.first < 0 {
					cur.first = i
				}
				cur.last = next
			}
			i = next
		}
	}
	cur.end = len(sql)
	return append(segs, cur)
}

// token lexes what starts at i and returns where it ends and whether it is a comment. Anything
// unterminated runs to the end of the buffer.
func token(sql string, i int, k dialectKind) (int, bool) {
	c := sql[i]
	switch c {
	case '\'':
		return skipQuoted(sql, i, '\'', k == kindMySQL), false
	case '"':
		return skipQuoted(sql, i, '"', k == kindMySQL), false
	case '`':
		if k != kindPostgres {
			return skipQuoted(sql, i, '`', false), false
		}
	case '[':
		if k == kindSQLite {
			return skipBracket(sql, i), false
		}
	case '#', '-', '/':
		if end, ok := comment(sql, i, k); ok {
			return end, true
		}
	case 'E', 'e', '$':
		if k == kindPostgres {
			return postgresLiteral(sql, i), false
		}
	}
	return i + 1, false
}

// postgresLiteral lexes an `E'...'` string or a dollar-quoted span at i, or just the byte at i
// when it starts neither (they must not follow a letter, digit or '_').
func postgresLiteral(sql string, i int) int {
	if wordByte(sql, i-1) {
		return i + 1
	}
	if sql[i] == '$' {
		if end, ok := skipDollar(sql, i); ok {
			return end
		}
	} else if i+1 < len(sql) && sql[i+1] == '\'' {
		return skipQuoted(sql, i+1, '\'', true)
	}
	return i + 1
}

// comment skips the comment that starts at i, if one does.
func comment(sql string, i int, k dialectKind) (int, bool) {
	switch sql[i] {
	case '#':
		return skipLine(sql, i), k == kindMySQL
	case '-':
		return skipLine(sql, i), lineComment(sql, i, k)
	}
	if i+1 < len(sql) && sql[i+1] == '*' {
		return skipBlock(sql, i, k == kindPostgres), true
	}
	return 0, false
}

func lineComment(sql string, i int, k dialectKind) bool {
	if i+1 >= len(sql) || sql[i+1] != '-' {
		return false
	}
	if k != kindMySQL || i+2 >= len(sql) {
		return true
	}
	switch sql[i+2] {
	case ' ', '\t', '\n', '\r':
		return true
	}
	return false
}

// wordByte reports whether sql[i] exists and is a letter, digit or '_'.
func wordByte(sql string, i int) bool {
	if i < 0 {
		return false
	}
	c := sql[i]
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// skipQuoted skips a span opened by q at i, with a doubled q as the escape and, when
// backslash is set, `\` escaping the next byte.
func skipQuoted(sql string, i int, q byte, backslash bool) int {
	n := len(sql)
	for j := i + 1; j < n; {
		switch c := sql[j]; {
		case backslash && c == '\\':
			j += 2
		case c == q && j+1 < n && sql[j+1] == q:
			j += 2
		case c == q:
			return j + 1
		default:
			j++
		}
	}
	return n
}

func skipBracket(sql string, i int) int {
	if end := strings.IndexByte(sql[i:], ']'); end >= 0 {
		return i + end + 1
	}
	return len(sql)
}

func skipLine(sql string, i int) int {
	if end := strings.IndexByte(sql[i:], '\n'); end >= 0 {
		return i + end
	}
	return len(sql)
}

func skipBlock(sql string, i int, nested bool) int {
	depth := 1
	for j := i + 2; j < len(sql); {
		switch {
		case strings.HasPrefix(sql[j:], "*/"):
			depth--
			j += 2
			if depth == 0 {
				return j
			}
		case nested && strings.HasPrefix(sql[j:], "/*"):
			depth++
			j += 2
		default:
			j++
		}
	}
	return len(sql)
}

// skipDollar skips a Postgres dollar-quoted span opened at i; ok is false when sql[i] is not
// the start of one (`$1` is a parameter).
func skipDollar(sql string, i int) (int, bool) {
	j := i + 1
	for ; j < len(sql); j++ {
		c := sql[j]
		isLetter := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !isLetter && (j == i+1 || c < '0' || c > '9') {
			break
		}
	}
	if j >= len(sql) || sql[j] != '$' {
		return 0, false
	}
	delim := sql[i : j+1]
	if end := strings.Index(sql[j+1:], delim); end >= 0 {
		return j + 1 + end + len(delim), true
	}
	return len(sql), true
}
