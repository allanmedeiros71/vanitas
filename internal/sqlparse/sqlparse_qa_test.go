package sqlparse

import (
	"reflect"
	"testing"
)

// QA edge cases for T-04-01: lexing rules and cursor cases the dev's tests do not cover.
func TestSplitQAEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dialect, sql string
		want               []string
	}{
		{"mysql crlf after dashes", "mysql", "SELECT 1; --\r\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"mysql hash inside string", "mysql", "SELECT '#'; SELECT 2", []string{"SELECT '#'", "SELECT 2"}},
		{"mysql unterminated double quote with escape", "mysql", `SELECT 1; SELECT "a\"; SELECT 2`, []string{"SELECT 1", `SELECT "a\"; SELECT 2`}},
		{"pg E string ending in escaped backslash", "postgres", `SELECT E'\\'; SELECT 2`, []string{`SELECT E'\\'`, "SELECT 2"}},
		{"pg unterminated E string", "postgres", "SELECT 1; SELECT E'a; SELECT 2", []string{"SELECT 1", "SELECT E'a; SELECT 2"}},
		{"pg unbalanced nested comment is unterminated", "postgres", "SELECT 1; /* /* */ SELECT 2", []string{"SELECT 1"}},
		{"pg multiple leading comments", "postgres", "/* a */ /* b */ SELECT 1 -- x", []string{"SELECT 1"}},
		{"pg trailing block comment", "postgres", "SELECT 1; /* a */", []string{"SELECT 1"}},
		{"pg dollar body holds other tags", "postgres", "SELECT $a$ $b$ x $a$; SELECT 2", []string{"SELECT $a$ $b$ x $a$", "SELECT 2"}},
		{"terminators with comment between", "sqlite", "SELECT 1;/* x */;SELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"whitespace only", "postgres", "   \n\t ", nil},
		{"sqlite hash is not comment in string", "sqlite", "SELECT '#'; SELECT 2", []string{"SELECT '#'", "SELECT 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := texts(tc.sql, tc.dialect, t); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Split(%q, %q) = %q, want %q", tc.sql, tc.dialect, got, tc.want)
			}
		})
	}
}

func TestAtQAEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dialect, sql string
		offset             int
		want               string
		found              bool
	}{
		{"mysql cursor inside hash comment", "mysql", "SELECT 1; # c\nSELECT 2", 13, "SELECT 2", true},
		{"mysql cursor right after semicolon before hash", "mysql", "SELECT 1; # c\nSELECT 2", 9, "SELECT 1", true},
		{"cursor in leading whitespace of first", "postgres", "  SELECT 1; SELECT 2", 0, "SELECT 1", true},
		{"trailing blanks after last semicolon", "sqlite", "SELECT 1;   ", 11, "", false},
		{"end after last semicolon and blank", "postgres", "SELECT 1; SELECT 2; ", 20, "", false},
		{"sqlite bracket is one identifier", "sqlite", "SELECT [a;b]; SELECT 2", 12, "SELECT [a;b]", true},
		{"end of buffer inside trailing statement", "postgres", "SELECT 1; SELECT 'x;y", 22, "SELECT 'x;y", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := At(tc.sql, tc.dialect, tc.offset)
			if ok != tc.found || got.Text != tc.want {
				t.Fatalf("At(%q, %q, %d) = %q, %v; want %q, %v", tc.sql, tc.dialect, tc.offset, got.Text, ok, tc.want, tc.found)
			}
			if ok && tc.sql[got.Start:got.End] != got.Text {
				t.Errorf("Start/End do not slice Text: %+v", got)
			}
		})
	}
}

func TestOffsetQAEdges(t *testing.T) {
	t.Parallel()
	if got := Offset("", 1, 1); got != 0 {
		t.Errorf("Offset on empty buffer = %d, want 0", got)
	}
	if got := Offset("", 2, 1); got != 0 {
		t.Errorf("line past end of empty buffer = %d, want 0", got)
	}
	if got := Offset("a\r\nb", 2, 1); got != 3 {
		t.Errorf("Offset after CRLF = %d, want 3", got)
	}
	if got := Offset("a", 1, 5); got != 1 {
		t.Errorf("col past end of single line = %d, want 1", got)
	}
}

func TestNeedsQuoteQAEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dialect string
		want          bool
	}{
		{"select", "postgres", true},
		{"_", "sqlite", false},
		{"Select_", "mysql", false},
		{"CURRENT_DATE", "sqlite", true},
		{"Order", "postgres", true},
		{"a b", "postgres", true},
		{"x-", "mysql", true},
	} {
		if got := NeedsQuote(tc.name, tc.dialect); got != tc.want {
			t.Errorf("NeedsQuote(%q, %q) = %v, want %v", tc.name, tc.dialect, got, tc.want)
		}
	}
}
