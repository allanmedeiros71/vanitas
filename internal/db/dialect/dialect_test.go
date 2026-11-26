package dialect_test

import (
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

func TestDialects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d                                            dialect.Dialect
		name, quoted, ph, lim, lim0, ro, to, explain string
		quoteIn                                      string
	}{
		{
			dialect.Postgres(), "postgres", `"a""b"`, "$1", "LIMIT 500 OFFSET 1000", "LIMIT 500",
			"SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY", "SET statement_timeout = 2000", "EXPLAIN SELECT 1", `a"b`,
		},
		{
			dialect.MySQL(), "mysql", "`a``b`", "?", "LIMIT 500 OFFSET 1000", "LIMIT 500",
			"SET SESSION TRANSACTION READ ONLY", "SET SESSION max_execution_time = 2000", "EXPLAIN SELECT 1", "a`b",
		},
		{
			dialect.SQLite(), "sqlite", `"a""b"`, "?", "LIMIT 500 OFFSET 1000", "LIMIT 500",
			"PRAGMA query_only = ON", "", "EXPLAIN QUERY PLAN SELECT 1", `a"b`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			check := func(what, got, want string) {
				t.Helper()
				if got != want {
					t.Errorf("%s = %q, want %q", what, got, want)
				}
			}
			check("Name", tc.d.Name(), tc.name)
			check("QuoteIdent", tc.d.QuoteIdent(tc.quoteIn), tc.quoted)
			check("Placeholder", tc.d.Placeholder(1), tc.ph)
			check("LimitOffset", tc.d.LimitOffset(500, 1000), tc.lim)
			check("LimitOffset0", tc.d.LimitOffset(500, 0), tc.lim0)
			check("ReadOnlySessionSQL", tc.d.ReadOnlySessionSQL(), tc.ro)
			check("TimeoutSQL", tc.d.TimeoutSQL(2*time.Second), tc.to)
			check("ExplainSQL", tc.d.ExplainSQL("SELECT 1"), tc.explain)
		})
	}
}

func TestPostgresPlaceholderNumbered(t *testing.T) {
	t.Parallel()
	if got := dialect.Postgres().Placeholder(3); got != "$3" {
		t.Errorf("Placeholder(3) = %q", got)
	}
}

func TestQuoteIdentInjection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d    dialect.Dialect
		in   string
		want string
	}{
		{dialect.Postgres(), `drop"; --`, `"drop""; --"`},
		{dialect.SQLite(), `drop"; --`, `"drop""; --"`},
		{dialect.MySQL(), "drop`; --", "`drop``; --`"},
		{dialect.MySQL(), `plain"`, "`plain\"`"},
		{dialect.Postgres(), "", `""`},
	}
	for _, tc := range tests {
		if got := tc.d.QuoteIdent(tc.in); got != tc.want {
			t.Errorf("%s QuoteIdent(%q) = %q, want %q", tc.d.Name(), tc.in, got, tc.want)
		}
	}
}
