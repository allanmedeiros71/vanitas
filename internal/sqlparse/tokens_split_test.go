package sqlparse

import (
	"strings"
	"testing"
)

// TestTokensOfTheSplitStatements checks the token invariants (in order, no overlap, only
// whitespace between them) over the statements of TestSplit and TestAt, in every dialect.
func TestTokensOfTheSplitStatements(t *testing.T) {
	t.Parallel()
	sqls := []string{
		`SELECT 'it''s; ok'; SELECT 2`, `SELECT "a;""b" FROM t; SELECT 2`, `SELECT E'a\';b'; SELECT 2`,
		`SELECT e'a\\'; SELECT 2`, `SELECT 'a\'; SELECT 2`, `SELECT tE'a\'; SELECT 2`,
		`SELECT 1 /* a /* ; */ ; */ + 1; SELECT 2`, `SELECT 1 /* a /* ; */ + 1; SELECT 2`,
		`SELECT $$a;b$$; SELECT 2`, `SELECT $body$ x; $$y$$; $body$; SELECT 2`, `SELECT $1; SELECT $2`,
		`SELECT a$$; SELECT 2$$`, `SELECT $1a$; SELECT 2`, `SELECT $a1$ ; $a1$; SELECT 2`, `SELECT $; SELECT 2`,
		"-- a; b\nSELECT 1; -- c; d\nSELECT 2 -- tail", "SELECT 1 # x; SELECT 2",
		`SELECT 'a\';b'; SELECT 2`, `SELECT "a\";b"; SELECT 2`, `SELECT 'a\\'; SELECT 2`,
		"SELECT `a;``b` FROM t; SELECT 2", "# x; y\nSELECT 1; # z\nSELECT 2", "SELECT 1; -- x; y\nSELECT 2",
		"SELECT 1; --\tx; y\nSELECT 2", "SELECT 1; --\nSELECT 2", "SELECT 1; --", "SELECT 5--3; SELECT 2",
		"SELECT 5-3; SELECT 2", "SELECT 5--3; x\n; SELECT 2", "SELECT `a;``b`; SELECT 2",
		`SELECT "a;""b"; SELECT 2`, "SELECT [a;b] FROM t; SELECT 2", "SELECT 1 # x; SELECT 2",
		`SELECT 'a\'; SELECT 2`, "SELECT [a;b]; SELECT 2", "SELECT a[1]; SELECT 2", "SELECT `; SELECT 2",
		"SELECT 1; SELECT 'open; SELECT 3", "SELECT 1; SELECT `open; SELECT 3",
		"SELECT 1; SELECT [open; SELECT 3", "SELECT 1; SELECT $$open; SELECT 3", `SELECT 1; SELECT 'a\`,
		"SELECT 1; /* open; SELECT 3", "SELECT 1; /* a /* b */ ; SELECT 3", ";; SELECT 1;\n;\nSELECT 2",
		"/* a */; -- b\n; SELECT 1", "/* a */ -- b\n SELECT 1 /* c */ -- d", "SELECT /* x */ 1",
		"SELECT 'é;'; SELECT 'ü'", "\r\n\t\f\vSELECT 1\r\n",
		"SELECT id\n  FROM teams;\n\nSELECT 'x;y' AS v; SELECT 3;\n-- only a comment",
		"SELECT 1; /* c */ SELECT 2", "SELECT 'a;", "SELECT 1; -- c", "SELECT 'é'; SELECT 2",
	}
	for _, sql := range sqls {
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

// TestTokensUnclosedLastToken checks that an unclosed form at the end of a statement is the last
// token, of its kind, and that it is not terminated.
func TestTokensUnclosedLastToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		dialect, sql string
		kind         TokenKind
	}{
		{"postgres", "SELECT 1; SELECT 'open; SELECT 3", TokenString},
		{"mysql", "SELECT 1; SELECT `open; SELECT 3", TokenQuotedIdent},
		{"sqlite", "SELECT 1; SELECT [open; SELECT 3", TokenQuotedIdent},
		{"postgres", "SELECT 1; SELECT $$open; SELECT 3", TokenString},
		{"mysql", `SELECT 1; SELECT 'a\`, TokenString},
		{"postgres", "SELECT 1; /* open; SELECT 3", TokenComment},
		{"postgres", "SELECT 1; /* a /* b */ ; SELECT 3", TokenComment},
	} {
		toks := Tokens(tc.sql, tc.dialect)
		if len(toks) == 0 {
			t.Fatalf("%s %q: no tokens", tc.dialect, tc.sql)
		}
		last := toks[len(toks)-1]
		if last.Kind != tc.kind || last.Terminated || last.End != len(tc.sql) {
			t.Errorf("%s %q: last token %+v, want kind %v unterminated up to the end", tc.dialect, tc.sql, last, tc.kind)
		}
	}
}
