package sqlparse

import (
	"reflect"
	"strings"
	"testing"
)

// QA edge cases for T-05-04: token kinds per dialect and every unclosed form.

func qaKinds(sql, dialect string) []TokenKind {
	var out []TokenKind
	for _, tok := range Tokens(sql, dialect) {
		out = append(out, tok.Kind)
	}
	return out
}

func TestQATokenKindsPostgres(t *testing.T) {
	t.Parallel()
	sql := `SELECT E'a\'b', $t$x$t$, "Q", a$b, 1.5`
	want := []TokenKind{
		TokenWord, TokenString, TokenPunct, TokenString, TokenPunct,
		TokenQuotedIdent, TokenPunct, TokenWord, TokenPunct, TokenNumber,
	}
	if got := qaKinds(sql, "postgres"); !reflect.DeepEqual(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
	toks := Tokens(sql, "postgres")
	if toks[1].Start != 7 || !toks[1].Terminated {
		t.Errorf("E-string token = %+v, want start 7 and terminated", toks[1])
	}
}

func TestQATokenKindsMySQLAndSQLite(t *testing.T) {
	t.Parallel()
	if got, want := qaKinds("SELECT \"s\", `q`, 'x'", "mysql"),
		[]TokenKind{TokenWord, TokenString, TokenPunct, TokenQuotedIdent, TokenPunct, TokenString}; !reflect.DeepEqual(got, want) {
		t.Errorf("mysql kinds = %v, want %v", got, want)
	}
	if got, want := qaKinds("SELECT \"q\", [b], 'x', `c`", "sqlite"),
		[]TokenKind{TokenWord, TokenQuotedIdent, TokenPunct, TokenQuotedIdent, TokenPunct, TokenString, TokenPunct, TokenQuotedIdent}; !reflect.DeepEqual(got, want) {
		t.Errorf("sqlite kinds = %v, want %v", got, want)
	}
	if got, want := qaKinds("SELECT 1 -- x\n/* y */", "sqlite"),
		[]TokenKind{TokenWord, TokenNumber, TokenComment, TokenComment}; !reflect.DeepEqual(got, want) {
		t.Errorf("comment kinds = %v, want %v", got, want)
	}
}

func TestQATokenUnclosedForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		dialect, sql string
		kind         TokenKind
	}{
		{"postgres", `SELECT "open`, TokenQuotedIdent},
		{"postgres", "SELECT E'open", TokenString},
		{"postgres", "SELECT $t$open", TokenString},
		{"sqlite", "SELECT 'open", TokenString},
		{"mysql", "SELECT `open", TokenQuotedIdent},
		{"sqlite", "SELECT [open", TokenQuotedIdent},
		{"sqlite", "SELECT /* open", TokenComment},
	} {
		toks := Tokens(tc.sql, tc.dialect)
		if len(toks) == 0 {
			t.Fatalf("%s %q: no tokens", tc.dialect, tc.sql)
		}
		last := toks[len(toks)-1]
		if last.Kind != tc.kind || last.Terminated || last.End != len(tc.sql) {
			t.Errorf("%s %q: last token %+v, want kind %v unterminated to the end", tc.dialect, tc.sql, last, tc.kind)
		}
	}
}

func TestQATokensClosedStringIsTerminated(t *testing.T) {
	t.Parallel()
	toks := Tokens("SELECT 'a'", "sqlite")
	if last := toks[len(toks)-1]; last.Kind != TokenString || !last.Terminated {
		t.Errorf("closed string token = %+v, want terminated string", last)
	}
}

// TestQATokenInvariantsOfTheAtStatements covers the TestAt statements that the split invariants miss.
func TestQATokenInvariantsOfTheAtStatements(t *testing.T) {
	t.Parallel()
	for _, sql := range []string{
		"", "SELECT 1;\n\n-- only a comment", "-- c", "SELECT 1;\n", "SELECT 1;\nSELECT 2",
		"SELECT 1;", "SELECT 1", "SELECT 1; -- c", "SELECT 'a;", "SELECT 1; /* c */ SELECT 2",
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

func TestQATokensOnlyWhitespace(t *testing.T) {
	t.Parallel()
	if got := Tokens(" \t\r\n\f\v ", "postgres"); len(got) != 0 {
		t.Errorf("Tokens of whitespace = %+v, want none", got)
	}
}
