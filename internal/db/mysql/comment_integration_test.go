//go:build integration

package mysql_test

import (
	"context"
	"testing"
)

func TestColumnsCarryTheirComments(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE IF EXISTS comment_probe") })
		if _, err := c.Exec(ctx, "CREATE TABLE comment_probe (id int, email varchar(20) COMMENT 'x')"); err != nil {
			t.Fatal(err)
		}
		cols, err := c.Introspector().Columns(ctx, ref("app", "comment_probe"))
		if err != nil || len(cols) != 2 {
			t.Fatalf("columns = %+v %v", cols, err)
		}
		if cols[0].Comment != "" || cols[1].Comment != "x" {
			t.Errorf("comments = %q, %q", cols[0].Comment, cols[1].Comment)
		}
	})
}
