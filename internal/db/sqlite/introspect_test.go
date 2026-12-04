package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

const weirdTable = `CREATE TABLE "we""ird name" (id INTEGER PRIMARY KEY, "v""al" TEXT UNIQUE)`

func ref(name string) db.ObjectRef { return db.ObjectRef{Database: "main", Schema: "main", Name: name} }

func strp(s string) *string { return &s }

func TestDatabasesAndSchemas(t *testing.T) {
	t.Parallel()
	in := openSeed(t, true).Introspector()
	ctx := context.Background()
	dbs, err := in.Databases(ctx)
	if err != nil || !reflect.DeepEqual(dbs, []string{"main"}) {
		t.Errorf("Databases() = %v, %v; want [main]", dbs, err)
	}
	schemas, err := in.Schemas(ctx, "main")
	if err != nil || !reflect.DeepEqual(schemas, []string{"main"}) {
		t.Errorf("Schemas(main) = %v, %v; want [main]", schemas, err)
	}
	for _, name := range []string{"temp", "", "seed.db"} {
		if got, err := in.Schemas(ctx, name); !errors.Is(err, errNotMain) || got != nil {
			t.Errorf("Schemas(%q) = %v, %v; want errNotMain", name, got, err)
		}
	}
}

func TestOtherDatabaseOrSchemaIsAnError(t *testing.T) {
	t.Parallel()
	in := openSeed(t, true).Introspector()
	ctx := context.Background()
	if _, err := in.Objects(ctx, "main", "temp"); !errors.Is(err, errNotMain) {
		t.Errorf("Objects(main, temp): %v", err)
	}
	if _, err := in.Objects(ctx, "other", "main"); !errors.Is(err, errNotMain) {
		t.Errorf("Objects(other, main): %v", err)
	}
	for _, r := range []db.ObjectRef{
		{Database: "main", Schema: "temp", Name: "users"},
		{Database: "x", Schema: "main", Name: "users"},
	} {
		calls := map[string]error{}
		_, calls["Columns"] = in.Columns(ctx, r)
		_, calls["PrimaryKey"] = in.PrimaryKey(ctx, r)
		_, calls["ForeignKeys"] = in.ForeignKeys(ctx, r)
		_, calls["Indexes"] = in.Indexes(ctx, r)
		_, calls["Constraints"] = in.Constraints(ctx, r)
		_, _, calls["EstimatedRowCount"] = in.EstimatedRowCount(ctx, r)
		for name, err := range calls {
			if !errors.Is(err, errNotMain) {
				t.Errorf("%s(%+v): %v, want errNotMain", name, r, err)
			}
		}
	}
}

func TestObjects(t *testing.T) {
	t.Parallel()
	objs, err := openSeed(t, true).Introspector().Objects(context.Background(), "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []db.Object{
		{Database: "main", Schema: "main", Name: "events", Kind: db.ObjectTable},
		{Database: "main", Schema: "main", Name: "order_items", Kind: db.ObjectTable},
		{Database: "main", Schema: "main", Name: "orders", Kind: db.ObjectTable},
		{Database: "main", Schema: "main", Name: "teams", Kind: db.ObjectTable},
		{Database: "main", Schema: "main", Name: "users", Kind: db.ObjectTable},
		{Database: "main", Schema: "main", Name: "active_users", Kind: db.ObjectView},
		{Database: "main", Schema: "main", Name: "orders_audit", Kind: db.ObjectTrigger},
	}
	if !reflect.DeepEqual(objs, want) {
		t.Errorf("Objects = %+v\nwant %+v", objs, want)
	}
}

func TestObjectsHideInternalTablesButNotLookalikes(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false, "ANALYZE", "CREATE TABLE sqliteX (a)", "CREATE INDEX ix_events_kind ON events(kind)")
	objs, err := c.Introspector().Objects(context.Background(), "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, o := range objs {
		names = append(names, o.Name)
	}
	want := []string{"events", "order_items", "orders", "sqliteX", "teams", "users", "active_users", "orders_audit"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("object names = %v, want %v (no sqlite_stat1, no indexes)", names, want)
	}
}

func TestObjectsOfEmptyFile(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	objs, err := openPath(t, p, true).Introspector().Objects(context.Background(), "main", "main")
	if err != nil || objs == nil || len(objs) != 0 {
		t.Errorf("Objects of an empty file = %#v, %v; want an empty slice", objs, err)
	}
}

