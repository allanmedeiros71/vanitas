//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	_ "github.com/allanmedeiros71/vanitas/internal/db/postgres" // registers the postgres driver
)

func open(t *testing.T, mod func(*db.Config)) db.Conn {
	t.Helper()
	s := dbtest.Postgres(t)
	cfg := db.Config{Driver: "postgres", Host: s.Host, Port: s.Port, User: s.User, Password: s.Password, Database: s.Database}
	if mod != nil {
		mod(&cfg)
	}
	c, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func readAll(t *testing.T, r db.Rows, n int) [][]db.Value {
	t.Helper()
	var out [][]db.Value
	for {
		b, err := r.Next(context.Background(), n)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b...)
	}
}

func TestServerInfo(t *testing.T) {
	c := open(t, nil)
	info := c.ServerInfo()
	if info.Product != "PostgreSQL" || !strings.HasPrefix(info.Version, "16.") || info.Database != "app" || info.User != "app" || info.ReadOnly {
		t.Errorf("info = %+v", info)
	}
	c2 := open(t, func(c *db.Config) { c.Database = ""; c.ReadOnly = true })
	if i := c2.ServerInfo(); i.Database != "" || !i.ReadOnly {
		t.Errorf("info = %+v", i)
	}
}

func TestReadOnly(t *testing.T) {
	ctx := context.Background()
	ro := open(t, func(c *db.Config) { c.ReadOnly = true })
	_, err := ro.Exec(ctx, "DELETE FROM teams")
	if err == nil || !strings.Contains(err.Error(), "25006") {
		t.Fatalf("read-only DELETE error = %v", err)
	}
	rw := open(t, nil)
	tx, err := rw.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM teams"); err == nil || !strings.Contains(err.Error(), "25006") {
		t.Errorf("read-only tx DELETE error = %v", err)
	}
	_ = tx.Rollback()
	r, err := rw.Query(ctx, "SELECT count(*) FROM teams")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if rows := readAll(t, r, 10); rows[0][0].Text != "5" {
		t.Errorf("teams count = %v", rows)
	}
}

func TestWritableTx(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	if _, err := c.Exec(ctx, "CREATE TABLE tx_probe (id int)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE tx_probe") })
	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tx.Exec(ctx, "INSERT INTO tx_probe VALUES ($1), ($2)", 1, 2)
	if err != nil || res.RowsAffected != 2 {
		t.Fatalf("insert: %+v %v", res, err)
	}
	rows, err := tx.Query(ctx, "SELECT id FROM tx_probe ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, rows, 1); len(got) != 2 {
		t.Errorf("rows in tx = %v", got)
	}
	_ = rows.Close()
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	r, err := c.Query(ctx, "SELECT id FROM tx_probe")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if got := readAll(t, r, 10); len(got) != 0 {
		t.Errorf("rollback kept rows: %v", got)
	}

	tx, err = c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO tx_probe VALUES (7)"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if res, err := c.Exec(ctx, "DELETE FROM tx_probe"); err != nil || res.RowsAffected != 1 {
		t.Errorf("commit kept %+v %v", res, err)
	}
}

func TestQueryValuesAndColumns(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	r, err := c.Query(ctx, `SELECT balance, external_id, profile, created_at, avatar, team_id, id, true AS yes, false AS no,
		'' AS empty, '\x'::bytea AS nobytes FROM users WHERE id = $1`, 70)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	cols := r.Columns()
	wantTypes := []string{"numeric", "uuid", "jsonb", "timestamp", "bytea", "int4", "int4", "bool", "bool", "text", "bytea"}
	wantKinds := []db.Kind{
		db.KindDecimal, db.KindUUID, db.KindJSON, db.KindTimestamp, db.KindBinary, db.KindInteger,
		db.KindInteger, db.KindBool, db.KindBool, db.KindText, db.KindBinary,
	}
	for i := range wantTypes {
		if cols[i].DBType != wantTypes[i] || cols[i].Kind != wantKinds[i] {
			t.Errorf("column %d = %+v, want %s %v", i, cols[i], wantTypes[i], wantKinds[i])
		}
	}
	rows := readAll(t, r, 5)
	want := []string{
		"87.50", "00000000-0000-4000-8000-000000000070", `{"n": 70, "theme": "dark"}`,
		"2026-01-01 01:10:00", "<bytes 1.2 KB>", "NULL", "70", "true", "false", "", "<bytes 0 B>",
	}
	for i, w := range want {
		if got := rows[0][i].Display(); got != w {
			t.Errorf("cell %d = %q, want %q", i, got, w)
		}
	}
	if !rows[0][5].Null || rows[0][9].Null {
		t.Error("NULL and empty string must differ")
	}
}

