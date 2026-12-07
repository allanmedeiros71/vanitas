//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// Functions that belong to an extension are not user objects, so Objects leaves them out
// (T-02-04: pg_depend deptype 'e'). The extension lives in a scratch schema so public stays clean.
func TestExtensionFunctionsAreHidden(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	if _, err := c.Exec(ctx, "CREATE SCHEMA ext_probe"); err != nil {
		t.Fatal(err)
	}
	// Cleanups run last-in first-out: the extension goes before the schema it lives in.
	t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP SCHEMA ext_probe CASCADE") })
	if _, err := c.Exec(ctx, "CREATE EXTENSION citext SCHEMA ext_probe"); err != nil {
		t.Fatalf("create extension: %v", err)
	}
	t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP EXTENSION IF EXISTS citext") })

	// The extension must really have created functions, or the check below proves nothing.
	r, err := c.Query(ctx, `SELECT count(*)::text FROM pg_proc p
		JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'ext_probe'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if rows := readAll(t, r, 10); len(rows) != 1 || rows[0][0].Text == "0" {
		t.Fatalf("citext created no functions: %v", rows)
	}

	objs, err := c.Introspector().Objects(ctx, "", "ext_probe")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objs {
		if o.Kind == db.ObjectFunction || o.Kind == db.ObjectProcedure {
			t.Errorf("extension function listed: %s", o.Name)
		}
	}
}
