//go:build integration

package mysql_test

import (
	"context"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// A UNIQUE key and a CHECK on another table may share a name. Only the CHECK carries a
// definition, so the UNIQUE must not pick up the other table's clause.
func TestConstraintNameSharedWithCheckOnOtherTable(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		if _, err := c.Exec(ctx, "CREATE TABLE qa_chk_other (id int NOT NULL, CONSTRAINT qa_dup CHECK (id > 0))"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE qa_chk_other") })
		if _, err := c.Exec(ctx, "CREATE TABLE qa_chk_main (id int NOT NULL, UNIQUE KEY qa_dup (id))"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE qa_chk_main") })

		cons, err := c.Introspector().Constraints(ctx, ref("app", "qa_chk_main"))
		if err != nil {
			t.Fatal(err)
		}
		if len(cons) != 1 {
			t.Fatalf("constraints = %+v, want one UNIQUE", cons)
		}
		if cons[0].Kind != db.ConstraintUnique || cons[0].Definition != "" {
			t.Errorf("UNIQUE qa_dup = %+v, want kind unique and no definition", cons[0])
		}
	})
}
