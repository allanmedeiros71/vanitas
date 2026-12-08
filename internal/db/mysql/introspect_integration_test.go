//go:build integration

package mysql_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func ref(schema, name string) db.ObjectRef {
	return db.ObjectRef{Database: schema, Schema: schema, Name: name}
}

func TestDatabasesAndSchemas(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		in := open(t, s, func(c *db.Config) { c.Database = "" }).Introspector()
		got, err := in.Databases(ctx)
		if err != nil || strings.Join(got, ",") != "app,reports" {
			t.Errorf("databases = %v, %v", got, err)
		}
		schemas, err := in.Schemas(ctx, "reports")
		if err != nil || strings.Join(schemas, ",") != "reports" {
			t.Errorf("schemas = %v, %v", schemas, err)
		}
	})
}

func TestObjects(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		objs, err := open(t, s, nil).Introspector().Objects(context.Background(), "app", "app")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range objs {
			got = append(got, fmt.Sprintf("%s %s %s.%s", o.Kind, o.Name, o.Database, o.Schema))
		}
		want := "table events app.app,table order_items app.app,table orders app.app,table teams app.app,table users app.app," +
			"view active_users app.app,function user_count app.app,trigger orders_audit app.app"
		if strings.Join(got, ",") != want {
			t.Errorf("objects = %v", got)
		}
		empty, err := open(t, s, nil).Introspector().Objects(context.Background(), "reports", "reports")
		if err != nil || len(empty) != 0 {
			t.Errorf("reports objects = %v, %v", empty, err)
		}
	})
}

func TestColumns(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		cols, err := open(t, s, nil).Introspector().Columns(context.Background(), ref("app", "users"))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i, c := range cols {
			if c.Position != i+1 {
				t.Errorf("column %s position %d", c.Name, c.Position)
			}
			got = append(got, fmt.Sprintf("%s:%s:%t", c.Name, c.DBType, c.Nullable))
		}
		want := "id:int:false,team_id:int:true,email:varchar(120):false,name:varchar(80):false,balance:decimal(12,2):false," +
			"external_id:char(36):true,profile:" + s.jsonCol + ":true,avatar:blob:true,created_at:datetime:false"
		if strings.Join(got, ",") != want {
			t.Errorf("columns = %v", got)
		}
		for _, c := range cols {
			switch c.Name {
			case "balance":
				if c.Default == nil || *c.Default != "0.00" && *c.Default != "0" {
					t.Errorf("balance default = %v", c.Default)
				}
			case "id":
				if c.Default != nil {
					t.Errorf("id default = %q", *c.Default)
				}
			}
		}
	})
}

func TestKeysIndexesConstraints(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		in := open(t, s, nil).Introspector()

		pk, err := in.PrimaryKey(ctx, ref("app", "order_items"))
		if err != nil || strings.Join(pk, ",") != "order_id,line_no" {
			t.Errorf("primary key = %v, %v", pk, err)
		}
		pk, err = in.PrimaryKey(ctx, ref("app", "events"))
		if err != nil || len(pk) != 0 {
			t.Errorf("events primary key = %v, %v", pk, err)
		}

		fks, err := in.ForeignKeys(ctx, ref("app", "orders"))
		if err != nil || len(fks) != 1 {
			t.Fatalf("foreign keys = %+v, %v", fks, err)
		}
		fk := fks[0]
		if strings.Join(fk.Columns, ",") != "user_id" || fk.RefSchema != "app" || fk.RefTable != "users" ||
			strings.Join(fk.RefColumns, ",") != "id" || fk.OnUpdate == "" || fk.OnDelete == "" {
			t.Errorf("foreign key = %+v", fk)
		}
		fks, err = in.ForeignKeys(ctx, ref("app", "users"))
		if err != nil || len(fks) != 1 || fks[0].OnDelete != "SET NULL" {
			t.Errorf("users foreign keys = %+v, %v", fks, err)
		}

		idx, err := in.Indexes(ctx, ref("app", "orders"))
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]db.Index{}
		for _, ix := range idx {
			found[ix.Name] = ix
		}
		if ix := found["idx_orders_user_status"]; strings.Join(ix.Columns, ",") != "user_id,status" || ix.Unique || ix.Primary {
			t.Errorf("idx_orders_user_status = %+v", ix)
		}
		if ix := found["PRIMARY"]; !ix.Primary || !ix.Unique || strings.Join(ix.Columns, ",") != "id" {
			t.Errorf("PRIMARY = %+v", ix)
		}

		cons, err := in.Constraints(ctx, ref("app", "orders"))
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[db.ConstraintKind]db.Constraint{}
		for _, c := range cons {
			kinds[c.Kind] = c
		}
		if c := kinds[db.ConstraintCheck]; c.Name != "orders_status_check" || !strings.Contains(c.Definition, "status") {
			t.Errorf("check = %+v", c)
		}
		if c := kinds[db.ConstraintPrimaryKey]; strings.Join(c.Columns, ",") != "id" {
			t.Errorf("primary key constraint = %+v", c)
		}
		if c := kinds[db.ConstraintForeignKey]; strings.Join(c.Columns, ",") != "user_id" {
			t.Errorf("foreign key constraint = %+v", c)
		}
		ucons, err := in.Constraints(ctx, ref("app", "users"))
		if err != nil {
			t.Fatal(err)
		}
		unique := false
		for _, c := range ucons {
			unique = unique || c.Kind == db.ConstraintUnique && strings.Join(c.Columns, ",") == "email"
		}
		if !unique {
			t.Errorf("users constraints = %+v", ucons)
		}
	})
}

func TestEstimatedRowCount(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		if _, err := c.Exec(ctx, "ANALYZE TABLE events"); err != nil {
			// ANALYZE returns a result set; Exec must still succeed.
			t.Fatal(err)
		}
		n, known, err := c.Introspector().EstimatedRowCount(ctx, ref("app", "events"))
		if err != nil || !known || n < 5000 || n > 20000 {
			t.Errorf("events estimate = %d, %v, %v", n, known, err)
		}
		if _, _, err := c.Introspector().EstimatedRowCount(ctx, ref("app", "no_such_table")); err == nil {
			t.Error("missing table did not fail")
		}
		if _, known, err := c.Introspector().EstimatedRowCount(ctx, ref("app", "active_users")); err == nil || known {
			t.Errorf("view estimate: known=%v err=%v", known, err)
		}
	})
}

// TestOddTableName covers a name with a quote: names travel as placeholders (S-02-09).
func TestOddTableName(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		if _, err := c.Exec(ctx, "CREATE TABLE `we'ird name` (`a'b` int NOT NULL, c int, PRIMARY KEY (`a'b`), KEY `ix'c` (c, `a'b`))"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE `we'ird name`") })
		in := c.Introspector()
		r := ref("app", "we'ird name")
		cols, err := in.Columns(ctx, r)
		if err != nil || len(cols) != 2 || cols[0].Name != "a'b" || cols[0].DBType != "int" || cols[1].Nullable != true {
			t.Errorf("columns = %+v, %v", cols, err)
		}
		pk, err := in.PrimaryKey(ctx, r)
		if err != nil || strings.Join(pk, ",") != "a'b" {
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
		if got["PRIMARY"] != "a'b" || got["ix'c"] != "c+a'b" {
			t.Errorf("indexes = %v", got)
		}
	})
}
