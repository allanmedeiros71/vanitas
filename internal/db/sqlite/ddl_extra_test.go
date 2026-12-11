package sqlite

import (
	"context"
	"testing"
)

// A table without a stored index statement (its only index is automatic, UNIQUE) has no
// paragraph after the table statement.
func TestDDLTableWithoutStoredIndexes(t *testing.T) {
	t.Parallel()
	const create = "CREATE TABLE plain (a INTEGER UNIQUE, b TEXT)"
	c := openSeed(t, true, create)
	got, err := c.Introspector().DDL(context.Background(), ref("plain"))
	if err != nil {
		t.Fatal(err)
	}
	if want := create + ";"; got != want {
		t.Errorf("DDL(plain) = %q, want %q", got, want)
	}
}
