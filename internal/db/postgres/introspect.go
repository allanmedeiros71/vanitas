package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// introspector reads the catalog. Every name travels as a placeholder (S-02-09), and each call
// uses the pool of the database it asks about (D-29).
type introspector struct {
	c *Conn
}

// each runs query on the pool of database and calls fn for every row.
func (in introspector) each(ctx context.Context, database, query string, fn func(pgx.Rows) error, args ...any) error {
	p, err := in.c.pool(database)
	if err != nil {
		return err
	}
	rows, err := p.Query(ctx, query, args...)
	if err != nil {
		return wrapErr(err, false)
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return wrapErr(err, false)
		}
	}
	return wrapErr(rows.Err(), false)
}

// Databases lists the databases the user may connect to, templates excluded.
func (in introspector) Databases(ctx context.Context) ([]string, error) {
	out := []string{}
	err := in.each(ctx, "", `SELECT datname::text FROM pg_database
		WHERE NOT datistemplate AND datallowconn AND has_database_privilege(datname, 'CONNECT')
		ORDER BY 1`, func(r pgx.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// Schemas lists the schemas of database, system schemas excluded.
func (in introspector) Schemas(ctx context.Context, database string) ([]string, error) {
	out := []string{}
	err := in.each(ctx, database, `SELECT nspname::text FROM pg_namespace
		WHERE nspname NOT IN ('pg_catalog', 'information_schema')
		  AND nspname NOT LIKE 'pg\_toast%' AND nspname NOT LIKE 'pg\_temp\_%'
		ORDER BY nspname COLLATE "C"`, func(r pgx.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// objectKinds maps the rank of the Objects query to the kind, in display order.
var objectKinds = map[int]db.ObjectKind{
	1: db.ObjectTable,
	2: db.ObjectView,
	3: db.ObjectFunction,
	4: db.ObjectProcedure,
	5: db.ObjectSequence,
	6: db.ObjectTrigger,
}

// Objects lists tables, views, functions, procedures, sequences and triggers of a schema.
// Functions that belong to an extension are left out.
func (in introspector) Objects(ctx context.Context, database, schema string) ([]db.Object, error) {
	out := []db.Object{}
	err := in.each(ctx, database, `SELECT k, name FROM (
		SELECT CASE c.relkind WHEN 'r' THEN 1 WHEN 'p' THEN 1 WHEN 'v' THEN 2 WHEN 'm' THEN 2 ELSE 5 END AS k,
		       c.relname::text AS name
		  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'S')
		UNION ALL
		SELECT CASE p.prokind WHEN 'p' THEN 4 ELSE 3 END, p.proname::text
		  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		 WHERE n.nspname = $1 AND p.prokind IN ('f', 'p')
		   AND NOT EXISTS (SELECT 1 FROM pg_depend d
		                    WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
		UNION ALL
		SELECT 6, t.tgname::text
		  FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND NOT t.tgisinternal
	) o ORDER BY k, name COLLATE "C"`, func(r pgx.Rows) error {
		var k int
		var name string
		if err := r.Scan(&k, &name); err != nil {
			return err
		}
		out = append(out, db.Object{Database: database, Schema: schema, Name: name, Kind: objectKinds[k]})
		return nil
	}, schema)
	return out, err
}

// Columns lists the columns of a table or view in table order.
func (in introspector) Columns(ctx context.Context, ref db.ObjectRef) ([]db.ColumnInfo, error) {
	out := []db.ColumnInfo{}
	err := in.each(ctx, ref.Database, `SELECT a.attname::text,
		       (row_number() OVER (ORDER BY a.attnum))::int,
		       format_type(a.atttypid, a.atttypmod),
		       NOT a.attnotnull,
		       pg_get_expr(d.adbin, d.adrelid),
		       coalesce(col_description(a.attrelid, a.attnum), '')
		  FROM pg_attribute a
		  JOIN pg_class c ON c.oid = a.attrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		  LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		 WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
		 ORDER BY a.attnum`, func(r pgx.Rows) error {
		var ci db.ColumnInfo
		if err := r.Scan(&ci.Name, &ci.Position, &ci.DBType, &ci.Nullable, &ci.Default, &ci.Comment); err != nil {
			return err
		}
		out = append(out, ci)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// keyColumns is the SQL fragment that lists the column names of constraint column array arr
// (conkey or confkey) of table rel, in key order.
func keyColumns(arr, rel string) string {
	return `ARRAY(SELECT a.attname::text
		FROM unnest(` + arr + `) WITH ORDINALITY AS k(attnum, ord)
		JOIN pg_attribute a ON a.attrelid = ` + rel + ` AND a.attnum = k.attnum
		ORDER BY k.ord)`
}

// PrimaryKey lists the primary key columns in key order.
func (in introspector) PrimaryKey(ctx context.Context, ref db.ObjectRef) ([]string, error) {
	out := []string{}
	err := in.each(ctx, ref.Database, `SELECT `+keyColumns("con.conkey", "con.conrelid")+`
		  FROM pg_constraint con
		  JOIN pg_class c ON c.oid = con.conrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = $2 AND con.contype = 'p'`, func(r pgx.Rows) error {
		return r.Scan(&out)
	}, ref.Schema, ref.Name)
	return out, err
}

// actionWords maps the pg_constraint action codes to words.
var actionWords = map[string]string{
	"a": "NO ACTION",
	"r": "RESTRICT",
	"c": "CASCADE",
	"n": "SET NULL",
	"d": "SET DEFAULT",
}

// ForeignKeys lists the foreign keys of a table.
func (in introspector) ForeignKeys(ctx context.Context, ref db.ObjectRef) ([]db.ForeignKey, error) {
	out := []db.ForeignKey{}
	err := in.each(ctx, ref.Database, `SELECT con.conname::text, `+keyColumns("con.conkey", "con.conrelid")+`,
		       rn.nspname::text, rc.relname::text, `+keyColumns("con.confkey", "con.confrelid")+`,
		       con.confupdtype::text, con.confdeltype::text
		  FROM pg_constraint con
		  JOIN pg_class c ON c.oid = con.conrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		  JOIN pg_class rc ON rc.oid = con.confrelid
		  JOIN pg_namespace rn ON rn.oid = rc.relnamespace
		 WHERE n.nspname = $1 AND c.relname = $2 AND con.contype = 'f'
		 ORDER BY con.conname COLLATE "C"`, func(r pgx.Rows) error {
		var fk db.ForeignKey
		var upd, del string
		if err := r.Scan(&fk.Name, &fk.Columns, &fk.RefSchema, &fk.RefTable, &fk.RefColumns, &upd, &del); err != nil {
			return err
		}
		fk.OnUpdate, fk.OnDelete = actionWords[upd], actionWords[del]
		out = append(out, fk)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// Indexes lists the indexes of a table with their key columns in index order. An expression
// column shows as the expression.
func (in introspector) Indexes(ctx context.Context, ref db.ObjectRef) ([]db.Index, error) {
	out := []db.Index{}
	err := in.each(ctx, ref.Database, `SELECT ic.relname::text,
		       ARRAY(SELECT CASE WHEN i.indkey[k.ord - 1] <> 0
		                         THEN (SELECT a.attname::text FROM pg_attribute a
		                                WHERE a.attrelid = i.indrelid AND a.attnum = i.indkey[k.ord - 1])
		                         ELSE pg_get_indexdef(i.indexrelid, k.ord, true) END
		               FROM generate_series(1, i.indnkeyatts::int) AS k(ord) ORDER BY k.ord),
		       i.indisunique, i.indisprimary
		  FROM pg_index i
		  JOIN pg_class ic ON ic.oid = i.indexrelid
		  JOIN pg_class c ON c.oid = i.indrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = $2
		 ORDER BY ic.relname COLLATE "C"`, func(r pgx.Rows) error {
		var ix db.Index
		if err := r.Scan(&ix.Name, &ix.Columns, &ix.Unique, &ix.Primary); err != nil {
			return err
		}
		out = append(out, ix)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// constraintKinds maps pg_constraint.contype to the kind.
var constraintKinds = map[string]db.ConstraintKind{
	"p": db.ConstraintPrimaryKey,
	"u": db.ConstraintUnique,
	"f": db.ConstraintForeignKey,
	"c": db.ConstraintCheck,
}

// Constraints lists primary key, unique, foreign key and check constraints.
func (in introspector) Constraints(ctx context.Context, ref db.ObjectRef) ([]db.Constraint, error) {
	out := []db.Constraint{}
	err := in.each(ctx, ref.Database, `SELECT con.conname::text, con.contype::text, `+keyColumns("con.conkey", "con.conrelid")+`,
		       pg_get_constraintdef(con.oid)
		  FROM pg_constraint con
		  JOIN pg_class c ON c.oid = con.conrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = $2 AND con.contype IN ('p', 'f', 'u', 'c')
		 ORDER BY con.conname COLLATE "C"`, func(r pgx.Rows) error {
		var c db.Constraint
		var kind string
		if err := r.Scan(&c.Name, &kind, &c.Columns, &c.Definition); err != nil {
			return err
		}
		c.Kind = constraintKinds[kind]
		out = append(out, c)
		return nil
	}, ref.Schema, ref.Name)
	return out, err
}

// EstimatedRowCount returns pg_class.reltuples; known is false for a table never analyzed.
func (in introspector) EstimatedRowCount(ctx context.Context, ref db.ObjectRef) (int64, bool, error) {
	var tuples float64
	found := false
	err := in.each(ctx, ref.Database, `SELECT c.reltuples::float8
		  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind IN ('r', 'p', 'm')`, func(r pgx.Rows) error {
		found = true
		return r.Scan(&tuples)
	}, ref.Schema, ref.Name)
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, fmt.Errorf("postgres: table %s not found", ref)
	}
	if tuples < 0 {
		return 0, false, nil
	}
	return int64(tuples), true, nil
}
