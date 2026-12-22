package sqlparse

import (
	"reflect"
	"strings"
	"testing"
)

type lexeme struct {
	kind       TokenKind
	text       string
	terminated bool
}

func lexemes(sql, dialect string) []lexeme {
	var out []lexeme
	for _, t := range Tokens(sql, dialect) {
		out = append(out, lexeme{t.Kind, sql[t.Start:t.End], t.Terminated})
	}
	return out
}

func TestTokens(t *testing.T) {
	t.Parallel()
	w := func(s string) lexeme { return lexeme{TokenWord, s, true} }
	n := func(s string) lexeme { return lexeme{TokenNumber, s, true} }
	str := func(s string) lexeme { return lexeme{TokenString, s, true} }
	q := func(s string) lexeme { return lexeme{TokenQuotedIdent, s, true} }
	com := func(s string) lexeme { return lexeme{TokenComment, s, true} }
	p := func(s string) lexeme { return lexeme{TokenPunct, s, true} }
	open := func(k TokenKind, s string) lexeme { return lexeme{k, s, false} }
	for _, tc := range []struct {
		dialect, sql string
		want         []lexeme
	}{
		{"sqlite", " \t\r\n\f\v", nil},
		{"sqlite", "a_1$ _b é2 Z9z", []lexeme{w("a_1$"), w("_b"), w("é2"), w("Z9z")}},
		{"sqlite", "0 19 1.5e3 2x_ 3,4", []lexeme{n("0"), n("19"), n("1.5e3"), n("2x_"), n("3"), p(","), n("4")}},
		{"sqlite", "a.b<=c;", []lexeme{w("a"), p("."), w("b"), p("<"), p("="), w("c"), p(";")}},
		{"postgres", `'a''b' "c""d" E'x\'y' $$z$$ $t$ $$ $t$`, []lexeme{str("'a''b'"), q(`"c""d"`), str(`E'x\'y'`), str("$$z$$"), str("$t$ $$ $t$")}},
		{"postgres", "$1 e1 E", []lexeme{p("$"), n("1"), w("e1"), w("E")}},
		{"postgres", "`a` [b]", []lexeme{p("`"), w("a"), p("`"), p("["), w("b"), p("]")}},
		{"mysql", "\"a\" `b` [c] $$", []lexeme{str(`"a"`), q("`b`"), p("["), w("c"), p("]"), p("$"), p("$")}},
		{"sqlite", "`b` [c d] E'x'", []lexeme{q("`b`"), q("[c d]"), w("E"), str("'x'")}},
		{"sqlite", "1 -- c\n/* d */ - /", []lexeme{n("1"), com("-- c"), com("/* d */"), p("-"), p("/")}},
		{"mysql", "# c\n1", []lexeme{com("# c"), n("1")}},
		{"postgres", "# c", []lexeme{p("#"), w("c")}},
		{"postgres", "'a", []lexeme{open(TokenString, "'a")}},
		{"mysql", `"a\"`, []lexeme{open(TokenString, `"a\"`)}},
		{"postgres", `"a`, []lexeme{open(TokenQuotedIdent, `"a`)}},
		{"postgres", `E'a\'`, []lexeme{open(TokenString, `E'a\'`)}},
		{"postgres", "$$a", []lexeme{open(TokenString, "$$a")}},
		{"postgres", "$t$a$$", []lexeme{open(TokenString, "$t$a$$")}},
		{"mysql", "`a", []lexeme{open(TokenQuotedIdent, "`a")}},
		{"sqlite", "[a", []lexeme{open(TokenQuotedIdent, "[a")}},
		{"sqlite", "/* a", []lexeme{open(TokenComment, "/* a")}},
		{"postgres", "/* /* */", []lexeme{open(TokenComment, "/* /* */")}},
	} {
		if got := lexemes(tc.sql, tc.dialect); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Tokens(%q, %q) = %v, want %v", tc.sql, tc.dialect, got, tc.want)
		}
	}
}

func TestTokensCoverEveryByte(t *testing.T) {
	t.Parallel()
	for _, sql := range []string{
		`SELECT 'it''s; ok'; SELECT 2`, `SELECT E'a\';b'; SELECT 2`, "SELECT 1 /* a /* ; */ ; */ + 1",
		`SELECT $body$ x; $$y$$; $body$; SELECT $1`, "SELECT `a;``b` FROM t; # x\nSELECT [a;b], 5--3",
		"SELECT 1; SELECT 'open; SELECT 3", "SELECT 'é;'; SELECT 'ü'\r\n", "/* a */ -- b\n SELECT \"c",
	} {
		for _, dialect := range []string{"postgres", "mysql", "sqlite"} {
			end := 0
			for _, tok := range Tokens(sql, dialect) {
				if tok.Start < end || tok.End <= tok.Start || tok.End > len(sql) {
					t.Fatalf("%s %q: token %+v after offset %d", dialect, sql, tok, end)
				}
				if gap := sql[end:tok.Start]; strings.TrimSpace(gap) != "" {
					t.Errorf("%s %q: %q is in no token", dialect, sql, gap)
				}
				end = tok.End
			}
			if strings.TrimSpace(sql[end:]) != "" {
				t.Errorf("%s %q: tail %q is in no token", dialect, sql, sql[end:])
			}
		}
	}
}

func TestSegment(t *testing.T) {
	t.Parallel()
	const sql = "a ';' ; -- ;\n b;c"
	for _, tc := range []struct {
		offset int
		want   string
	}{
		{-3, "a ';' "},
		{0, "a ';' "},
		{6, "a ';' "},
		{7, " -- ;\n b"},
		{15, " -- ;\n b"},
		{16, "c"},
		{17, "c"},
		{99, "c"},
	} {
		start, end := Segment(sql, "sqlite", tc.offset)
		if got := sql[start:end]; got != tc.want {
			t.Errorf("Segment(%d) = %q, want %q", tc.offset, got, tc.want)
		}
	}
	if start, end := Segment("a;", "sqlite", 2); start != 2 || end != 2 {
		t.Errorf("Segment after the last ';' = %d, %d, want 2, 2", start, end)
	}
}
