package structure_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/structure"
)

func cells(rows [][]db.Value) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		parts := make([]string, len(r))
		for j, v := range r {
			if v.Null {
				t := "NULL"
				parts[j] = t
			} else {
				parts[j] = v.Text
			}
		}
		out[i] = strings.Join(parts, " | ")
	}
	return out
}

func names(cols []db.Column) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out
}

func check(t *testing.T, cols []db.Column, rows [][]db.Value, wantCols, wantRows []string) {
	t.Helper()
	if got := names(cols); !reflect.DeepEqual(got, wantCols) {
		t.Errorf("columns = %q, want %q", got, wantCols)
	}
	if got := cells(rows); !reflect.DeepEqual(got, wantRows) {
		t.Errorf("rows = %q, want %q", got, wantRows)
	}
}

func TestColumns(t *testing.T) {
	zero := "0"
	cols, rows := structure.Columns([]db.ColumnInfo{
		{Name: "id", DBType: "INTEGER"},
		{Name: "balance", DBType: "DECIMAL(12,2)", Default: &zero},
		{Name: "email", DBType: "text", Nullable: true, Comment: "login e-mail"},
	}, []string{"id"})
	check(t, cols, rows, []string{"Name", "Type", "Nullable", "Default", "PK", "Comment"}, []string{
		"id | INTEGER | no |  | ✓ | ",
		"balance | DECIMAL(12,2) | no | 0 |  | ",
		"email | text | yes |  |  | login e-mail",
	})
}

func TestConstraintsDropForeignKeys(t *testing.T) {
	cols, rows := structure.Constraints([]db.Constraint{
		{Name: "pk", Kind: db.ConstraintPrimaryKey, Columns: []string{"id"}},
		{Name: "u", Kind: db.ConstraintUnique, Columns: []string{"a", "b"}},
		{Name: "fk", Kind: db.ConstraintForeignKey, Columns: []string{"x"}},
		{Name: "c", Kind: db.ConstraintCheck, Definition: "status IN ('a')"},
	})
	check(t, cols, rows, []string{"Name", "Type", "Columns", "Definition"}, []string{
		"pk | PRIMARY KEY | id | ",
		"u | UNIQUE | a, b | ",
		"c | CHECK |  | status IN ('a')",
	})
}

func TestForeignKeys(t *testing.T) {
	cols, rows := structure.ForeignKeys("public", []db.ForeignKey{
		{Name: "a", Columns: []string{"e"}, RefSchema: "audit", RefTable: "events", RefColumns: []string{"id"}, OnUpdate: "NO ACTION", OnDelete: "CASCADE"},
		{Name: "b", Columns: []string{"u"}, RefSchema: "public", RefTable: "users", RefColumns: []string{"id"}},
		{Name: "c", Columns: []string{"p", "q"}, RefTable: "t", RefColumns: []string{"x", "y"}},
	})
	check(t, cols, rows, []string{"Name", "Columns", "References", "On update", "On delete"}, []string{
		"a | e | audit.events(id) | NO ACTION | CASCADE",
		"b | u | users(id) |  | ",
		"c | p, q | t(x, y) |  | ",
	})
}

func TestIndexes(t *testing.T) {
	cols, rows := structure.Indexes([]db.Index{
		{Name: "pk", Columns: []string{"id"}, Unique: true, Primary: true},
		{Name: "u", Columns: []string{"a"}, Unique: true},
		{Name: "i", Columns: []string{"user_id", "status"}},
	})
	check(t, cols, rows, []string{"Name", "Columns", "Unique", "Type"}, []string{
		"pk | id | ✓ | PRIMARY KEY",
		"u | a | ✓ | UNIQUE",
		"i | user_id, status |  | INDEX",
	})
}

func TestEmptyInputsGiveNoRows(t *testing.T) {
	_, a := structure.Columns(nil, nil)
	_, b := structure.Constraints(nil)
	_, c := structure.ForeignKeys("", nil)
	_, d := structure.Indexes(nil)
	if len(a)+len(b)+len(c)+len(d) != 0 {
		t.Fatal("empty inputs gave rows")
	}
}
