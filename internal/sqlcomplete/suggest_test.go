package sqlcomplete

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/perftest"
)

// seed is the catalog of testdata/seed, in the "public" schema.
func seed() Catalog {
	cat := Catalog{
		DefaultSchema: "public",
		Schemas:       []string{"public"},
		Objects:       map[string][]Object{},
		Columns:       map[Ref][]string{},
	}
	add := func(name, kind string, cols ...string) {
		r := Ref{"public", name}
		cat.Objects["public"] = append(cat.Objects["public"], Object{r, kind})
		cat.Columns[r] = cols
	}
	add("users", "table", "id", "team_id", "email", "name", "balance", "external_id", "profile", "avatar", "created_at")
	add("teams", "table", "id", "name")
	add("orders", "table", "id", "user_id", "total", "status", "created_at")
	add("order_items", "table", "order_id", "line_no", "sku", "qty")
	add("events", "table", "occurred_at", "kind", "payload")
	add("active_users", "view", "id", "email", "name")
	return cat
}

func suggest(t *testing.T, marked string, cat Catalog, d dialect.Dialect) []Item {
	t.Helper()
	return Suggest(at(t, marked, d.Name()), cat, d)
}

// listed renders items as "name:kind".
func listed(items []Item) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Name+":"+i.Kind)
	}
	return out
}

func columns(names ...string) []string {
	for i := range names {
		names[i] += ":column"
	}
	return names
}

func TestSuggestExactLists(t *testing.T) {
	t.Parallel()
	users := columns("id", "team_id", "email", "name", "balance", "external_id", "profile", "avatar", "created_at")
	orders := columns("id", "user_id", "total", "status", "created_at")
	for marked, want := range map[string][]string{
		"SELECT u.| FROM users u":                                      users,
		"SELECT * FROM users WHERE id IN (SELECT o.| FROM orders o)":   orders,
		"SELECT * FROM users u WHERE id IN (SELECT u.| FROM orders o)": users,
		"SELECT users.| FROM users":                                    users,
		"SELECT USERS.| FROM users u":                                  users,
		"SELECT public.teams.|":                                        columns("id", "name"),
		"SELECT PUBLIC.Teams.|":                                        columns("id", "name"),
		"SELECT t.| FROM PUBLIC.TEAMS t":                               columns("id", "name"),
		"SELECT orders.| FROM teams orders":                            columns("id", "name"),
		"SELECT orders.| FROM teams t":                                 nil,
		"SELECT a.b.c.|":                                               nil,
		"SELECT n.| FROM nosuch n":                                     nil,
		"SELECT x.|":                                                   nil,
		"WITH c AS (SELECT 1) SELECT c.| FROM c":                       nil,
		"SELECT 1; SELECT u.| ; SELECT * FROM users u":                 nil,
		"SELECT * FROM or|":                                            {"order_items:table", "orders:table"},
		"SELECT * FROM users u JOIN te|":                               {"teams:table"},
		"SELECT * FROM users u, orders o WHERE o.|":                    orders,
		"WITH recent AS (SELECT 1) SELECT * FROM re|":                  {"recent:table"},
		"SELECT * FROM users wh|":                                      {"when:keyword", "where:keyword"},
		"SELECT COU|":                                                  {"COUNT:function"},
		"SELECT st| FROM orders":                                       {"status:column", "string_agg:function"},
		"SELECT * FROM pu|":                                            {"public:schema"},
		"SELECT * FROM act|":                                           {"active_users:view"},
		"UPDATE te|":                                                   {"teams:table"},
		"INSERT INTO te|":                                              {"teams:table"},
		"DELETE FROM te|":                                              {"teams:table"},
		"INSERT INTO orders (st|":                                      {"status:column", "string_agg:function"},
		"UPDATE users SET em|":                                         {"email:column"},
		"SELECT * FROM public.us|":                                     {"users:table"},
		"SELECT * FROM PUBLIC.|": {
			"events:table", "order_items:table", "orders:table", "teams:table", "users:table", "active_users:view",
		},
		"SELECT public.a|":                                          {"active_users:view"},
		"SELECT extract(year FROM cr| ) FROM orders":                {"created_at:column", "create:keyword", "cross:keyword"},
		"SELECT em| FROM orders WHERE id IN (SELECT id FROM users)": nil,
		"SELECT * FROM users WHERE (SELECT em| FROM orders)":        nil,
		"SELECT lower(em|) FROM users":                              {"email:column"},
		// A name once, in the order of the tables.
		"SELECT i| FROM teams, orders": append(columns("id"), "ilike:keyword", "in:keyword", "index:keyword",
			"inner:keyword", "insert:keyword", "intersect:keyword", "into:keyword", "is:keyword"),
	} {
		if got := listed(suggest(t, marked, seed(), dialect.Postgres())); !reflect.DeepEqual(got, want) {
			t.Errorf("Suggest(%q) = %q, want %q", marked, got, want)
		}
	}
}

