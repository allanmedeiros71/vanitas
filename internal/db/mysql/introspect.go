package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// introspector reads information_schema. Every name travels as a placeholder (S-02-09). A MySQL
// schema is a database, so the schema argument is the TABLE_SCHEMA everywhere.
type introspector struct {
	c *Conn
}

// each runs stmt and calls fn for every row.
func (in introspector) each(ctx context.Context, stmt string, fn func(*sql.Rows) error, args ...any) error {
	rows, err := in.c.pool.QueryContext(ctx, stmt, args...)
	if err != nil {
		return wrapErr(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return wrapErr(err)
		}
	}
	return wrapErr(rows.Err())
}

// systemDatabases are hidden from the listing (D-29).
var systemDatabases = map[string]bool{
	"information_schema": true,
	"performance_schema": true,
	"mysql":              true,
	"sys":                true,
}

// Databases lists the accessible databases, system ones excluded.
func (in introspector) Databases(ctx context.Context) ([]string, error) {
	out := []string{}
	err := in.each(ctx, "SHOW DATABASES", func(r *sql.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		if !systemDatabases[s] {
			out = append(out, s)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// Schemas returns the database itself: a MySQL schema is a database.
func (in introspector) Schemas(_ context.Context, database string) ([]string, error) {
	return []string{database}, nil
}

// tableKinds maps information_schema.TABLES.TABLE_TYPE to the object kind and its display rank.
var tableKinds = map[string]db.ObjectKind{
	"BASE TABLE":       db.ObjectTable,
	"SYSTEM VERSIONED": db.ObjectTable,
	"VIEW":             db.ObjectView,
	"SEQUENCE":         db.ObjectSequence,
}

// kindRank is the display order of the object kinds.
var kindRank = map[db.ObjectKind]int{
	db.ObjectTable:     1,
	db.ObjectView:      2,
	db.ObjectFunction:  3,
	db.ObjectProcedure: 4,
	db.ObjectSequence:  5,
	db.ObjectTrigger:   6,
}

// Objects lists tables, views, functions, procedures, sequences and triggers of a schema.
func (in introspector) Objects(ctx context.Context, database, schema string) ([]db.Object, error) {
	out := []db.Object{}
	add := func(name string, kind db.ObjectKind) {
		out = append(out, db.Object{Database: database, Schema: schema, Name: name, Kind: kind})
	}
	queries := []struct {
		stmt string
		kind func(string) (db.ObjectKind, bool)
	}{
		{
			`SELECT TABLE_NAME, TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`,
			func(t string) (db.ObjectKind, bool) { k, ok := tableKinds[t]; return k, ok },
		},
		{
			`SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ?`,
			func(t string) (db.ObjectKind, bool) {
				if t == "PROCEDURE" {
					return db.ObjectProcedure, true
				}
				return db.ObjectFunction, true
			},
		},
		{
			`SELECT TRIGGER_NAME, 'TRIGGER' FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?`,
			func(string) (db.ObjectKind, bool) { return db.ObjectTrigger, true },
		},
	}
	for _, q := range queries {
		err := in.each(ctx, q.stmt, func(r *sql.Rows) error {
			var name, typ string
			if err := r.Scan(&name, &typ); err != nil {
				return err
			}
			if kind, ok := q.kind(typ); ok {
				add(name, kind)
			}
			return nil
		}, schema)
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := kindRank[out[i].Kind], kindRank[out[j].Kind]; ri != rj {
			return ri < rj
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// displayWidthRE matches the display width older servers (and MariaDB) append to integer types.
// tinyint is left alone: tinyint(1) is the boolean convention.
var displayWidthRE = regexp.MustCompile(`^((?:small|medium|big)?int)\(\d+\)`)

// stripDisplayWidth turns "int(11) unsigned" into "int unsigned".
func stripDisplayWidth(columnType string) string {
	return displayWidthRE.ReplaceAllString(columnType, "$1")
}

// Columns lists the columns of a table or view in table order.
func (in introspector) Columns(ctx context.Context, ref db.ObjectRef) ([]db.ColumnInfo, error) {
	out := []db.ColumnInfo{}
	err := in.each(ctx, `SELECT COLUMN_NAME, ORDINAL_POSITION, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT, COLUMN_COMMENT
		  FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		 ORDER BY ORDINAL_POSITION`, func(r *sql.Rows) error {
		var ci db.ColumnInfo
		var nullable string
		if err := r.Scan(&ci.Name, &ci.Position, &ci.DBType, &nullable, &ci.Default, &ci.Comment); err != nil {
			return err
		}
		ci.DBType = stripDisplayWidth(ci.DBType)
		ci.Nullable = nullable == "YES"
		out = append(out, ci)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// PrimaryKey lists the primary key columns in key order.
func (in introspector) PrimaryKey(ctx context.Context, ref db.ObjectRef) ([]string, error) {
	out := []string{}
	err := in.each(ctx, `SELECT COLUMN_NAME FROM information_schema.KEY_COLUMN_USAGE
		 WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND CONSTRAINT_NAME = 'PRIMARY'
		 ORDER BY ORDINAL_POSITION`, func(r *sql.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// ForeignKeys lists the foreign keys of a table, columns in key order.
func (in introspector) ForeignKeys(ctx context.Context, ref db.ObjectRef) ([]db.ForeignKey, error) {
	out := []db.ForeignKey{}
	err := in.each(ctx, `SELECT k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_SCHEMA,
		       k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME, r.UPDATE_RULE, r.DELETE_RULE
		  FROM information_schema.KEY_COLUMN_USAGE k
		  JOIN information_schema.REFERENTIAL_CONSTRAINTS r
		    ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
		   AND r.TABLE_NAME = k.TABLE_NAME
		 WHERE k.TABLE_SCHEMA = ? AND k.TABLE_NAME = ? AND k.REFERENCED_TABLE_NAME IS NOT NULL
		 ORDER BY k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, func(r *sql.Rows) error {
		var name, col, refCol string
		var fk db.ForeignKey
		if err := r.Scan(&name, &col, &fk.RefSchema, &fk.RefTable, &refCol, &fk.OnUpdate, &fk.OnDelete); err != nil {
			return err
		}
		if n := len(out); n > 0 && out[n-1].Name == name {
			out[n-1].Columns = append(out[n-1].Columns, col)
			out[n-1].RefColumns = append(out[n-1].RefColumns, refCol)
			return nil
		}
		fk.Name, fk.Columns, fk.RefColumns = name, []string{col}, []string{refCol}
		out = append(out, fk)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// Indexes lists the indexes of a table with their columns in index order. A functional key part
// has no column name and shows as "(expression)".
func (in introspector) Indexes(ctx context.Context, ref db.ObjectRef) ([]db.Index, error) {
	out := []db.Index{}
	err := in.each(ctx, `SELECT INDEX_NAME, COLUMN_NAME, NON_UNIQUE
		  FROM information_schema.STATISTICS
		 WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		 ORDER BY INDEX_NAME, SEQ_IN_INDEX`, func(r *sql.Rows) error {
		var name string
		var col sql.NullString
		var nonUnique int
		if err := r.Scan(&name, &col, &nonUnique); err != nil {
			return err
		}
		column := "(expression)"
		if col.Valid {
			column = col.String
		}
		if n := len(out); n > 0 && out[n-1].Name == name {
			out[n-1].Columns = append(out[n-1].Columns, column)
			return nil
		}
		out = append(out, db.Index{Name: name, Columns: []string{column}, Unique: nonUnique == 0, Primary: name == "PRIMARY"})
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// constraintKinds maps TABLE_CONSTRAINTS.CONSTRAINT_TYPE to the kind.
var constraintKinds = map[string]db.ConstraintKind{
	"PRIMARY KEY": db.ConstraintPrimaryKey,
	"UNIQUE":      db.ConstraintUnique,
	"FOREIGN KEY": db.ConstraintForeignKey,
	"CHECK":       db.ConstraintCheck,
}

// Constraints lists primary key, unique, foreign key and check constraints.
func (in introspector) Constraints(ctx context.Context, ref db.ObjectRef) ([]db.Constraint, error) {
	// MariaDB names checks per table, MySQL per schema: only MariaDB can filter by table.
	// Only CHECK rows take a clause: a key may share its name with a check elsewhere.
	checkTable := ""
	if in.c.info.Product == "MariaDB" {
		checkTable = " AND cc.TABLE_NAME = tc.TABLE_NAME"
	}
	out := []db.Constraint{}
	err := in.each(ctx, `SELECT tc.CONSTRAINT_NAME, tc.CONSTRAINT_TYPE, cc.CHECK_CLAUSE
		  FROM information_schema.TABLE_CONSTRAINTS tc
		  LEFT JOIN information_schema.CHECK_CONSTRAINTS cc
		    ON tc.CONSTRAINT_TYPE = 'CHECK'
		   AND cc.CONSTRAINT_SCHEMA = tc.CONSTRAINT_SCHEMA AND cc.CONSTRAINT_NAME = tc.CONSTRAINT_NAME`+checkTable+`
		 WHERE tc.TABLE_SCHEMA = ? AND tc.TABLE_NAME = ? AND tc.CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE', 'FOREIGN KEY', 'CHECK')
		 ORDER BY tc.CONSTRAINT_NAME`, func(r *sql.Rows) error {
		var c db.Constraint
		var kind string
		var clause sql.NullString
		if err := r.Scan(&c.Name, &kind, &clause); err != nil {
			return err
		}
		c.Kind, c.Definition, c.Columns = constraintKinds[kind], clause.String, []string{}
		out = append(out, c)
		return nil
	}, ref.Schema, ref.Name)
	if err != nil {
		return nil, err
	}
	cols := map[string][]string{}
	err = in.each(ctx, `SELECT CONSTRAINT_NAME, COLUMN_NAME FROM information_schema.KEY_COLUMN_USAGE
		 WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY CONSTRAINT_NAME, ORDINAL_POSITION`, func(r *sql.Rows) error {
		var name, col string
		if err := r.Scan(&name, &col); err != nil {
			return err
		}
		cols[name] = append(cols[name], col)
		return nil
	}, ref.Schema, ref.Name)
	for i := range out {
		if c, ok := cols[out[i].Name]; ok {
			out[i].Columns = c
		}
	}
	return out, err
}

// definerRE matches the owner clause SHOW CREATE VIEW prints, with the space that follows it.
var definerRE = regexp.MustCompile("DEFINER=`(?:[^`]|``)*`@`(?:[^`]|``)*` ")

// stripDefiner removes the owner clause from a view statement.
func stripDefiner(stmt string) string { return definerRE.ReplaceAllString(stmt, "") }

// DDL returns SHOW CREATE TABLE or SHOW CREATE VIEW of the object, without the view's DEFINER.
func (in introspector) DDL(ctx context.Context, ref db.ObjectRef) (string, error) {
	var tableType string
	err := in.each(ctx, `SELECT TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`,
		func(r *sql.Rows) error { return r.Scan(&tableType) }, ref.Database, ref.Name)
	if err != nil {
		return "", err
	}
	kind, ok := tableKinds[tableType]
	if !ok || (kind != db.ObjectTable && kind != db.ObjectView) {
		return "", fmt.Errorf("mysql: %w: %s", db.ErrObjectNotFound, ref)
	}
	q := dialect.MySQL().QuoteIdent
	show := "SHOW CREATE TABLE "
	if kind == db.ObjectView {
		show = "SHOW CREATE VIEW "
	}
	var stmt string
	err = in.each(ctx, show+q(ref.Database)+"."+q(ref.Name), func(r *sql.Rows) error {
		cols, err := r.Columns()
		if err != nil {
			return err
		}
		vals := make([]sql.RawBytes, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := r.Scan(dest...); err != nil {
			return err
		}
		stmt = string(vals[1])
		return nil
	})
	if err != nil {
		return "", err
	}
	if kind == db.ObjectView {
		stmt = stripDefiner(stmt)
	}
	return stmt + ";", nil
}

// EstimatedRowCount returns TABLES.TABLE_ROWS; known is false when the server has no estimate.
func (in introspector) EstimatedRowCount(ctx context.Context, ref db.ObjectRef) (int64, bool, error) {
	var rows sql.NullInt64
	found := false
	err := in.each(ctx, `SELECT TABLE_ROWS FROM information_schema.TABLES
		 WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND TABLE_TYPE <> 'VIEW'`, func(r *sql.Rows) error {
		found = true
		return r.Scan(&rows)
	}, ref.Schema, ref.Name)
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, fmt.Errorf("mysql: table %s not found", ref)
	}
	return rows.Int64, rows.Valid, nil
}
