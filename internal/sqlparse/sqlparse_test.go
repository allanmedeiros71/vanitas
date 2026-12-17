package sqlparse

import (
	"math/rand"
	"reflect"
	"testing"
)

func texts(sql, dialect string, t *testing.T) []string {
	t.Helper()
	var out []string
	for _, s := range Split(sql, dialect) {
		if sql[s.Start:s.End] != s.Text {
			t.Errorf("%q: sql[%d:%d] = %q, want %q", sql, s.Start, s.End, sql[s.Start:s.End], s.Text)
		}
		out = append(out, s.Text)
	}
	return out
}

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dialect, sql string
		want               []string
	}{
		{"quote escape", "postgres", `SELECT 'it''s; ok'; SELECT 2`, []string{`SELECT 'it''s; ok'`, "SELECT 2"}},
		{"pg ident", "postgres", `SELECT "a;""b" FROM t; SELECT 2`, []string{`SELECT "a;""b" FROM t`, "SELECT 2"}},
		{"pg E string", "postgres", `SELECT E'a\';b'; SELECT 2`, []string{`SELECT E'a\';b'`, "SELECT 2"}},
		{"pg e backslash", "postgres", `SELECT e'a\\'; SELECT 2`, []string{`SELECT e'a\\'`, "SELECT 2"}},
		{"pg plain string no backslash", "postgres", `SELECT 'a\'; SELECT 2`, []string{`SELECT 'a\'`, "SELECT 2"}},
		{"pg E after word is not E string", "postgres", `SELECT tE'a\'; SELECT 2`, []string{`SELECT tE'a\'`, "SELECT 2"}},
		{"pg nested comment", "postgres", `SELECT 1 /* a /* ; */ ; */ + 1; SELECT 2`, []string{`SELECT 1 /* a /* ; */ ; */ + 1`, "SELECT 2"}},
		{"mysql not nested", "mysql", `SELECT 1 /* a /* ; */ + 1; SELECT 2`, []string{`SELECT 1 /* a /* ; */ + 1`, "SELECT 2"}},
		{"pg dollar empty", "postgres", `SELECT $$a;b$$; SELECT 2`, []string{`SELECT $$a;b$$`, "SELECT 2"}},
		{"pg dollar tag", "postgres", `SELECT $body$ x; $$y$$; $body$; SELECT 2`, []string{`SELECT $body$ x; $$y$$; $body$`, "SELECT 2"}},
		{"pg param not quote", "postgres", `SELECT $1; SELECT $2`, []string{"SELECT $1", "SELECT $2"}},
		{"pg dollar after word", "postgres", `SELECT a$$; SELECT 2$$`, []string{"SELECT a$$", "SELECT 2$$"}},
		{"pg dollar digit tag", "postgres", `SELECT $1a$; SELECT 2`, []string{"SELECT $1a$", "SELECT 2"}},
		{"pg dollar tag digits", "postgres", `SELECT $a1$ ; $a1$; SELECT 2`, []string{"SELECT $a1$ ; $a1$", "SELECT 2"}},
		{"pg lone dollar", "postgres", `SELECT $; SELECT 2`, []string{"SELECT $", "SELECT 2"}},
		{"pg line comment", "postgres", "-- a; b\nSELECT 1; -- c; d\nSELECT 2 -- tail", []string{"SELECT 1", "SELECT 2"}},
		{"pg hash is not comment", "postgres", "SELECT 1 # x; SELECT 2", []string{"SELECT 1 # x", "SELECT 2"}},
		{"mysql backslash", "mysql", `SELECT 'a\';b'; SELECT 2`, []string{`SELECT 'a\';b'`, "SELECT 2"}},
		{"mysql dq backslash", "mysql", `SELECT "a\";b"; SELECT 2`, []string{`SELECT "a\";b"`, "SELECT 2"}},
		{"mysql backslash backslash", "mysql", `SELECT 'a\\'; SELECT 2`, []string{`SELECT 'a\\'`, "SELECT 2"}},
		{"mysql backtick", "mysql", "SELECT `a;``b` FROM t; SELECT 2", []string{"SELECT `a;``b` FROM t", "SELECT 2"}},
		{"mysql hash", "mysql", "# x; y\nSELECT 1; # z\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"mysql dash dash space", "mysql", "SELECT 1; -- x; y\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"mysql dash dash tab", "mysql", "SELECT 1; --\tx; y\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"mysql dash dash newline", "mysql", "SELECT 1; --\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"mysql dash dash end", "mysql", "SELECT 1; --", []string{"SELECT 1"}},
		{"mysql 5--3", "mysql", "SELECT 5--3; SELECT 2", []string{"SELECT 5--3", "SELECT 2"}},
		{"mysql single dash", "mysql", "SELECT 5-3; SELECT 2", []string{"SELECT 5-3", "SELECT 2"}},
		{"sqlite 5--3 is comment", "sqlite", "SELECT 5--3; x\n; SELECT 2", []string{"SELECT 5", "SELECT 2"}},
		{"sqlite backtick", "sqlite", "SELECT `a;``b`; SELECT 2", []string{"SELECT `a;``b`", "SELECT 2"}},
		{"sqlite dq", "sqlite", `SELECT "a;""b"; SELECT 2`, []string{`SELECT "a;""b"`, "SELECT 2"}},
		{"sqlite bracket", "sqlite", "SELECT [a;b] FROM t; SELECT 2", []string{"SELECT [a;b] FROM t", "SELECT 2"}},
		{"sqlite no hash", "sqlite", "SELECT 1 # x; SELECT 2", []string{"SELECT 1 # x", "SELECT 2"}},
		{"sqlite no backslash", "sqlite", `SELECT 'a\'; SELECT 2`, []string{`SELECT 'a\'`, "SELECT 2"}},
		{"unknown is sqlite", "oracle", "SELECT [a;b]; SELECT 2", []string{"SELECT [a;b]", "SELECT 2"}},
		{"bracket is not pg", "postgres", "SELECT a[1]; SELECT 2", []string{"SELECT a[1]", "SELECT 2"}},
		{"backtick not pg", "postgres", "SELECT `; SELECT 2", []string{"SELECT `", "SELECT 2"}},
		{"unterminated string", "postgres", "SELECT 1; SELECT 'open; SELECT 3", []string{"SELECT 1", "SELECT 'open; SELECT 3"}},
		{"unterminated ident", "mysql", "SELECT 1; SELECT `open; SELECT 3", []string{"SELECT 1", "SELECT `open; SELECT 3"}},
		{"unterminated bracket", "sqlite", "SELECT 1; SELECT [open; SELECT 3", []string{"SELECT 1", "SELECT [open; SELECT 3"}},
		{"unterminated dollar", "postgres", "SELECT 1; SELECT $$open; SELECT 3", []string{"SELECT 1", "SELECT $$open; SELECT 3"}},
		{"unterminated backslash", "mysql", `SELECT 1; SELECT 'a\`, []string{"SELECT 1", `SELECT 'a\`}},
		{"unterminated comment", "postgres", "SELECT 1; /* open; SELECT 3", []string{"SELECT 1"}},
		{"unterminated nested comment", "postgres", "SELECT 1; /* a /* b */ ; SELECT 3", []string{"SELECT 1"}},
		{"empty statements", "sqlite", ";; SELECT 1;\n;\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"comment only segments", "postgres", "/* a */; -- b\n; SELECT 1", []string{"SELECT 1"}},
		{"empty buffer", "postgres", "", nil},
		{"leading and trailing comments", "postgres", "/* a */ -- b\n SELECT 1 /* c */ -- d", []string{"SELECT 1"}},
		{"inner comment stays", "postgres", "SELECT /* x */ 1", []string{"SELECT /* x */ 1"}},
		{"multibyte", "sqlite", "SELECT 'é;'; SELECT 'ü'", []string{"SELECT 'é;'", "SELECT 'ü'"}},
		{"all whitespace kinds", "sqlite", "\r\n\t\f\vSELECT 1\r\n", []string{"SELECT 1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := texts(tc.sql, tc.dialect, t); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Split(%q, %q) = %q, want %q", tc.sql, tc.dialect, got, tc.want)
			}
		})
	}
}