func TestSuggestGroupOrder(t *testing.T) {
	t.Parallel()
	cat := Catalog{
		DefaultSchema: "main",
		Schemas:       []string{"xz", "Xa"},
		Objects: map[string][]Object{"main": {
			{Ref{"main", "xv"}, "view"}, {Ref{"main", "xt2"}, "table"}, {Ref{"main", "XT1"}, "table"},
		}},
	}
	got := listed(suggest(t, "WITH xc AS (SELECT 1), xb AS (SELECT 2) SELECT * FROM x|", cat, dialect.SQLite()))
	want := []string{"Xa:schema", "xz:schema", "XT1:table", "xt2:table", "xv:view", "xb:table", "xc:table"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Suggest = %q, want %q", got, want)
	}
}

func TestSuggestNeedsAPrefixOrADot(t *testing.T) {
	t.Parallel()
	for _, c := range []Context{{}, {Tables: true}, {Refs: []TableRef{ref("users", "")}}} {
		if got := Suggest(c, seed(), dialect.SQLite()); got != nil {
			t.Errorf("Suggest(%+v) = %v, want nothing", c, got)
		}
	}
}

func TestSuggestQuoting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		d            dialect.Dialect
		name, quoted string
		users        string
	}{
		{dialect.SQLite(), `we"ird`, `"we""ird"`, "Users"},
		{dialect.Postgres(), `we"ird`, `"we""ird"`, `"Users"`},
		{dialect.MySQL(), "we`ird", "`we``ird`", "Users"},
	} {
		table := Ref{"main", tc.name}
		cat := Catalog{
			DefaultSchema: "main",
			Schemas:       []string{tc.name},
			Objects: map[string][]Object{"main": {
				{table, "table"},
				{Ref{"main", "order"}, "table"},
				{Ref{"main", "Users"}, "view"},
				{Ref{"main", "users"}, "table"},
			}},
			Columns: map[Ref][]string{table: {tc.name}},
		}
		inserts := func(marked string) []string {
			var out []string
			for _, i := range suggest(t, marked, cat, tc.d) {
				if i.Kind != "keyword" && i.Kind != "function" {
					out = append(out, i.Insert)
				}
			}
			return out
		}
		quote := tc.d.QuoteIdent
		for marked, want := range map[string][]string{
			"SELECT * FROM we|":   {tc.quoted, tc.quoted},
			"SELECT * FROM ord|":  {quote("order")},
			"SELECT * FROM user|": {"users", tc.users},
		} {
			if got := inserts(marked); !reflect.DeepEqual(got, want) {
				t.Errorf("%s %q inserts %q, want %q", tc.d.Name(), marked, got, want)
			}
		}
		column := "SELECT we| FROM " + quote(tc.name)
		if got := inserts(column); !reflect.DeepEqual(got, []string{tc.quoted}) {
			t.Errorf("%s %q inserts %q, want %q", tc.d.Name(), column, got, tc.quoted)
		}
		cte := "WITH " + quote(tc.name) + " AS (SELECT 1) SELECT * FROM we|"
		if got := inserts(cte); !slices.Contains(got[2:], tc.quoted) {
			t.Errorf("%s: the CTE inserts %q", tc.d.Name(), got)
		}
	}
}

func TestSuggestCase(t *testing.T) {
	t.Parallel()
	for prefix, want := range map[string]Item{
		"wher": {"where", "keyword", "where"},
		"WHER": {"WHERE", "keyword", "WHERE"},
		"wHer": {"WHERE", "keyword", "WHERE"},
		"cou":  {"count", "function", "count"},
		"Cou":  {"COUNT", "function", "COUNT"},
	} {
		got := suggest(t, "SELECT "+prefix+"|", seed(), dialect.SQLite())
		if !reflect.DeepEqual(got, []Item{want}) {
			t.Errorf("%q = %+v, want %+v", prefix, got, want)
		}
	}
}

