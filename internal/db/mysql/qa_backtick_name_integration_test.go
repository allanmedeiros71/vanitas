//go:build integration

package mysql_test

import (
	"context"
	"strings"
	"testing"
)

// A table whose name holds a backtick, the identifier quote itself (S-02-09): Columns,
// PrimaryKey and Indexes must read it through placeholders.
func TestBacktickTableName(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		if _, err := c.Exec(ctx, "CREATE TABLE `we``ird name` (`id` int NOT NULL, `c` int, PRIMARY KEY (`id`), KEY `ix``c` (`c`))"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE `we``ird name`") })
		in := c.Introspector()
		r := ref("app", "we`ird name")
		cols, err := in.Columns(ctx, r)
		if err != nil || len(cols) != 2 || cols[0].Name != "id" || cols[1].Name != "c" || !cols[1].Nullable {
			t.Errorf("columns = %+v, %v", cols, err)
		}
		pk, err := in.PrimaryKey(ctx, r)
		if err != nil || strings.Join(pk, ",") != "id" {
			t.Errorf("primary key = %v, %v", pk, err)
		}
		idx, err := in.Indexes(ctx, r)
		if err != nil || len(idx) != 2 {
			t.Fatalf("indexes = %+v, %v", idx, err)
		}
		got := map[string]string{}
		for _, ix := range idx {
			got[ix.Name] = strings.Join(ix.Columns, "+")
		}
		if got["PRIMARY"] != "id" || got["ix`c"] != "c" {
			t.Errorf("indexes = %v", got)
		}
	})
}
