package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// mainDB is the only database and schema name: attached databases are out of scope.
const mainDB = "main"

// errNotMain is wrapped when a database or schema other than "main" is requested.
var errNotMain = errors.New("sqlite: only the main database is supported")

// introspector reads the catalog of the main database. PRAGMAs take names through
// QuoteIdent (they accept no placeholders); sqlite_schema lookups use placeholders (S-02-09).
type introspector struct {
	db *sql.DB
}

func quote(name string) string { return dialect.SQLite().QuoteIdent(name) }

func checkMain(database, schema string) error {
	if database != mainDB || schema != mainDB {
		return fmt.Errorf("%w: %s.%s", errNotMain, database, schema)
	}
	return nil
}

// each runs query and calls fn for every row. The rows are closed before it returns, which
// the single pooled connection needs before the next statement can run.
func (in introspector) each(ctx context.Context, query string, fn func(*sql.Rows) error, args ...any) error {
	rows, err := in.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return fmt.Errorf("sqlite: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	return nil
}

// Databases returns ["main"].
func (introspector) Databases(context.Context) ([]string, error) {
	return []string{mainDB}, nil
}

// Schemas returns ["main"] for the main database.
func (introspector) Schemas(_ context.Context, database string) ([]string, error) {
	if err := checkMain(database, mainDB); err != nil {
		return nil, err
	}
	return []string{mainDB}, nil
}

const objectsSQL = `SELECT type, name FROM sqlite_schema
WHERE type IN ('table', 'view', 'trigger') AND name NOT LIKE 'sqlite\_%' ESCAPE '\'
ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'view' THEN 1 ELSE 2 END, name`

// Objects lists tables, views and triggers, each group by name, without SQLite's own tables.
func (in introspector) Objects(ctx context.Context, database, schema string) ([]db.Object, error) {
	if err := checkMain(database, schema); err != nil {
		return nil, err
	}
	objs := []db.Object{}
	err := in.each(ctx, objectsSQL, func(r *sql.Rows) error {
		var kind, name string
		if err := r.Scan(&kind, &name); err != nil {
			return err
		}
		objs = append(objs, db.Object{Database: mainDB, Schema: mainDB, Name: name, Kind: db.ObjectKind(kind)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return objs, nil
}

type xcolumn struct {
	cid     int
	name    string
	dbType  string
	notNull bool
	dflt    sql.NullString
	pk      int
}

// xcolumns reads PRAGMA table_xinfo without the hidden columns of virtual tables.
func (in introspector) xcolumns(ctx context.Context, ref db.ObjectRef) ([]xcolumn, error) {
	if err := checkMain(ref.Database, ref.Schema); err != nil {
		return nil, err
	}
	var cols []xcolumn
	err := in.each(ctx, "PRAGMA table_xinfo("+quote(ref.Name)+")", func(r *sql.Rows) error {
		var c xcolumn
		var hidden int
		if err := r.Scan(&c.cid, &c.name, &c.dbType, &c.notNull, &c.dflt, &c.pk, &hidden); err != nil {
			return err
		}
		if hidden != 1 {
			cols = append(cols, c)
		}
		return nil
	})
	return cols, err
}

// Columns lists the columns with the declared type as written. An INTEGER PRIMARY KEY column
// is a rowid alias and never NULL, even without NOT NULL.
func (in introspector) Columns(ctx context.Context, ref db.ObjectRef) ([]db.ColumnInfo, error) {
	xcols, err := in.xcolumns(ctx, ref)
	if err != nil {
		return nil, err
	}
	alias := rowidAlias(xcols)
	out := make([]db.ColumnInfo, 0, len(xcols))
	for _, c := range xcols {
		info := db.ColumnInfo{
			Name:     c.name,
			Position: c.cid + 1,
			DBType:   c.dbType,
			Nullable: !c.notNull && c.name != alias,
		}
		if c.dflt.Valid {
			d := c.dflt.String
			info.Default = &d
		}
		out = append(out, info)
	}
	return out, nil
}

// rowidAlias returns the name of the single INTEGER primary key column, or "".
func rowidAlias(cols []xcolumn) string {
	pk := pkColumns(cols)
	if len(pk) != 1 {
		return ""
	}
	for _, c := range cols {
		if c.name == pk[0] && strings.EqualFold(c.dbType, "INTEGER") {
			return c.name
		}
	}
	return ""
}

// pkColumns returns the primary key columns ordered by their position in the key.
func pkColumns(cols []xcolumn) []string {
	var key []xcolumn
	for _, c := range cols {
		if c.pk > 0 {
			key = append(key, c)
		}
	}
	sort.Slice(key, func(i, j int) bool { return key[i].pk < key[j].pk })
	names := make([]string, len(key))
	for i, c := range key {
		names[i] = c.name
	}
	return names
}

// PrimaryKey lists the primary key columns in key order; an empty slice when there is none.
func (in introspector) PrimaryKey(ctx context.Context, ref db.ObjectRef) ([]string, error) {
	cols, err := in.xcolumns(ctx, ref)
	if err != nil {
		return nil, err
	}
	return pkColumns(cols), nil
}

// ForeignKeys lists the foreign keys grouped by id, columns in key order. A reference written
// without columns points at the referenced table's primary key.
func (in introspector) ForeignKeys(ctx context.Context, ref db.ObjectRef) ([]db.ForeignKey, error) {
	if err := checkMain(ref.Database, ref.Schema); err != nil {
		return nil, err
	}
	byID := map[int]*db.ForeignKey{}
	var ids []int
	implicit := map[int]bool{}
	err := in.each(ctx, "PRAGMA foreign_key_list("+quote(ref.Name)+")", func(r *sql.Rows) error {
		var id, seq int
		var table, from, onUpdate, onDelete, match string
		var to sql.NullString
		if err := r.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return err
		}
		fk, ok := byID[id]
		if !ok {
			fk = &db.ForeignKey{RefSchema: mainDB, RefTable: table, OnUpdate: onUpdate, OnDelete: onDelete}
			byID[id] = fk
			ids = append(ids, id)
		}
		fk.Columns = append(fk.Columns, from)
		fk.RefColumns = append(fk.RefColumns, to.String)
		implicit[id] = implicit[id] || !to.Valid
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Ints(ids)
	out := make([]db.ForeignKey, 0, len(ids))
	for _, id := range ids {
		fk := *byID[id]
		if implicit[id] {
			if fk.RefColumns, err = in.PrimaryKey(ctx, db.ObjectRef{Database: mainDB, Schema: mainDB, Name: fk.RefTable}); err != nil {
				return nil, err
			}
		}
		out = append(out, fk)
	}
	return out, nil
}

type indexEntry struct {
	db.Index
	origin string
}

func (in introspector) indexes(ctx context.Context, ref db.ObjectRef) ([]indexEntry, error) {
	if err := checkMain(ref.Database, ref.Schema); err != nil {
		return nil, err
	}
	var list []indexEntry
	err := in.each(ctx, "PRAGMA index_list("+quote(ref.Name)+")", func(r *sql.Rows) error {
		var seq int
		var e indexEntry
		var partial bool
		if err := r.Scan(&seq, &e.Name, &e.Unique, &e.origin, &partial); err != nil {
			return err
		}
		e.Primary = e.origin == "pk"
		list = append(list, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for i := range list {
		if list[i].Columns, err = in.indexColumns(ctx, list[i].Name); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// indexColumns reads the key columns of an index; an expression is shown as "(expression)".
func (in introspector) indexColumns(ctx context.Context, index string) ([]string, error) {
	cols := []string{}
	err := in.each(ctx, "PRAGMA index_info("+quote(index)+")", func(r *sql.Rows) error {
		var seqno, cid int
		var name sql.NullString
		if err := r.Scan(&seqno, &cid, &name); err != nil {
			return err
		}
		if !name.Valid {
			name.String = "(expression)"
		}
		cols = append(cols, name.String)
		return nil
	})
	return cols, err
}

// Indexes lists every index by name, the automatic ones behind UNIQUE and PRIMARY KEY included.
func (in introspector) Indexes(ctx context.Context, ref db.ObjectRef) ([]db.Index, error) {
	list, err := in.indexes(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := make([]db.Index, len(list))
	for i, e := range list {
		out[i] = e.Index
	}
	return out, nil
}

// Constraints lists the primary key, the UNIQUE constraints, the foreign keys and the CHECKs
// found in the table's CREATE TABLE statement.
func (in introspector) Constraints(ctx context.Context, ref db.ObjectRef) ([]db.Constraint, error) {
	pk, err := in.PrimaryKey(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := []db.Constraint{}
	if len(pk) > 0 {
		out = append(out, db.Constraint{Kind: db.ConstraintPrimaryKey, Columns: pk})
	}
	idx, err := in.indexes(ctx, ref)
	if err != nil {
		return nil, err
	}
	for _, e := range idx {
		if e.origin == "u" {
			out = append(out, db.Constraint{Name: e.Name, Kind: db.ConstraintUnique, Columns: e.Columns})
		}
	}
	fks, err := in.ForeignKeys(ctx, ref)
	if err != nil {
		return nil, err
	}
	for _, fk := range fks {
		out = append(out, db.Constraint{Kind: db.ConstraintForeignKey, Columns: fk.Columns})
	}
	var create string
	err = in.each(ctx, "SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = ?", func(r *sql.Rows) error {
		var s sql.NullString
		err := r.Scan(&s)
		create = s.String
		return err
	}, ref.Name)
	if err != nil {
		return nil, err
	}
	return append(out, scanChecks(create)...), nil
}

// DDL returns the stored CREATE statement of the table or view, then those of its indexes.
// Automatic indexes have no stored statement and are skipped.
func (in introspector) DDL(ctx context.Context, ref db.ObjectRef) (string, error) {
	if err := checkMain(ref.Database, ref.Schema); err != nil {
		return "", err
	}
	var stmts []string
	collect := func(r *sql.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		stmts = append(stmts, s+";")
		return nil
	}
	err := in.each(ctx, "SELECT sql FROM sqlite_schema WHERE type IN ('table', 'view') AND name = ? AND sql IS NOT NULL",
		collect, ref.Name)
	if err != nil {
		return "", err
	}
	if len(stmts) == 0 {
		return "", fmt.Errorf("sqlite: %w: %s", db.ErrObjectNotFound, ref)
	}
	err = in.each(ctx, "SELECT sql FROM sqlite_schema WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL ORDER BY name",
		collect, ref.Name)
	if err != nil {
		return "", err
	}
	return strings.Join(stmts, "\n\n"), nil
}

// EstimatedRowCount reads the row count ANALYZE stored in sqlite_stat1; known is false when
// the table was never analysed.
func (in introspector) EstimatedRowCount(ctx context.Context, ref db.ObjectRef) (int64, bool, error) {
	if err := checkMain(ref.Database, ref.Schema); err != nil {
		return 0, false, err
	}
	var stats int
	err := in.each(ctx, "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'sqlite_stat1'",
		func(r *sql.Rows) error { return r.Scan(&stats) })
	if err != nil || stats == 0 {
		return 0, false, err
	}
	var stat string
	err = in.each(ctx, "SELECT stat FROM sqlite_stat1 WHERE tbl = ? ORDER BY idx IS NOT NULL LIMIT 1",
		func(r *sql.Rows) error { return r.Scan(&stat) }, ref.Name)
	if err != nil {
		return 0, false, err
	}
	fields := strings.Fields(stat)
	if len(fields) == 0 {
		return 0, false, nil
	}
	n, perr := strconv.ParseInt(fields[0], 10, 64)
	if perr != nil {
		return 0, false, nil
	}
	return n, true, nil
}
