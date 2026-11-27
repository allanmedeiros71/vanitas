// Package dialect holds the SQL differences between the supported databases.
package dialect

import (
	"fmt"
	"strings"
	"time"
)

// Dialect renders the SQL fragments that differ between databases.
type Dialect interface {
	// Name is the driver name: "postgres", "mysql" or "sqlite".
	Name() string
	// QuoteIdent quotes an identifier, doubling the quote character inside it.
	QuoteIdent(string) string
	// Placeholder returns the bind marker for the 1-based argument i.
	Placeholder(i int) string
	// LimitOffset returns the paging clause; the offset is omitted when zero.
	LimitOffset(limit, offset int) string
	// ReadOnlySessionSQL returns the statement that makes the session read-only.
	ReadOnlySessionSQL() string
	// TimeoutSQL returns the statement that sets the statement timeout, or "" when unsupported.
	TimeoutSQL(d time.Duration) string
	// ExplainSQL wraps a query in the database's EXPLAIN form.
	ExplainSQL(sql string) string
}

type dialect struct {
	name        string
	quote       string
	numbered    bool
	readOnly    string
	timeoutFmt  string
	explainPref string
}

// Postgres returns the PostgreSQL dialect.
func Postgres() Dialect {
	return dialect{
		"postgres", `"`, true, "SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY",
		"SET statement_timeout = %d", "EXPLAIN ",
	}
}

// MySQL returns the MySQL and MariaDB dialect.
func MySQL() Dialect {
	return dialect{
		"mysql", "`", false, "SET SESSION TRANSACTION READ ONLY",
		"SET SESSION max_execution_time = %d", "EXPLAIN ",
	}
}

// SQLite returns the SQLite dialect.
func SQLite() Dialect {
	return dialect{"sqlite", `"`, false, "PRAGMA query_only = ON", "", "EXPLAIN QUERY PLAN "}
}

func (d dialect) Name() string { return d.name }

func (d dialect) QuoteIdent(s string) string {
	return d.quote + strings.ReplaceAll(s, d.quote, d.quote+d.quote) + d.quote
}

func (d dialect) Placeholder(i int) string {
	if d.numbered {
		return fmt.Sprintf("$%d", i)
	}
	return "?"
}

func (d dialect) LimitOffset(limit, offset int) string {
	if offset == 0 {
		return fmt.Sprintf("LIMIT %d", limit)
	}
	return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
}

func (d dialect) ReadOnlySessionSQL() string { return d.readOnly }

func (d dialect) TimeoutSQL(t time.Duration) string {
	if d.timeoutFmt == "" {
		return ""
	}
	return fmt.Sprintf(d.timeoutFmt, t.Milliseconds())
}

func (d dialect) ExplainSQL(sql string) string { return d.explainPref + sql }