func TestBatches(t *testing.T) {
	c := open(t, nil)
	r, err := c.Query(context.Background(), "SELECT generate_series(1, 25)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	var sizes []int
	for {
		b, err := r.Next(context.Background(), 10)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(b))
	}
	if len(sizes) != 3 || sizes[0] != 10 || sizes[1] != 10 || sizes[2] != 5 {
		t.Errorf("batch sizes = %v", sizes)
	}
	if _, err := r.Next(context.Background(), 0); err == nil {
		t.Error("batch size 0 must fail")
	}
}

func TestCancelledNext(t *testing.T) {
	c := open(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	r, err := c.Query(ctx, "SELECT * FROM audit.events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err := r.Next(ctx, 10); err != nil {
		t.Fatal(err)
	}
	cancel()
	start := time.Now()
	if _, err := r.Next(ctx, 5000); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("cancel was not prompt")
	}
}

func TestQueryError(t *testing.T) {
	c := open(t, nil)
	_, err := c.Query(context.Background(), "SELECT * FROM no_such_table")
	if err == nil || !strings.Contains(err.Error(), "42P01") || errors.Is(err, db.ErrAuth) {
		t.Errorf("err = %v", err)
	}
	if _, err := c.Exec(context.Background(), "DELETE FROM no_such_table"); err == nil {
		t.Error("exec error expected")
	}
}

func TestWrongPassword(t *testing.T) {
	const bad = "wrong-Pw-123"
	s := dbtest.Postgres(t)
	_, err := db.Open(context.Background(), db.Config{Driver: "postgres", Host: s.Host, Port: s.Port, User: s.User, Password: bad, Database: s.Database})
	if !errors.Is(err, db.ErrAuth) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "28P01") || strings.Contains(err.Error(), bad) {
		t.Errorf("message = %v", err)
	}
}

func TestMissingPassword(t *testing.T) {
	s := dbtest.Postgres(t)
	_, err := db.Open(context.Background(), db.Config{Driver: "postgres", Host: s.Host, Port: s.Port, User: s.User, Database: s.Database})
	if !errors.Is(err, db.ErrAuth) {
		t.Errorf("err = %v", err)
	}
}

func TestUnreachableIsNotAuth(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := db.Open(ctx, db.Config{Driver: "postgres", Host: "127.0.0.1", Port: 1, User: "u", Password: "p", SSLMode: "disable"})
	if err == nil || errors.Is(err, db.ErrAuth) {
		t.Errorf("err = %v", err)
	}
}