func TestColumns(t *testing.T) {
	t.Parallel()
	cols, err := openSeed(t, true).Introspector().Columns(context.Background(), ref("users"))
	if err != nil {
		t.Fatal(err)
	}
	want := []db.ColumnInfo{
		{Name: "id", Position: 1, DBType: "INTEGER", Nullable: false},
		{Name: "team_id", Position: 2, DBType: "INTEGER", Nullable: true},
		{Name: "email", Position: 3, DBType: "VARCHAR(120)", Nullable: false},
		{Name: "name", Position: 4, DBType: "VARCHAR(80)", Nullable: false},
		{Name: "balance", Position: 5, DBType: "DECIMAL(12,2)", Nullable: false, Default: strp("0")},
		{Name: "external_id", Position: 6, DBType: "TEXT", Nullable: true},
		{Name: "profile", Position: 7, DBType: "TEXT", Nullable: true},
		{Name: "avatar", Position: 8, DBType: "BLOB", Nullable: true},
		{Name: "created_at", Position: 9, DBType: "TIMESTAMP", Nullable: false},
	}
	if !reflect.DeepEqual(cols, want) {
		t.Errorf("Columns(users) = %s\nwant %s", fmtCols(cols), fmtCols(want))
	}
}

func fmtCols(cols []db.ColumnInfo) string {
	s := ""
	for _, c := range cols {
		d := "<nil>"
		if c.Default != nil {
			d = *c.Default
		}
		s += c.Name + " " + c.DBType + " " + map[bool]string{true: "null", false: "notnull"}[c.Nullable] + " " + d + "; "
	}
	return s
}

func TestColumnsNullabilityOfKeys(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false,
		"CREATE TABLE textpk (code TEXT PRIMARY KEY, n INT)",
		"CREATE TABLE intpk2 (a INTEGER, b INTEGER, PRIMARY KEY (a, b))",
		"CREATE TABLE lowerpk (id integer primary key)",
		"CREATE TABLE intpk (id INT PRIMARY KEY)",
	)
	in := c.Introspector()
	for _, tc := range []struct {
		table string
		want  []bool
	}{
		{"textpk", []bool{true, true}},
		{"intpk2", []bool{true, true}},
		{"lowerpk", []bool{false}},
		{"intpk", []bool{true}},
		{"order_items", []bool{false, false, false, false}},
	} {
		cols, err := in.Columns(context.Background(), ref(tc.table))
		if err != nil {
			t.Fatal(err)
		}
		got := make([]bool, len(cols))
		for i, col := range cols {
			got[i] = col.Nullable
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s nullable = %v, want %v", tc.table, got, tc.want)
		}
	}
}

func TestColumnsHiddenAndGenerated(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false,
		"CREATE TABLE g (a INTEGER, b INTEGER GENERATED ALWAYS AS (a * 2) VIRTUAL, c INTEGER AS (a + 1) STORED)",
		"CREATE VIRTUAL TABLE docs USING fts5(body)",
	)
	in := c.Introspector()
	names := func(table string) []string {
		cols, err := in.Columns(context.Background(), ref(table))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, col := range cols {
			out = append(out, col.Name)
		}
		return out
	}
	if got := names("g"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("generated columns = %v, want [a b c]", got)
	}
	if got := names("docs"); !reflect.DeepEqual(got, []string{"body"}) {
		t.Errorf("fts5 columns = %v, want [body] (hidden columns skipped)", got)
	}
}

func TestColumnsOfAView(t *testing.T) {
	t.Parallel()
	cols, err := openSeed(t, true).Introspector().Columns(context.Background(), ref("active_users"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 3 || cols[0].Name != "id" || cols[2].Name != "name" || cols[2].Position != 3 {
		t.Errorf("Columns(active_users) = %+v", cols)
	}
}

func TestPrimaryKey(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false, "CREATE TABLE rev (a INT, b INT, c INT, PRIMARY KEY (c, a))")
	in := c.Introspector()
	for _, tc := range []struct {
		table string
		want  []string
	}{
		{"order_items", []string{"order_id", "line_no"}},
		{"users", []string{"id"}},
		{"rev", []string{"c", "a"}},
		{"events", []string{}},
	} {
		got, err := in.PrimaryKey(context.Background(), ref(tc.table))
		if err != nil || got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("PrimaryKey(%s) = %#v, %v; want %#v", tc.table, got, err, tc.want)
		}
	}
}