func TestAt(t *testing.T) {
	t.Parallel()
	scenario := "SELECT id\n  FROM teams;\n\nSELECT 'x;y' AS v; SELECT 3;\n-- only a comment"
	for _, tc := range []struct {
		name, sql string
		line, col int
		offset    int // used when line == 0
		want      string
		found     bool
	}{
		{"line 1 col 1", scenario, 1, 1, 0, "SELECT id\n  FROM teams", true},
		{"line 2 col 12", scenario, 2, 12, 0, "SELECT id\n  FROM teams", true},
		{"line 4 col 10", scenario, 4, 10, 0, "SELECT 'x;y' AS v", true},
		{"line 4 col 20", scenario, 4, 20, 0, "SELECT 3", true},
		{"line 4 col 29", scenario, 4, 29, 0, "SELECT 3", true},
		{"blank line", "SELECT 1;\n\n-- only a comment", 2, 1, 0, "", false},
		{"comment line", "SELECT 1;\n\n-- only a comment", 3, 1, 0, "", false},
		{"right after semicolon belongs to it", "SELECT 1;\nSELECT 2", 1, 10, 0, "SELECT 1", true},
		{"offset 9 after semicolon", "SELECT 1;\nSELECT 2", 0, 0, 9, "SELECT 1", true},
		{"offset 10 next statement", "SELECT 1;\nSELECT 2", 0, 0, 10, "SELECT 2", true},
		{"right after semicolon before comment", "SELECT 1; /* c */ SELECT 2", 0, 0, 9, "SELECT 1", true},
		{"semicolon inside open string is no terminator", "SELECT 'a;", 0, 0, 10, "SELECT 'a;", true},
		{"p-1 rule on trailing blank", "SELECT 1;\n", 1, 10, 0, "SELECT 1", true},
		{"second line start", "SELECT 1;\nSELECT 2", 2, 1, 0, "SELECT 2", true},
		{"empty buffer", "", 0, 0, 0, "", false},
		{"end without semicolon", "SELECT 1", 0, 0, 8, "SELECT 1", true},
		{"offset past end clamps", "SELECT 1", 0, 0, 99, "SELECT 1", true},
		{"negative offset clamps", "SELECT 1", 0, 0, -3, "SELECT 1", true},
		{"inside comment belongs to next", "SELECT 1; /* c */ SELECT 2", 0, 0, 13, "SELECT 2", true},
		{"after semicolon before comment", "SELECT 1; -- c", 0, 0, 9, "SELECT 1", true},
		{"after dashes", "SELECT 1; -- c", 0, 0, 12, "", false},
		{"start of comment-only buffer", "-- c", 0, 0, 0, "", false},
		{"at len after semicolon", "SELECT 1;", 0, 0, 9, "SELECT 1", true},
		{"multibyte before cursor", "SELECT 'é'; SELECT 2", 1, 14, 0, "SELECT 2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			off := tc.offset
			if tc.line > 0 {
				off = Offset(tc.sql, tc.line, tc.col)
			}
			got, ok := At(tc.sql, "postgres", off)
			if ok != tc.found || got.Text != tc.want {
				t.Fatalf("At(%d) = %q, %v; want %q, %v", off, got.Text, ok, tc.want, tc.found)
			}
			if ok && tc.sql[got.Start:got.End] != got.Text {
				t.Errorf("Start/End do not slice Text: %+v", got)
			}
		})
	}
}