func TestIntrospection(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	if _, err := c.Exec(ctx, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	in := c.Introspector()

	dbs, err := in.Databases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(dbs, ","); got != "app,postgres,reports" {
		t.Errorf("databases = %s", got)
	}
	for _, d := range []string{"", "app"} {
		if s, err := in.Schemas(ctx, d); err != nil || strings.Join(s, ",") != "audit,public" {
			t.Errorf("schemas(%q) = %v %v", d, s, err)
		}
	}

	objs, err := in.Objects(ctx, "app", "public")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range objs {
		if o.Database != "app" || o.Schema != "public" {
			t.Errorf("object origin = %+v", o)
		}
		got = append(got, string(o.Kind)+" "+o.Name)
	}
	want := "table order_items,table orders,table teams,table users,view active_users," +
		"function orders_audit_fn,function user_count,sequence invoice_seq,trigger orders_audit"
	if strings.Join(got, ",") != want {
		t.Errorf("objects = %s", strings.Join(got, ","))
	}

	cols, err := in.Columns(ctx, db.ObjectRef{Database: "app", Schema: "public", Name: "users"})
	if err != nil || len(cols) != 9 {
		t.Fatalf("columns = %+v %v", cols, err)
	}
	if cols[0].Name != "id" || cols[0].Position != 1 || cols[0].Nullable || cols[1].Position != 2 || !cols[1].Nullable {
		t.Errorf("columns = %+v", cols[:2])
	}
	if cols[0].Default != nil || cols[4].Default == nil || *cols[4].Default != "0" {
		t.Errorf("defaults: id=%v balance=%v", cols[0].Default, cols[4].Default)
	}

	pk, err := in.PrimaryKey(ctx, db.ObjectRef{Schema: "public", Name: "order_items"})
	if err != nil || strings.Join(pk, ",") != "order_id,line_no" {
		t.Errorf("pk = %v %v", pk, err)
	}
	if pk, err := in.PrimaryKey(ctx, db.ObjectRef{Schema: "audit", Name: "events"}); err != nil || len(pk) != 0 {
		t.Errorf("events pk = %v %v", pk, err)
	}

	fks, err := in.ForeignKeys(ctx, db.ObjectRef{Schema: "public", Name: "users"})
	if err != nil || len(fks) != 1 {
		t.Fatalf("fks = %+v %v", fks, err)
	}
	fk := fks[0]
	if fk.Name != "users_team_id_fkey" || fk.RefSchema != "public" || fk.RefTable != "teams" ||
		strings.Join(fk.Columns, ",") != "team_id" || strings.Join(fk.RefColumns, ",") != "id" ||
		fk.OnDelete != "SET NULL" || fk.OnUpdate != "NO ACTION" {
		t.Errorf("fk = %+v", fk)
	}
	if fks, _ := in.ForeignKeys(ctx, db.ObjectRef{Schema: "public", Name: "orders"}); len(fks) != 1 || fks[0].OnDelete != "CASCADE" {
		t.Errorf("orders fks = %+v", fks)
	}

	idx, err := in.Indexes(ctx, db.ObjectRef{Schema: "public", Name: "orders"})
	if err != nil || len(idx) != 2 {
		t.Fatalf("indexes = %+v %v", idx, err)
	}
	if idx[0].Name != "idx_orders_user_status" || strings.Join(idx[0].Columns, ",") != "user_id,status" || idx[0].Unique || idx[0].Primary {
		t.Errorf("index 0 = %+v", idx[0])
	}
	if idx[1].Name != "orders_pkey" || !idx[1].Unique || !idx[1].Primary {
		t.Errorf("index 1 = %+v", idx[1])
	}

	cons, err := in.Constraints(ctx, db.ObjectRef{Schema: "public", Name: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[db.ConstraintKind]db.Constraint{}
	for _, k := range cons {
		kinds[k.Kind] = k
	}
	if len(cons) != 3 || !strings.Contains(kinds[db.ConstraintCheck].Definition, "status") ||
		kinds[db.ConstraintCheck].Name != "orders_status_check" ||
		strings.Join(kinds[db.ConstraintPrimaryKey].Columns, ",") != "id" ||
		strings.Join(kinds[db.ConstraintForeignKey].Columns, ",") != "user_id" {
		t.Errorf("constraints = %+v", cons)
	}
	ucons, _ := in.Constraints(ctx, db.ObjectRef{Schema: "public", Name: "users"})
	var haveUnique bool
	for _, k := range ucons {
		haveUnique = haveUnique || (k.Kind == db.ConstraintUnique && strings.Join(k.Columns, ",") == "email")
	}
	if !haveUnique {
		t.Errorf("users constraints = %+v", ucons)
	}

	n, known, err := in.EstimatedRowCount(ctx, db.ObjectRef{Schema: "audit", Name: "events"})
	if err != nil || !known || n != 10000 {
		t.Errorf("events estimate = %d %v %v", n, known, err)
	}
	if _, _, err := in.EstimatedRowCount(ctx, db.ObjectRef{Schema: "public", Name: "nope"}); err == nil {
		t.Error("missing table must fail")
	}
	if _, err := in.Columns(ctx, db.ObjectRef{Schema: "public", Name: "nope"}); err != nil {
		t.Errorf("missing table columns: %v", err)
	}
}

func TestProceduresAndNeverAnalyzed(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	if _, err := c.Exec(ctx, "CREATE SCHEMA proc_probe"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP SCHEMA proc_probe CASCADE") })
	for _, stmt := range []string{
		"CREATE PROCEDURE proc_probe.p1() LANGUAGE sql AS 'SELECT 1'",
		"CREATE FUNCTION proc_probe.f1() RETURNS int LANGUAGE sql AS 'SELECT 1'",
		"CREATE MATERIALIZED VIEW proc_probe.mv AS SELECT 1 AS x",
		"CREATE TABLE proc_probe.fresh (id int)",
	} {
		if _, err := c.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	objs, err := c.Introspector().Objects(ctx, "", "proc_probe")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range objs {
		got = append(got, string(o.Kind)+" "+o.Name)
	}
	if want := "table fresh,view mv,function f1,procedure p1"; strings.Join(got, ",") != want {
		t.Errorf("objects = %v, want %s", got, want)
	}
	if _, known, err := c.Introspector().EstimatedRowCount(ctx, db.ObjectRef{Schema: "proc_probe", Name: "fresh"}); err != nil || known {
		t.Errorf("never analyzed: known=%v err=%v", known, err)
	}
}

func TestWeirdNames(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	if _, err := c.Exec(ctx, `CREATE TABLE public."we""ird name" ("co""l" int PRIMARY KEY, "x y" text)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Exec(ctx, `DROP TABLE public."we""ird name"`) })
	if _, err := c.Exec(ctx, `CREATE INDEX "ix ""q""" ON public."we""ird name" ("x y", lower("x y"))`); err != nil {
		t.Fatal(err)
	}
	ref := db.ObjectRef{Schema: "public", Name: `we"ird name`}
	in := c.Introspector()
	cols, err := in.Columns(ctx, ref)
	if err != nil || len(cols) != 2 || cols[0].Name != `co"l` || cols[1].Name != "x y" {
		t.Errorf("columns = %+v %v", cols, err)
	}
	if pk, err := in.PrimaryKey(ctx, ref); err != nil || len(pk) != 1 || pk[0] != `co"l` {
		t.Errorf("pk = %q %v", pk, err)
	}
	idx, err := in.Indexes(ctx, ref)
	if err != nil || len(idx) != 2 {
		t.Fatalf("indexes = %+v %v", idx, err)
	}
	var found bool
	for _, ix := range idx {
		if ix.Name == `ix "q"` {
			found = true
			if len(ix.Columns) != 2 || ix.Columns[0] != "x y" || ix.Columns[1] != `lower("x y")` {
				t.Errorf("index columns = %q", ix.Columns)
			}
		}
	}
	if !found {
		t.Errorf("index not found: %+v", idx)
	}
	// A name that looks like injection is data, not SQL.
	if cols, err := in.Columns(ctx, db.ObjectRef{Schema: "public", Name: "users' OR '1'='1"}); err != nil || len(cols) != 0 {
		t.Errorf("injection probe = %+v %v", cols, err)
	}
}

func TestSecondDatabasePoolAndClose(t *testing.T) {
	ctx := context.Background()
	c := open(t, nil)
	in := c.Introspector()
	s, err := in.Schemas(ctx, "reports")
	if err != nil || strings.Join(s, ",") != "public" {
		t.Fatalf("reports schemas = %v %v", s, err)
	}
	objs, err := in.Objects(ctx, "reports", "public")
	if err != nil || len(objs) != 0 {
		t.Errorf("reports objects = %v %v", objs, err)
	}
	// Reused, not reopened.
	if _, err := in.Schemas(ctx, "reports"); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Schemas(ctx, "reports"); err == nil {
		t.Error("closed connection must fail")
	}
	if _, err := c.Query(ctx, "SELECT 1"); err == nil {
		t.Error("closed connection must fail")
	}
	if _, err := c.Exec(ctx, "SELECT 1"); err == nil {
		t.Error("closed connection must fail")
	}
	if _, err := c.BeginTx(ctx, false); err == nil {
		t.Error("closed connection must fail")
	}
}