func TestForeignKeys(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false,
		"CREATE TABLE implicit_ref (t INTEGER REFERENCES teams)",
		`CREATE TABLE multi (
			o INTEGER, l INTEGER, u INTEGER,
			FOREIGN KEY (u) REFERENCES users(id) ON UPDATE CASCADE,
			FOREIGN KEY (l, o) REFERENCES order_items(line_no, order_id) ON DELETE RESTRICT)`,
	)
	in := c.Introspector()
	for _, tc := range []struct {
		table string
		want  []db.ForeignKey
	}{
		{"orders", []db.ForeignKey{{Columns: []string{"user_id"}, RefSchema: "main", RefTable: "users", RefColumns: []string{"id"}, OnUpdate: "NO ACTION", OnDelete: "CASCADE"}}},
		{"users", []db.ForeignKey{{Columns: []string{"team_id"}, RefSchema: "main", RefTable: "teams", RefColumns: []string{"id"}, OnUpdate: "NO ACTION", OnDelete: "SET NULL"}}},
		{"implicit_ref", []db.ForeignKey{{Columns: []string{"t"}, RefSchema: "main", RefTable: "teams", RefColumns: []string{"id"}, OnUpdate: "NO ACTION", OnDelete: "NO ACTION"}}},
		{"multi", []db.ForeignKey{
			{Columns: []string{"l", "o"}, RefSchema: "main", RefTable: "order_items", RefColumns: []string{"line_no", "order_id"}, OnUpdate: "NO ACTION", OnDelete: "RESTRICT"},
			{Columns: []string{"u"}, RefSchema: "main", RefTable: "users", RefColumns: []string{"id"}, OnUpdate: "CASCADE", OnDelete: "NO ACTION"},
		}},
		{"events", []db.ForeignKey{}},
	} {
		got, err := in.ForeignKeys(context.Background(), ref(tc.table))
		if err != nil || got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ForeignKeys(%s) = %+v, %v\nwant %+v", tc.table, got, err, tc.want)
		}
	}
}

func TestIndexes(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false, "CREATE UNIQUE INDEX ix_team_lower ON teams(lower(name))")
	in := c.Introspector()
	for _, tc := range []struct {
		table string
		want  []db.Index
	}{
		{"users", []db.Index{
			{Name: "idx_users_name", Columns: []string{"name"}},
			{Name: "sqlite_autoindex_users_1", Columns: []string{"email"}, Unique: true},
		}},
		{"orders", []db.Index{{Name: "idx_orders_user_status", Columns: []string{"user_id", "status"}}}},
		{"order_items", []db.Index{{Name: "sqlite_autoindex_order_items_1", Columns: []string{"order_id", "line_no"}, Unique: true, Primary: true}}},
		{"teams", []db.Index{
			{Name: "ix_team_lower", Columns: []string{"(expression)"}, Unique: true},
			{Name: "sqlite_autoindex_teams_1", Columns: []string{"name"}, Unique: true},
		}},
		{"events", []db.Index{}},
	} {
		got, err := in.Indexes(context.Background(), ref(tc.table))
		if err != nil || got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Indexes(%s) = %+v, %v\nwant %+v", tc.table, got, err, tc.want)
		}
	}
}

func TestNamesNeedingQuotes(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false, weirdTable, `CREATE INDEX "ix ""q""" ON "we""ird name"(id, "v""al")`)
	in := c.Introspector()
	ctx := context.Background()
	r := ref(`we"ird name`)
	cols, err := in.Columns(ctx, r)
	want := []db.ColumnInfo{
		{Name: "id", Position: 1, DBType: "INTEGER"},
		{Name: `v"al`, Position: 2, DBType: "TEXT", Nullable: true},
	}
	if err != nil || !reflect.DeepEqual(cols, want) {
		t.Errorf("Columns = %+v, %v; want %+v", cols, err, want)
	}
	pk, err := in.PrimaryKey(ctx, r)
	if err != nil || !reflect.DeepEqual(pk, []string{"id"}) {
		t.Errorf("PrimaryKey = %v, %v; want [id]", pk, err)
	}
	idx, err := in.Indexes(ctx, r)
	wantIdx := []db.Index{
		{Name: `ix "q"`, Columns: []string{"id", `v"al`}},
		{Name: "sqlite_autoindex_we\"ird name_1", Columns: []string{`v"al`}, Unique: true},
	}
	if err != nil || !reflect.DeepEqual(idx, wantIdx) {
		t.Errorf("Indexes = %+v, %v; want %+v", idx, err, wantIdx)
	}
	cons, err := in.Constraints(ctx, r)
	wantCons := []db.Constraint{
		{Kind: db.ConstraintPrimaryKey, Columns: []string{"id"}},
		{Name: "sqlite_autoindex_we\"ird name_1", Kind: db.ConstraintUnique, Columns: []string{`v"al`}},
	}
	if err != nil || !reflect.DeepEqual(cons, wantCons) {
		t.Errorf("Constraints = %+v, %v; want %+v", cons, err, wantCons)
	}
	// An injected name is one identifier, never a second statement.
	evil := ref(`users"); DROP TABLE teams; --`)
	if got, err := in.Columns(ctx, evil); err != nil || len(got) != 0 {
		t.Errorf("Columns(evil) = %+v, %v; want no columns", got, err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("teams has %s rows after the injection attempt, want 5", got)
	}
}

