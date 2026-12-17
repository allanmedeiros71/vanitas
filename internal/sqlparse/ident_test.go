package sqlparse

import "testing"

func TestNeedsQuote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dialect string
		want          bool
	}{
		{"users", "postgres", false},
		{"we ird", "sqlite", true},
		{`we"ird`, "postgres", true},
		{"we`ird", "mysql", true},
		{"1abc", "sqlite", true},
		{`""`, "postgres", true},
		{"", "sqlite", true},
		{"order", "mysql", true},
		{"ORDER", "sqlite", true},
		{"USER", "postgres", true},
		{"Users", "postgres", true},
		{"Users", "mysql", false},
		{"Users", "sqlite", false},
		{"_x1", "postgres", false},
		{"a9", "sqlite", false},
		{"a-b", "mysql", true},
		{"é", "sqlite", true},
		{"with", "sqlite", true},
		{"within", "sqlite", false},
	} {
		if got := NeedsQuote(tc.name, tc.dialect); got != tc.want {
			t.Errorf("NeedsQuote(%q, %q) = %v, want %v", tc.name, tc.dialect, got, tc.want)
		}
	}
}