func TestOffset(t *testing.T) {
	t.Parallel()
	sql := "ab\néü x\n"
	for _, tc := range []struct{ line, col, want int }{
		{1, 1, 0},
		{1, 2, 1},
		{1, 3, 2},
		{1, 99, 2},
		{2, 1, 3},
		{2, 2, 5},
		{2, 3, 7},
		{2, 99, 9},
		{3, 1, 10},
		{3, 5, 10},
		{9, 1, 10},
	} {
		if got := Offset(sql, tc.line, tc.col); got != tc.want {
			t.Errorf("Offset(%d, %d) = %d, want %d", tc.line, tc.col, got, tc.want)
		}
	}
	if got := Offset("abc", 2, 1); got != 3 {
		t.Errorf("line past end = %d, want 3", got)
	}
}

func TestRobustness(t *testing.T) {
	t.Parallel()
	alphabet := []string{"'", ";", `"`, "$", "/", "*", "-", "#", "[", "]", `\`, " ", "\n", "`", "a", "E", "e", "1", "_", "é"}
	rng := rand.New(rand.NewSource(1))
	for _, dialect := range []string{"postgres", "mysql", "sqlite"} {
		for range 1000 {
			var buf []byte
			for range rng.Intn(40) {
				buf = append(buf, alphabet[rng.Intn(len(alphabet))]...)
			}
			sql := string(buf)
			for _, s := range Split(sql, dialect) {
				if sql[s.Start:s.End] != s.Text || s.Text == "" {
					t.Fatalf("%s %q: bad statement %+v", dialect, sql, s)
				}
			}
			for off := -1; off <= len(sql)+1; off++ {
				if s, ok := At(sql, dialect, off); ok && sql[s.Start:s.End] != s.Text {
					t.Fatalf("%s %q at %d: bad statement %+v", dialect, sql, off, s)
				}
			}
		}
	}
}
