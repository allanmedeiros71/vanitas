// Package structure turns the catalog's description of a table (columns, constraints, foreign
// keys, indexes) into the headers and rows of a grid. It does no I/O.
package structure

import (
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// Texts shown instead of the grid when a table has none of the thing.
const (
	NoConstraints = "No constraints"
	NoForeignKeys = "No foreign keys"
	NoIndexes     = "No indexes"
)

const check = "✓"

func header(names ...string) []db.Column {
	out := make([]db.Column, len(names))
	for i, n := range names {
		out[i] = db.Column{Name: n, DBType: "TEXT", Kind: db.KindText}
	}
	return out
}

// row builds a row of plain, never NULL, text values.
func row(cells ...string) []db.Value {
	out := make([]db.Value, len(cells))
	for i, c := range cells {
		out[i] = db.Value{Text: c}
	}
	return out
}

func list(s []string) string { return strings.Join(s, ", ") }

func mark(b bool) string {
	if b {
		return check
	}
	return ""
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// Columns describes the columns of a table; pk lists its primary key columns.
func Columns(cols []db.ColumnInfo, pk []string) ([]db.Column, [][]db.Value) {
	rows := make([][]db.Value, 0, len(cols))
	for _, c := range cols {
		def := ""
		if c.Default != nil {
			def = *c.Default
		}
		inPK := false
		for _, p := range pk {
			inPK = inPK || p == c.Name
		}
		rows = append(rows, row(c.Name, c.DBType, yesNo(c.Nullable), def, mark(inPK), c.Comment))
	}
	return header("Name", "Type", "Nullable", "Default", "PK", "Comment"), rows
}

var constraintTypes = map[db.ConstraintKind]string{
	db.ConstraintPrimaryKey: "PRIMARY KEY",
	db.ConstraintUnique:     "UNIQUE",
	db.ConstraintCheck:      "CHECK",
}

// Constraints describes the primary key, unique and check constraints; foreign keys have their
// own sub-tab.
func Constraints(cs []db.Constraint) ([]db.Column, [][]db.Value) {
	rows := [][]db.Value{}
	for _, c := range cs {
		typ, ok := constraintTypes[c.Kind]
		if !ok {
			continue
		}
		rows = append(rows, row(c.Name, typ, list(c.Columns), c.Definition))
	}
	return header("Name", "Type", "Columns", "Definition"), rows
}

// ForeignKeys describes the foreign keys of a table in schema; a reference into another schema
// is qualified.
func ForeignKeys(schema string, fks []db.ForeignKey) ([]db.Column, [][]db.Value) {
	rows := make([][]db.Value, 0, len(fks))
	for _, fk := range fks {
		ref := fk.RefTable + "(" + list(fk.RefColumns) + ")"
		if fk.RefSchema != "" && fk.RefSchema != schema {
			ref = fk.RefSchema + "." + ref
		}
		rows = append(rows, row(fk.Name, list(fk.Columns), ref, fk.OnUpdate, fk.OnDelete))
	}
	return header("Name", "Columns", "References", "On update", "On delete"), rows
}

// Indexes describes the indexes of a table.
func Indexes(idx []db.Index) ([]db.Column, [][]db.Value) {
	rows := make([][]db.Value, 0, len(idx))
	for _, i := range idx {
		typ := "INDEX"
		switch {
		case i.Primary:
			typ = "PRIMARY KEY"
		case i.Unique:
			typ = "UNIQUE"
		}
		rows = append(rows, row(i.Name, list(i.Columns), mark(i.Unique), typ))
	}
	return header("Name", "Columns", "Unique", "Type"), rows
}
