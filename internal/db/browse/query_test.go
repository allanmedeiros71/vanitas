package browse

import (
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

func TestTable(t *testing.T) {
	t.Parallel()
	ref := db.ObjectRef{Database: "app", Schema: "public", Name: "users"}
	weird := db.ObjectRef{Database: "app", Schema: "public", Name: "we\"ird"}
	tick := db.ObjectRef{Database: "app", Schema: "public", Name: "we`ird"}
	for _, tc := range []struct {
		d    dialect.Dialect
		ref  db.ObjectRef
		want string
	}{
		{dialect.Postgres(), ref, `"public"."users"`},
		{dialect.MySQL(), ref, "`app`.`users`"},
		{dialect.SQLite(), ref, `"users"`},
		{dialect.Postgres(), weird, `"public"."we""ird"`},
		{dialect.SQLite(), weird, `"we""ird"`},
		{dialect.MySQL(), tick, "`app`.`we``ird`"},
	} {
		if got := Table(tc.d, tc.ref); got != tc.want {
			t.Errorf("Table(%s, %v) = %q, want %q", tc.d.Name(), tc.ref, got, tc.want)
		}
		if got := CountSQL(tc.d, Query{Object: tc.ref}); got != "SELECT COUNT(*) FROM "+tc.want {
			t.Errorf("CountSQL = %q", got)
		}
	}
}

func TestPageSQL(t *testing.T) {
	t.Parallel()
	ref := db.ObjectRef{Database: "app", Schema: "public", Name: "users"}
	for _, tc := range []struct {
		name string
		d    dialect.Dialect
		q    Query
		want string
	}{
		{
			"where and page", dialect.SQLite(),
			Query{Object: ref, Where: "team_id = 2", Limit: 40, Offset: 40},
			"SELECT * FROM \"users\" WHERE (team_id = 2\n) LIMIT 40 OFFSET 40",
		},
		{
			"blank where", dialect.SQLite(),
			Query{Object: ref, Where: "  ", Limit: 40, Offset: 40},
			`SELECT * FROM "users" LIMIT 40 OFFSET 40`,
		},
		{
			"order pg", dialect.Postgres(),
			Query{Object: ref, Order: []Order{{Column: "we\"ird"}, {Column: "id", Desc: true}}, Limit: 5},
			`SELECT * FROM "public"."users" ORDER BY "we""ird" ASC, "id" DESC LIMIT 5`,
		},
		{
			"order sqlite", dialect.SQLite(),
			Query{Object: ref, Order: []Order{{Column: "we\"ird"}}, Limit: 5},
			`SELECT * FROM "users" ORDER BY "we""ird" ASC LIMIT 5`,
		},
		{
			"order mysql", dialect.MySQL(),
			Query{Object: ref, Order: []Order{{Column: "we`ird", Desc: true}}, Limit: 5},
			"SELECT * FROM `app`.`users` ORDER BY `we``ird` DESC LIMIT 5",
		},
	} {
		if got := PageSQL(tc.d, tc.q); got != tc.want {
			t.Errorf("%s: PageSQL = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCountSQLHasNoOrderOrLimit(t *testing.T) {
	t.Parallel()
	q := Query{Object: db.ObjectRef{Name: "users"}, Where: "id = 1 -- x", Order: []Order{{Column: "id"}}, Limit: 10, Offset: 10}
	got := CountSQL(dialect.SQLite(), q)
	if strings.Contains(got, "ORDER BY") || strings.Contains(got, "LIMIT") {
		t.Errorf("CountSQL = %q", got)
	}
	if want := "SELECT COUNT(*) FROM \"users\" WHERE (id = 1 -- x\n)"; got != want {
		t.Errorf("CountSQL = %q, want %q", got, want)
	}
}
