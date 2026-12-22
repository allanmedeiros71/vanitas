package sqlparse

// TokenKind says what a token is.
type TokenKind int

// The kinds of token. TokenPunct is any byte that is none of the others.
const (
	TokenWord TokenKind = iota
	TokenNumber
	TokenString
	TokenQuotedIdent
	TokenComment
	TokenPunct
)

// Token is a lexical element of a buffer. Start and End are byte offsets (End exclusive).
// Terminated is false for a string, quoted name or block comment that is never closed.
type Token struct {
	Kind       TokenKind
	Start, End int
	Terminated bool
}

// Tokens lexes sql with the same rules Split uses. Whitespace is not a token.
func Tokens(sql, dialect string) []Token {
	k := kindOf(dialect)
	var out []Token
	for i := 0; i < len(sql); {
		if isSpace(sql[i]) {
			i++
			continue
		}
		t := next(sql, i, k)
		out = append(out, t)
		i = t.End
	}
	return out
}

// next is the token that starts at i.
func next(sql string, i int, k dialectKind) Token {
	end, kind, closed := token(sql, i, k)
	// token only knows what hides a ';': words and numbers reach here as single bytes.
	if kind == TokenPunct {
		switch c := sql[i]; {
		case isWordStart(c):
			end, kind = skipWhile(sql, i, isWordPart), TokenWord
		case isDigit(c):
			end, kind = skipWhile(sql, i, isNumberPart), TokenNumber
		}
	}
	return Token{Kind: kind, Start: i, End: end, Terminated: closed}
}

// Segment returns the bounds of the text between the two top-level ';' around offset, spaces
// and comments included. Right after a ';' it is the next one.
func Segment(sql, dialect string, offset int) (start, end int) {
	segs := scan(sql, kindOf(dialect))
	idx := segmentAt(segs, max(0, min(offset, len(sql))))
	s := segs[idx]
	if idx < len(segs)-1 { // every segment but the last ends with its ';'
		return s.start, s.end - 1
	}
	return s.start, s.end
}

func isSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	}
	return false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWordStart takes every byte of a non-ASCII rune as part of a word.
func isWordStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isWordPart(c byte) bool { return isWordStart(c) || isDigit(c) || c == '$' }

func isNumberPart(c byte) bool { return isWordStart(c) || isDigit(c) || c == '.' }

// skipWhile is the end of the run that starts at i and goes on while ok.
func skipWhile(sql string, i int, ok func(byte) bool) int {
	j := i + 1
	for j < len(sql) && ok(sql[j]) {
		j++
	}
	return j
}
