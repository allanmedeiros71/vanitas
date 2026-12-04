package acceptance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// dbWorld is the state shared by the database catalog and query steps. Each driver's feature
// sets conn, database and err in its own "connect" or "open" steps.
type dbWorld struct {
	conn     db.Conn
	database string // the database passed to Schemas, Objects and every ObjectRef
	err      error
	cols     []db.Column
	rows     [][]db.Value
	batches  []int
}

func (w *dbWorld) close() {
	if w.conn != nil {
		_ = w.conn.Close()
	}
	*w = dbWorld{}
}

func (w *dbWorld) connected() error {
	if w.conn == nil {
		return fmt.Errorf("no open connection (error: %w)", w.err)
	}
	return nil
}

// registerDBSteps adds the driver-neutral steps to a scenario.
func registerDBSteps(sc *godog.ScenarioContext, w *dbWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		w.close()
		return ctx, err
	})
	sc.Step(`^the server product is "([^"]*)"$`, w.serverProduct)
	sc.Step(`^the server version is at least "([^"]*)"$`, w.serverVersionAtLeast)
	sc.Step(`^the server version starts with "([^"]*)"$`, w.serverVersionPrefix)
	sc.Step(`^the databases are "([^"]*)"$`, w.databasesAre)
	sc.Step(`^the databases include (".*)$`, w.databasesInclude)
	sc.Step(`^the databases do not include (".*)$`, w.databasesExclude)
	sc.Step(`^the schemas of "([^"]*)" are "([^"]*)"$`, w.schemasAre)
	sc.Step(`^the objects of schema "([^"]*)" are:$`, w.objectsAre)
	sc.Step(`^the columns of "([^"]*)" are:$`, w.columnsAre)
	sc.Step(`^the primary key of "([^"]*)" is empty$`, w.primaryKeyEmpty)
	sc.Step(`^the primary key of "([^"]*)" is "([^"]*)"$`, w.primaryKeyIs)
	sc.Step(`^the foreign keys of "([^"]*)" are "([^"]*)"$`, w.foreignKeysAre)
	sc.Step(`^the indexes of "([^"]*)" include "([^"]*)" on "([^"]*)"$`, w.indexesInclude)
	sc.Step(`^the unique constraints of "([^"]*)" include "([^"]*)"$`, w.uniqueInclude)
	sc.Step(`^the check constraints of "([^"]*)" mention "([^"]*)"$`, w.checkMentions)
	sc.Step(`^the estimated row count of "([^"]*)" is known$`, w.rowCountKnown)
	sc.Step(`^I query "(.*)"$`, w.query)
	sc.Step(`^I read "(.*)" in batches of (\d+) rows$`, w.readBatches)
	sc.Step(`^the batch sizes are "([^"]*)"$`, w.batchSizesAre)
	sc.Step(`^the result columns are "([^"]*)"$`, w.resultColumnsAre)
	sc.Step(`^cell (\d+) of row (\d+) is the empty string$`, w.cellEmpty)
	sc.Step(`^cell (\d+) of row (\d+) is NULL$`, w.cellNull)
	sc.Step(`^cell (\d+) of row (\d+) shows "(.*)"$`, w.cellShows)
	sc.Step(`^row (\d+) shows (".*)$`, w.rowShows)
	sc.Step(`^I execute "(.*)"$`, w.execute)
	sc.Step(`^the error contains "(.*)"$`, w.errorContains)
	sc.Step(`^the error does not contain "(.*)"$`, w.errorNotContains)
	sc.Step(`^the error is an authentication error$`, w.errorIsAuth)
	sc.Step(`^"([^"]*)" returns "([^"]*)"$`, w.queryReturns)
}

// splitList splits "a, b, c" into its items; "" is no items.
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

var quotedRE = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

// quotedItems returns the quoted strings of `"a", "b" and "c"`, with \" unescaped.
func quotedItems(s string) []string {
	var out []string
	for _, m := range quotedRE.FindAllStringSubmatch(s, -1) {
		out = append(out, strings.ReplaceAll(m[1], `\"`, `"`))
	}
	return out
}

