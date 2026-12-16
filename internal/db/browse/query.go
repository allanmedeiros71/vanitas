// Package browse builds and runs the page and count queries of a table tab. Every read runs
// as one statement inside a read-only transaction, so nothing typed in a WHERE filter writes.
package browse

import (
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// Order is one ORDER BY item; Column is a result column name.
type Order struct {
	Column string
	Desc   bool
}

// Query is one read of a table tab.
type Query struct {
	Object db.ObjectRef
	Where  string  // as typed by the user; "" = no filter
	Order  []Order // nil = no ORDER BY
	Limit  int     // > 0
	Offset int     // >= 0
}

// Table returns the qualified, quoted name of ref in the dialect.
func Table(d dialect.Dialect, ref db.ObjectRef) string {
	switch d.Name() {
	case "postgres":
		return d.QuoteIdent(ref.Schema) + "." + d.QuoteIdent(ref.Name)
	case "mysql":
		return d.QuoteIdent(ref.Database) + "." + d.QuoteIdent(ref.Name)
	default:
		return d.QuoteIdent(ref.Name)
	}
}

// whereClause wraps the user's filter as typed. The newline keeps a trailing line comment
// from swallowing the closing parenthesis.
func whereClause(where string) string {
	if strings.TrimSpace(where) == "" {
		return ""
	}
	return " WHERE (" + where + "\n)"
}

// PageSQL returns the statement that reads one page of q.
func PageSQL(d dialect.Dialect, q Query) string {
	var b strings.Builder
	b.WriteString("SELECT * FROM " + Table(d, q.Object) + whereClause(q.Where))
	for i, o := range q.Order {
		if i == 0 {
			b.WriteString(" ORDER BY ")
		} else {
			b.WriteString(", ")
		}
		b.WriteString(d.QuoteIdent(o.Column))
		if o.Desc {
			b.WriteString(" DESC")
		} else {
			b.WriteString(" ASC")
		}
	}
	b.WriteString(" " + d.LimitOffset(q.Limit, q.Offset))
	return b.String()
}

// CountSQL returns the statement that counts the rows of q (no ORDER BY, no LIMIT).
func CountSQL(d dialect.Dialect, q Query) string {
	return "SELECT COUNT(*) FROM " + Table(d, q.Object) + whereClause(q.Where)
}
