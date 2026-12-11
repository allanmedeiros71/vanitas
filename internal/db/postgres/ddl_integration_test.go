//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestDDL(t *testing.T) {
	ctx := context.Background()
	in := open(t, nil).Introspector()
	got, err := in.DDL(ctx, db.ObjectRef{Schema: "public", Name: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`CREATE TABLE "public"."orders" (`,
		`CONSTRAINT "orders_status_check" CHECK`,
		"FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE",
		"\n\nCREATE INDEX idx_orders_user_status ON public.orders USING btree (user_id, status);",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("DDL(orders) lacks %q:\n%s", want, got)
		}
	}
	view, err := in.DDL(ctx, db.ObjectRef{Schema: "public", Name: "active_users"})
	if err != nil || !strings.HasPrefix(view, `CREATE VIEW "public"."active_users" AS`) {
		t.Errorf("DDL(active_users) = %q, %v", view, err)
	}
	if _, err := in.DDL(ctx, db.ObjectRef{Schema: "public", Name: "nosuch"}); !errors.Is(err, db.ErrObjectNotFound) {
		t.Errorf("DDL(nosuch) = %v, want ErrObjectNotFound", err)
	}
}

func TestDDLOnClosedConnection(t *testing.T) {
	c := open(t, nil)
	in := c.Introspector()
	_ = c.Close()
	if _, err := in.DDL(context.Background(), db.ObjectRef{Schema: "public", Name: "orders"}); err == nil {
		t.Error("DDL on a closed connection succeeded")
	}
}

func TestDDLWeirdTableRecreates(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	t.Cleanup(func() { _, _ = c.Exec(ctx, `DROP SCHEMA IF EXISTS ddl_src, ddl_copy CASCADE`) })
	for _, s := range []string{
		`CREATE SCHEMA ddl_src`,
		`CREATE SCHEMA ddl_copy`,
		`CREATE TABLE ddl_src."we""ird" (
			id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			"co""l" text NOT NULL DEFAULT 'x',
			n integer,
			dbl integer GENERATED ALWAYS AS (n * 2) STORED,
			CONSTRAINT "pos""itive" CHECK (n > 0))`,
		`CREATE INDEX "ix ""q""" ON ddl_src."we""ird" ("co""l")`,
	} {
		if _, err := c.Exec(ctx, s); err != nil {
			t.Fatalf("setup %q: %v", s, err)
		}
	}
	in := c.Introspector()
	ddl, err := in.DDL(ctx, db.ObjectRef{Schema: "ddl_src", Name: `we"ird`})
	if err != nil {
		t.Fatal(err)
	}
	stmts := strings.Split(strings.ReplaceAll(ddl, `"ddl_src".`, `"ddl_copy".`), "\n\n")
	for i, s := range stmts {
		if i > 0 {
			s = strings.ReplaceAll(s, "ddl_src.", "ddl_copy.")
		}
		if _, err := c.Exec(ctx, s); err != nil {
			t.Fatalf("run %q: %v", s, err)
		}
	}
	src, err1 := in.Columns(ctx, db.ObjectRef{Schema: "ddl_src", Name: `we"ird`})
	cp, err2 := in.Columns(ctx, db.ObjectRef{Schema: "ddl_copy", Name: `we"ird`})
	if err1 != nil || err2 != nil || len(src) != 4 || len(src) != len(cp) {
		t.Fatalf("columns src=%+v (%v) copy=%+v (%v)", src, err1, cp, err2)
	}
	for i := range src {
		if src[i].Name != cp[i].Name || src[i].DBType != cp[i].DBType || src[i].Nullable != cp[i].Nullable {
			t.Errorf("column %d differs: %+v vs %+v", i, src[i], cp[i])
		}
	}
}