func (w *dbWorld) ref(qualified string) db.ObjectRef {
	schema, name, _ := strings.Cut(qualified, ".")
	return db.ObjectRef{Database: w.database, Schema: schema, Name: name}
}

func sameList(what string, got, want []string) error {
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		return fmt.Errorf("%s are %q, want %q", what, got, want)
	}
	return nil
}

func (w *dbWorld) serverProduct(want string) error {
	if err := w.connected(); err != nil {
		return err
	}
	if got := w.conn.ServerInfo().Product; got != want {
		return fmt.Errorf("server product is %q, want %q", got, want)
	}
	return nil
}

// versionAtLeast compares dotted numeric versions; a non-numeric suffix ends a part.
func versionAtLeast(got, minimum string) bool {
	g, m := strings.Split(got, "."), strings.Split(minimum, ".")
	for i := range m {
		var gv int
		if i < len(g) {
			gv = leadingInt(g[i])
		}
		if mv := leadingInt(m[i]); gv != mv {
			return gv > mv
		}
	}
	return true
}

func leadingInt(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

func (w *dbWorld) serverVersionAtLeast(minimum string) error {
	if err := w.connected(); err != nil {
		return err
	}
	if got := w.conn.ServerInfo().Version; !versionAtLeast(got, minimum) {
		return fmt.Errorf("server version %q is below %q", got, minimum)
	}
	return nil
}

func (w *dbWorld) serverVersionPrefix(prefix string) error {
	if err := w.connected(); err != nil {
		return err
	}
	if got := w.conn.ServerInfo().Version; !strings.HasPrefix(got, prefix) {
		return fmt.Errorf("server version %q does not start with %q", got, prefix)
	}
	return nil
}

func (w *dbWorld) databases() ([]string, error) {
	if err := w.connected(); err != nil {
		return nil, err
	}
	return w.conn.Introspector().Databases(context.Background())
}

func (w *dbWorld) databasesAre(want string) error {
	got, err := w.databases()
	if err != nil {
		return err
	}
	return sameList("databases", got, splitList(want))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (w *dbWorld) databasesInclude(items string) error {
	got, err := w.databases()
	if err != nil {
		return err
	}
	for _, want := range quotedItems(items) {
		if !contains(got, want) {
			return fmt.Errorf("databases %q do not include %q", got, want)
		}
	}
	return nil
}

func (w *dbWorld) databasesExclude(items string) error {
	got, err := w.databases()
	if err != nil {
		return err
	}
	for _, bad := range quotedItems(items) {
		if contains(got, bad) {
			return fmt.Errorf("databases %q include %q", got, bad)
		}
	}
	return nil
}

func (w *dbWorld) schemasAre(database, want string) error {
	if err := w.connected(); err != nil {
		return err
	}
	got, err := w.conn.Introspector().Schemas(context.Background(), database)
	if err != nil {
		return err
	}
	return sameList("schemas of "+database, got, splitList(want))
}

// tableRows returns the data rows of a table with a header row, as maps by header.
func tableRows(t *godog.Table) []map[string]string {
	var out []map[string]string
	for _, r := range t.Rows[1:] {
		m := map[string]string{}
		for i, cell := range r.Cells {
			m[t.Rows[0].Cells[i].Value] = cell.Value
		}
		out = append(out, m)
	}
	return out
}

func (w *dbWorld) objectsAre(schema string, table *godog.Table) error {
	if err := w.connected(); err != nil {
		return err
	}
	objs, err := w.conn.Introspector().Objects(context.Background(), w.database, schema)
	if err != nil {
		return err
	}
	got := make([]string, len(objs))
	for i, o := range objs {
		got[i] = string(o.Kind) + " " + o.Name
	}
	var want []string
	for _, r := range tableRows(table) {
		want = append(want, r["kind"]+" "+r["name"])
	}
	return sameList("objects of "+schema, got, want)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (w *dbWorld) columnsAre(qualified string, table *godog.Table) error {
	if err := w.connected(); err != nil {
		return err
	}
	cols, err := w.conn.Introspector().Columns(context.Background(), w.ref(qualified))
	if err != nil {
		return err
	}
	got := make([]string, len(cols))
	for i, c := range cols {
		got[i] = c.Name + " | " + c.DBType + " | " + yesNo(c.Nullable)
	}
	var want []string
	for _, r := range tableRows(table) {
		want = append(want, r["name"]+" | "+r["type"]+" | "+r["nullable"])
	}
	return sameList("columns of "+qualified, got, want)
}

func (w *dbWorld) primaryKey(qualified string) ([]string, error) {
	if err := w.connected(); err != nil {
		return nil, err
	}
	return w.conn.Introspector().PrimaryKey(context.Background(), w.ref(qualified))
}

func (w *dbWorld) primaryKeyIs(qualified, want string) error {
	got, err := w.primaryKey(qualified)
	if err != nil {
		return err
	}
	return sameList("primary key columns of "+qualified, got, splitList(want))
}

func (w *dbWorld) primaryKeyEmpty(qualified string) error {
	got, err := w.primaryKey(qualified)
	if err != nil {
		return err
	}
	if len(got) != 0 {
		return fmt.Errorf("primary key of %s is %q, want none", qualified, got)
	}
	return nil
}

// formatFK renders "col1, col2 -> table(c1, c2)", with schema.table when the referenced
// schema is not the table's own.
func formatFK(fk db.ForeignKey, schema string) string {
	table := fk.RefTable
	if fk.RefSchema != schema {
		table = fk.RefSchema + "." + table
	}
	return strings.Join(fk.Columns, ", ") + " -> " + table + "(" + strings.Join(fk.RefColumns, ", ") + ")"
}

func (w *dbWorld) foreignKeysAre(qualified, want string) error {
	if err := w.connected(); err != nil {
		return err
	}
	r := w.ref(qualified)
	fks, err := w.conn.Introspector().ForeignKeys(context.Background(), r)
	if err != nil {
		return err
	}
	got := make([]string, len(fks))
	for i, fk := range fks {
		got[i] = formatFK(fk, r.Schema)
	}
	if g := strings.Join(got, "; "); g != want {
		return fmt.Errorf("foreign keys of %s are %q, want %q", qualified, g, want)
	}
	return nil
}

func (w *dbWorld) indexesInclude(qualified, name, columns string) error {
	if err := w.connected(); err != nil {
		return err
	}
	idx, err := w.conn.Introspector().Indexes(context.Background(), w.ref(qualified))
	if err != nil {
		return err
	}
	for _, ix := range idx {
		if ix.Name == name {
			return sameList("columns of index "+name, ix.Columns, splitList(columns))
		}
	}
	return fmt.Errorf("indexes of %s %+v do not include %q", qualified, idx, name)
}

func (w *dbWorld) constraints(qualified string, kind db.ConstraintKind) ([]db.Constraint, error) {
	if err := w.connected(); err != nil {
		return nil, err
	}
	all, err := w.conn.Introspector().Constraints(context.Background(), w.ref(qualified))
	if err != nil {
		return nil, err
	}
	var out []db.Constraint
	for _, c := range all {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out, nil
}

func (w *dbWorld) uniqueInclude(qualified, columns string) error {
	cons, err := w.constraints(qualified, db.ConstraintUnique)
	if err != nil {
		return err
	}
	want := strings.Join(splitList(columns), ", ")
	for _, c := range cons {
		if strings.Join(c.Columns, ", ") == want {
			return nil
		}
	}
	return fmt.Errorf("unique constraints of %s %+v do not include (%s)", qualified, cons, want)
}

func (w *dbWorld) checkMentions(qualified, text string) error {
	cons, err := w.constraints(qualified, db.ConstraintCheck)
	if err != nil {
		return err
	}
	for _, c := range cons {
		if strings.Contains(c.Definition, text) {
			return nil
		}
	}
	return fmt.Errorf("check constraints of %s %+v do not mention %q", qualified, cons, text)
}

func (w *dbWorld) rowCountKnown(qualified string) error {
	if err := w.connected(); err != nil {
		return err
	}
	n, known, err := w.conn.Introspector().EstimatedRowCount(context.Background(), w.ref(qualified))
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("estimated row count of %s is unknown (%d)", qualified, n)
	}
	return nil
}

// run executes a query and reads it in batches of n, recording the columns, rows and batch
// sizes. A query error is returned, not stored.
func (w *dbWorld) run(stmt string, n int) error {
	if err := w.connected(); err != nil {
		return err
	}
	ctx := context.Background()
	rows, err := w.conn.Query(ctx, stmt)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	w.cols, w.rows, w.batches = rows.Columns(), nil, nil
	for {
		batch, err := rows.Next(ctx, n)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		w.rows = append(w.rows, batch...)
		w.batches = append(w.batches, len(batch))
	}
}

func (w *dbWorld) query(stmt string) error { return w.run(stmt, 1000) }

func (w *dbWorld) readBatches(stmt string, n int) error { return w.run(stmt, n) }

func (w *dbWorld) batchSizesAre(want string) error {
	got := make([]string, len(w.batches))
	for i, b := range w.batches {
		got[i] = strconv.Itoa(b)
	}
	return sameList("batch sizes", got, splitList(want))
}

func (w *dbWorld) resultColumnsAre(want string) error {
	got := make([]string, len(w.cols))
	for i, c := range w.cols {
		got[i] = c.Name
	}
	return sameList("result columns", got, splitList(want))
}

func (w *dbWorld) cell(col, row int) (db.Value, error) {
	if row < 1 || row > len(w.rows) {
		return db.Value{}, fmt.Errorf("row %d does not exist (%d rows)", row, len(w.rows))
	}
	r := w.rows[row-1]
	if col < 1 || col > len(r) {
		return db.Value{}, fmt.Errorf("cell %d does not exist (%d cells)", col, len(r))
	}
	return r[col-1], nil
}

func (w *dbWorld) cellEmpty(col, row int) error {
	v, err := w.cell(col, row)
	if err != nil {
		return err
	}
	if v.Null || v.Bytes != nil || v.Text != "" {
		return fmt.Errorf("cell %d of row %d is %+v, want the empty string", col, row, v)
	}
	return nil
}

func (w *dbWorld) cellNull(col, row int) error {
	v, err := w.cell(col, row)
	if err != nil {
		return err
	}
	if !v.Null {
		return fmt.Errorf("cell %d of row %d is %+v, want NULL", col, row, v)
	}
	return nil
}

func (w *dbWorld) cellShows(col, row int, want string) error {
	v, err := w.cell(col, row)
	if err != nil {
		return err
	}
	if got := v.Display(); got != strings.ReplaceAll(want, `\"`, `"`) {
		return fmt.Errorf("cell %d of row %d shows %q, want %q", col, row, got, want)
	}
	return nil
}

func (w *dbWorld) rowShows(row int, items string) error {
	want := quotedItems(items)
	if row < 1 || row > len(w.rows) {
		return fmt.Errorf("row %d does not exist (%d rows)", row, len(w.rows))
	}
	got := make([]string, len(w.rows[row-1]))
	for i, v := range w.rows[row-1] {
		got[i] = v.Display()
	}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		return fmt.Errorf("row %d shows %q, want %q", row, got, want)
	}
	return nil
}

func (w *dbWorld) execute(stmt string) error {
	if err := w.connected(); err != nil {
		return err
	}
	_, w.err = w.conn.Exec(context.Background(), stmt)
	return nil
}

func (w *dbWorld) errorContains(want string) error {
	if w.err == nil {
		return fmt.Errorf("no error, want one containing %q", want)
	}
	if !strings.Contains(w.err.Error(), want) {
		return fmt.Errorf("error %q does not contain %q", w.err.Error(), want)
	}
	return nil
}

func (w *dbWorld) errorNotContains(bad string) error {
	if w.err == nil {
		return errors.New("no error")
	}
	if strings.Contains(w.err.Error(), bad) {
		return fmt.Errorf("error %q contains %q", w.err.Error(), bad)
	}
	return nil
}

func (w *dbWorld) errorIsAuth() error {
	if !errors.Is(w.err, db.ErrAuth) {
		return fmt.Errorf("error %w is not an authentication error", w.err)
	}
	return nil
}

func (w *dbWorld) queryReturns(stmt, want string) error {
	if err := w.query(stmt); err != nil {
		return err
	}
	return w.cellShows(1, 1, want)
}