func TestWordLists(t *testing.T) {
	t.Parallel()
	common := "count sum avg min max coalesce nullif lower upper length trim replace round abs"
	for _, tc := range []struct {
		d         dialect.Dialect
		functions string
		keyword   string
	}{
		{dialect.Postgres(), "now date_trunc string_agg array_agg jsonb_build_object generate_series to_char", "ilike"},
		{dialect.MySQL(), "now ifnull group_concat date_format concat json_extract", "regexp"},
		{dialect.SQLite(), "ifnull group_concat strftime julianday json_extract printf", "pragma"},
	} {
		for _, f := range strings.Fields(common + " " + tc.functions) {
			got := suggest(t, "SELECT "+f+"|", Catalog{}, tc.d)
			if !slices.Contains(got, Item{f, "function", f}) {
				t.Errorf("%s: %q is not suggested: %v", tc.d.Name(), f, got)
			}
		}
		for _, k := range []string{"select", tc.keyword} {
			got := suggest(t, "SELECT "+k+"|", Catalog{}, tc.d)
			if !slices.Contains(got, Item{k, "keyword", k}) {
				t.Errorf("%s: %q is not suggested: %v", tc.d.Name(), k, got)
			}
		}
		keywords := strings.Fields(commonKeywords + " " + dialectKeywords[tc.d.Name()])
		all := append(keywords, strings.Fields(commonFunctions+" "+dialectFunctions[tc.d.Name()])...)
		slices.Sort(all)
		if len(slices.Compact(slices.Clone(all))) != len(all) {
			t.Errorf("%s: a word is in two lists", tc.d.Name())
		}
	}
}

func TestMissing(t *testing.T) {
	t.Parallel()
	objectsOnly := seed()
	objectsOnly.Columns = nil
	nothing := Catalog{DefaultSchema: "public", Schemas: []string{"public", "other"}}
	users, teams := Ref{"public", "users"}, Ref{"public", "teams"}
	public, other := Ref{Schema: "public"}, Ref{Schema: "other"}
	for _, tc := range []struct {
		marked string
		cat    Catalog
		want   []Ref
	}{
		{"SELECT * FROM users u WHERE em|", seed(), nil},
		{"SELECT u.| FROM users u", seed(), nil},
		{"SELECT * FROM us|", seed(), nil},
		{"SELECT * FROM us|", nothing, []Ref{public}},
		{"SELECT * FROM other.us|", nothing, []Ref{public, other}},
		{"SELECT * FROM OTHER.us|", nothing, []Ref{public, other}},
		{"SELECT other.|", nothing, []Ref{other}},
		{"SELECT other.t.|", nothing, []Ref{other}},
		{"SELECT x| FROM other.t", nothing, []Ref{other}},
		{"SELECT x| FROM t, u", nothing, []Ref{public}},
		{"SELECT x| FROM nosuch.t", nothing, nil},
		{"SELECT x.|", nothing, nil},
		{"SELECT x|", nothing, nil},
		{"WITH c AS (SELECT 1) SELECT c.| FROM c", nothing, nil},
		{"SELECT * FROM users u WHERE em|", objectsOnly, []Ref{users}},
		{"SELECT * FROM users u WHERE u.|", objectsOnly, []Ref{users}},
		{"SELECT public.users.|", objectsOnly, []Ref{users}},
		{"SELECT x| FROM users, users b, Teams", objectsOnly, []Ref{users, teams}},
		{"SELECT * FROM users WHERE (SELECT x| FROM teams)", objectsOnly, []Ref{teams}},
		{"SELECT * FROM users WHERE (SELECT users.| FROM teams)", objectsOnly, []Ref{users}},
		{"SELECT * FROM users, te|", objectsOnly, nil},
		{"SELECT * FROM nosuch n WHERE n.|", objectsOnly, nil},
		{"SELECT x.|", objectsOnly, nil},
		{"SELECT a.b.c.|", objectsOnly, nil},
		{"WITH users AS (SELECT 1) SELECT users.| FROM users", objectsOnly, nil},
		{"WITH users AS (SELECT 1) SELECT x| FROM users", objectsOnly, nil},
	} {
		if got := Missing(at(t, tc.marked, "postgres"), tc.cat); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Missing(%q) = %v, want %v", tc.marked, got, tc.want)
		}
	}
}

func TestSuggestInALargeBufferIsFast(t *testing.T) {
	sql := "SELECT u.\n FROM users u\nWHERE " +
		strings.Repeat("u.name <> 'x' AND -- filler\n", 2500) + "u.em" + "\n" +
		strings.Repeat("AND u.id > 0 /* filler */\n", 2500)
	offset := strings.Index(sql, "u.em\n") + 4
	cat, d := seed(), dialect.SQLite()
	const runs = 50
	best, all := perftest.Fastest(10*time.Millisecond, perftest.Batches, runs, func() func(int) {
		return func(int) {
			c, ok := At(sql, "sqlite", offset)
			if got := Suggest(c, cat, d); !ok || len(got) != 1 {
				t.Fatalf("Suggest = %v, %v", got, ok)
			}
		}
	})
	t.Logf("best average At + Suggest: %v (batches %v)", best, all)
	if best > 10*time.Millisecond {
		t.Errorf("At + Suggest took %v on average in every batch %v, want under 10ms", best, all)
	}
}