func TestConstraints(t *testing.T) {
	t.Parallel()
	in := openSeed(t, true).Introspector()
	for _, tc := range []struct {
		table string
		want  []db.Constraint
	}{
		{"orders", []db.Constraint{
			{Kind: db.ConstraintPrimaryKey, Columns: []string{"id"}},
			{Kind: db.ConstraintForeignKey, Columns: []string{"user_id"}},
			{Name: "orders_status_check", Kind: db.ConstraintCheck, Definition: "(status IN ('new', 'paid', 'shipped', 'cancelled'))"},
		}},
		{"users", []db.Constraint{
			{Kind: db.ConstraintPrimaryKey, Columns: []string{"id"}},
			{Name: "sqlite_autoindex_users_1", Kind: db.ConstraintUnique, Columns: []string{"email"}},
			{Kind: db.ConstraintForeignKey, Columns: []string{"team_id"}},
		}},
		{"order_items", []db.Constraint{
			{Kind: db.ConstraintPrimaryKey, Columns: []string{"order_id", "line_no"}},
			{Kind: db.ConstraintForeignKey, Columns: []string{"order_id"}},
			{Kind: db.ConstraintCheck, Definition: "(qty > 0)"},
		}},
		{"events", []db.Constraint{}},
		{"active_users", []db.Constraint{}},
	} {
		got, err := in.Constraints(context.Background(), ref(tc.table))
		if err != nil || got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Constraints(%s) = %+v, %v\nwant %+v", tc.table, got, err, tc.want)
		}
	}
}

func TestEstimatedRowCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	n, known, err := openSeed(t, true).Introspector().EstimatedRowCount(ctx, ref("events"))
	if err != nil || known || n != 0 {
		t.Errorf("before ANALYZE = %d, %v, %v; want 0, false, nil", n, known, err)
	}
	c := openSeed(t, false, "ANALYZE", "CREATE TABLE later (a)",
		"INSERT INTO sqlite_stat1 VALUES ('blank', NULL, '')",
		"INSERT INTO sqlite_stat1 VALUES ('junk', NULL, 'many 1')")
	in := c.Introspector()
	for _, tc := range []struct {
		table string
		n     int64
		known bool
	}{
		{"events", 10000, true},
		{"users", 100, true},
		{"order_items", 600, true},
		{"later", 0, false},
		{"blank", 0, false},
		{"junk", 0, false},
	} {
		n, known, err := in.EstimatedRowCount(ctx, ref(tc.table))
		if err != nil || n != tc.n || known != tc.known {
			t.Errorf("EstimatedRowCount(%s) = %d, %v, %v; want %d, %v", tc.table, n, known, err, tc.n, tc.known)
		}
	}
}

func TestIntrospectorReportsQueryErrors(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	in := c.Introspector()
	_ = c.Close()
	ctx := context.Background()
	if _, err := in.Objects(ctx, "main", "main"); err == nil {
		t.Error("Objects on a closed connection succeeded")
	}
	calls := map[string]error{}
	_, calls["Columns"] = in.Columns(ctx, ref("users"))
	_, calls["PrimaryKey"] = in.PrimaryKey(ctx, ref("users"))
	_, calls["ForeignKeys"] = in.ForeignKeys(ctx, ref("users"))
	_, calls["Indexes"] = in.Indexes(ctx, ref("users"))
	_, calls["Constraints"] = in.Constraints(ctx, ref("users"))
	_, _, calls["EstimatedRowCount"] = in.EstimatedRowCount(ctx, ref("users"))
	for name, err := range calls {
		if err == nil {
			t.Errorf("%s on a closed connection succeeded", name)
		}
	}
}
