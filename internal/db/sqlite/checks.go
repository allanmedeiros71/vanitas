package sqlite

import (
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

type tokenKind int

const (
	tokWord   tokenKind = iota // unquoted keyword or identifier
	tokQuoted                  // "ident", `ident` or [ident]
	tokString                  // 'literal'
	tokPunct                   // any other single character
)

type token struct {
	kind       tokenKind
	text       string // the identifier without quotes for tokWord and tokQuoted
	start, end int    // byte offsets in the statement
}

// scanChecks finds the CHECK constraints of a CREATE TABLE statement. Strings, quoted
// identifiers and comments are skipped, so a "CHECK" inside them is ignored. The definition
// is the balanced-parenthesis expression after the keyword, parentheses included; the name
// comes from a preceding CONSTRAINT <name>.
func scanChecks(stmt string) []db.Constraint {
	toks := tokenize(stmt)
	var out []db.Constraint
	for i := 0; i+1 < len(toks); i++ {
		if !isKeyword(toks[i], "CHECK") || toks[i+1].text != "(" || toks[i+1].kind != tokPunct {
			continue
		}
		end := closingParen(toks, i+1)
		if end < 0 {
			break
		}
		c := db.Constraint{Kind: db.ConstraintCheck, Definition: stmt[toks[i+1].start:toks[end].end]}
		if i >= 2 && isKeyword(toks[i-2], "CONSTRAINT") && isIdent(toks[i-1]) {
			c.Name = toks[i-1].text
		}
		out = append(out, c)
		i = end
	}
	return out
}

func isKeyword(t token, kw string) bool {
	return t.kind == tokWord && strings.EqualFold(t.text, kw)
}

func isIdent(t token) bool { return t.kind == tokWord || t.kind == tokQuoted }

// closingParen returns the index of the parenthesis closing toks[open], or -1.
func closingParen(toks []token, open int) int {
	depth := 0
	for j := open; j < len(toks); j++ {
		if toks[j].kind != tokPunct {
			continue
		}
		switch toks[j].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// tokenize splits a statement into words, quoted identifiers, string literals and
// punctuation, dropping whitespace and comments.
func tokenize(s string) []token {
	var toks []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case strings.HasPrefix(s[i:], "--"):
			i = skipTo(s, i+2, "\n")
		case strings.HasPrefix(s[i:], "/*"):
			i = skipTo(s, i+2, "*/")
		case c == '\'':
			i = appendQuoted(&toks, s, i, tokString, '\'')
		case c == '"' || c == '`':
			i = appendQuoted(&toks, s, i, tokQuoted, c)
		case c == '[':
			end := skipTo(s, i+1, "]")
			toks = append(toks, token{tokQuoted, strings.TrimSuffix(s[i+1:end], "]"), i, end})
			i = end
		case isWordByte(c):
			j := i
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			toks = append(toks, token{tokWord, s[i:j], i, j})
			i = j
		default:
			toks = append(toks, token{tokPunct, s[i : i+1], i, i + 1})
			i++
		}
	}
	return toks
}

// skipTo returns the offset just past the next sep at or after i, or len(s).
func skipTo(s string, i int, sep string) int {
	k := strings.Index(s[i:], sep)
	if k < 0 {
		return len(s)
	}
	return i + k + len(sep)
}

// appendQuoted reads a token quoted with q (a doubled q is an escaped q) starting at i, appends
// it and returns the offset after it. An unterminated quote runs to the end.
func appendQuoted(toks *[]token, s string, i int, kind tokenKind, q byte) int {
	var b strings.Builder
	j := i + 1
	for j < len(s) {
		if s[j] != q {
			b.WriteByte(s[j])
			j++
			continue
		}
		if j+1 < len(s) && s[j+1] == q {
			b.WriteByte(q)
			j += 2
			continue
		}
		j++
		break
	}
	*toks = append(*toks, token{kind, b.String(), i, j})
	return j
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
