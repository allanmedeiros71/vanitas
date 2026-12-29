// Package sqlfmt formats SQL by changing only whitespace and the case of reserved keywords. It
// works on tokens and does not parse SQL: when a rule could change the meaning, the original
// whitespace is kept.
package sqlfmt

import (
	"errors"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

// The reasons Format refuses a text.
var (
	ErrString  = errors.New("unterminated string")
	ErrComment = errors.New("unterminated comment")
	ErrParens  = errors.New("unbalanced parentheses")
)

// token is a sqlparse token with what formatting needs to know about it.
type token struct {
	kind sqlparse.TokenKind
	text string
	gap  string // the whitespace before it
	kw   string // the keyword in upper case, "" when it is not one
}

// is reports whether t is the punctuation byte p.
func (t token) is(p string) bool { return t.kind == sqlparse.TokenPunct && t.text == p }

func (t token) comment() bool { return t.kind == sqlparse.TokenComment }

func (t token) lineComment() bool { return t.comment() && !strings.HasPrefix(t.text, "/*") }

// newline reports whether a line break separates t from the token before it.
func (t token) newline() bool { return strings.Contains(t.gap, "\n") }

// out is what is written for t.
func (t token) out() string {
	if t.kw != "" {
		return t.kw
	}
	return t.text
}

// Format returns sql laid out for reading in the dialect "postgres", "mysql" or "sqlite". On an
// error the text is returned unchanged.
func Format(sql, dialect string) (string, error) {
	toks, err := lex(sql, dialect)
	if err != nil {
		return sql, err
	}
	var w writer
	for len(toks) > 0 {
		end := 0
		for end < len(toks) && !toks[end].is(";") {
			end++
		}
		body, semi := toks[:end], end < len(toks)
		if semi {
			end++
		}
		w.statement(body, semi)
		toks = toks[end:]
	}
	return w.b.String(), nil
}

// lex returns the tokens of sql, or why it cannot be formatted.
func lex(sql, dialect string) ([]token, error) {
	raw := sqlparse.Tokens(sql, dialect)
	out := make([]token, len(raw))
	prev := 0
	for i, r := range raw {
		if !r.Terminated {
			if r.Kind == sqlparse.TokenComment {
				return nil, ErrComment
			}
			return nil, ErrString
		}
		out[i] = token{kind: r.Kind, text: sql[r.Start:r.End], gap: sql[prev:r.Start]}
		prev = r.End
		if r.Kind == sqlparse.TokenWord {
			out[i].kw = keyword(out, i)
		}
	}
	return out, checkParens(out)
}

// keyword is the upper case of toks[i] when it is a reserved word used as one: not a qualified
// name (t.order) and not a parameter or variable (:from, @set).
func keyword(toks []token, i int) string {
	up := upperASCII(toks[i].text)
	if !reserved[up] {
		return ""
	}
	if i > 0 {
		p := toks[i-1]
		if p.is(".") || toks[i].gap == "" && (p.is("@") || p.is("$") || singleColon(toks, i-1)) {
			return ""
		}
	}
	return up
}

// singleColon reports whether toks[i] is a ':' that is not part of a "::" cast.
func singleColon(toks []token, i int) bool {
	return toks[i].is(":") && (i == 0 || toks[i].gap != "" || !toks[i-1].is(":"))
}

// checkParens requires the parentheses of every statement to match.
func checkParens(toks []token) error {
	depth := 0
	for _, t := range toks {
		switch {
		case t.is("("):
			depth++
		case t.is(")"):
			depth--
			if depth < 0 {
				return ErrParens
			}
		case t.is(";") && depth != 0:
			return ErrParens
		}
	}
	if depth != 0 {
		return ErrParens
	}
	return nil
}

// writer builds the result, one statement at a time.
type writer struct {
	b           strings.Builder
	lineComment bool // the last thing written is a line comment: a line break must follow
}

func (w *writer) write(sep, text string, lineComment bool) {
	w.b.WriteString(sep)
	w.b.WriteString(text)
	w.lineComment = lineComment
}

// statement writes the tokens between two ';' and, when semi is set, the ';' that ends them.
func (w *writer) statement(toks []token, semi bool) {
	// comments on the line of the previous ';' stay there
	for w.b.Len() > 0 && len(toks) > 0 && toks[0].comment() && !toks[0].newline() {
		w.write(" ", toks[0].text, toks[0].lineComment())
		toks = toks[1:]
	}
	if len(toks) > 0 {
		sep := ""
		if w.b.Len() > 0 {
			sep = "\n\n"
		}
		text := layout(toks)
		w.write(sep, text, toks[len(toks)-1].lineComment())
	}
	if !semi {
		return
	}
	sep := ""
	if w.lineComment {
		sep = "\n"
	}
	w.write(sep, ";", false)
}
