package sqlfmt

import (
	"errors"
	"testing"
)

// QA: MySQL reads "..." as a string and # as a line comment; the other dialects do not.
func TestFormatDialectQuotesAndHashComments(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, dialect, want string }{
		{"select \"from\" # from x\nfrom t", "mysql", "SELECT \"from\" # from x\nFROM t"},
		{"select 1 # c\nfrom t", "mysql", "SELECT 1 # c\nFROM t"},
		{"select \"from\" from t", "sqlite", "SELECT \"from\"\nFROM t"},
		{"select \"from\" from t", "postgres", "SELECT \"from\"\nFROM t"},
	} {
		if got := format(t, tc.in, tc.dialect); got != tc.want {
			t.Errorf("Format(%q, %s)\n got %q\nwant %q", tc.in, tc.dialect, got, tc.want)
		}
	}
}

// QA: the errors do not depend on the dialect: a MySQL string is unterminated like any other,
// and a # that is not a comment outside MySQL leaves its parenthesis open.
func TestFormatDialectErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in, dialect string
		want        error
	}{
		{"select \"abc", "mysql", ErrString},
		{"select 1 # (", "postgres", ErrParens},
		{"select 1 # (", "mysql", nil},
	} {
		got, err := Format(tc.in, tc.dialect)
		if !errors.Is(err, tc.want) {
			t.Errorf("Format(%q, %s) error %v, want %v", tc.in, tc.dialect, err, tc.want)
		}
		if tc.want != nil && got != tc.in {
			t.Errorf("Format(%q, %s) changed the text to %q", tc.in, tc.dialect, got)
		}
	}
}
