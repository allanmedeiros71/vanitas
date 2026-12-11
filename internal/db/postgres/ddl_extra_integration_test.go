//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// A primary key and a unique constraint each own an index: neither is repeated as CREATE INDEX,
// a materialized view is recreated as such, and a sequence is not a table or view.
func TestDDLConstraintIndexesAndMaterializedView(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	t.Cleanup(func() { _, _ = c.Exec(ctx, `DROP SCHEMA IF EXISTS ddl_extra CASCADE`) })
	for _, s := range []string{
		`CREATE SCHEMA ddl_extra`,
		`CREATE TABLE ddl_extra.t (id integer PRIMARY KEY, name text UNIQUE)`,
		`CREATE SEQUENCE ddl_extra.sq`,
		`CREATE MATERIALIZED VIEW ddl_extra.mv AS SELECT id FROM ddl_extra.t`,
	} {
		if _, err := c.Exec(ctx, s); err != nil {
			t.Fatalf("setup %q: %v", s, err)
		}
	}
	in := c.Introspector()
	tbl, err := in.DDL(ctx, db.ObjectRef{Schema: "ddl_extra", Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`CONSTRAINT "t_pkey" PRIMARY KEY (id)`, `CONSTRAINT "t_name_key" UNIQUE (name)`} {
		if !strings.Contains(tbl, want) {
			t.Errorf("DDL(t) lacks %q:\n%s", want, tbl)
		}
	}
	if strings.Contains(tbl, "CREATE UNIQUE INDEX") || strings.Count(tbl, "CREATE TABLE") != 1 {
		t.Errorf("DDL(t) repeats a constraint index:\n%s", tbl)
	}
	mv, err := in.DDL(ctx, db.ObjectRef{Schema: "ddl_extra", Name: "mv"})
	if err != nil || !strings.HasPrefix(mv, `CREATE MATERIALIZED VIEW "ddl_extra"."mv" AS`) {
		t.Errorf("DDL(mv) = %q, %v", mv, err)
	}
	for _, name := range []string{"sq", "nosuch"} {
		if _, err := in.DDL(ctx, db.ObjectRef{Schema: "ddl_extra", Name: name}); !errors.Is(err, db.ErrObjectNotFound) {
			t.Errorf("DDL(%s) = %v, want ErrObjectNotFound", name, err)
		}
	}
}
