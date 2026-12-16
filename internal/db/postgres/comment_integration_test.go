//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestColumnsCarryTheirComments(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	t.Cleanup(func() { _, _ = c.Exec(ctx, `DROP TABLE IF EXISTS public.comment_probe`) })
	for _, s := range []string{
		`CREATE TABLE public.comment_probe (id integer, email text)`,
		`COMMENT ON COLUMN public.comment_probe.email IS 'login e-mail'`,
	} {
		if _, err := c.Exec(ctx, s); err != nil {
			t.Fatalf("setup %q: %v", s, err)
		}
	}
	cols, err := c.Introspector().Columns(ctx, db.ObjectRef{Schema: "public", Name: "comment_probe"})
	if err != nil || len(cols) != 2 {
		t.Fatalf("columns = %+v %v", cols, err)
	}
	if cols[0].Comment != "" || cols[1].Comment != "login e-mail" {
		t.Errorf("comments = %q, %q", cols[0].Comment, cols[1].Comment)
	}
}
