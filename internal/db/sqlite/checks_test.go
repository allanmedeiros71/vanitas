package sqlite

import (
	"reflect"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func check(name, def string) db.Constraint {
	return db.Constraint{Name: name, Kind: db.ConstraintCheck, Definition: def}
}

func TestScanChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		sql  string
		want []db.Constraint
	}{
		{"none", "CREATE TABLE t (a INTEGER)", nil},
		{"empty", "", nil},
		{
			"unnamed",
			"CREATE TABLE t (qty INTEGER NOT NULL CHECK (qty > 0))",
			[]db.Constraint{check("", "(qty > 0)")},
		},
		{
			"named",
			"CREATE TABLE o (status TEXT CONSTRAINT orders_status_check CHECK (status IN ('new', 'paid')))",
			[]db.Constraint{check("orders_status_check", "(status IN ('new', 'paid'))")},
		},
		{
			"quoted name",
			`CREATE TABLE o (a INT, constraint "my ""ck""" check(a<>1))`,
			[]db.Constraint{check(`my "ck"`, "(a<>1)")},
		},
		{
			"bracket and backtick names",
			"CREATE TABLE o (a INT CONSTRAINT [b k] CHECK (a > 1), b INT CONSTRAINT `c k` CHECK (b > 2))",
			[]db.Constraint{check("b k", "(a > 1)"), check("c k", "(b > 2)")},
		},
		{
			"keyword in a string literal",
			"CREATE TABLE t (note TEXT DEFAULT 'CHECK (x)', it's INT)",
			nil,
		},
		{
			"keyword in an escaped string literal",
			"CREATE TABLE t (note TEXT DEFAULT 'it''s CHECK (x)' CHECK (note <> ''))",
			[]db.Constraint{check("", "(note <> '')")},
		},
		{
			"keyword in a quoted identifier and comments",
			"CREATE TABLE t (\"CHECK\" INT, -- CHECK (a)\n /* CHECK (b) */ [check] INT)",
			nil,
		},
		{
			"nested parentheses and a parenthesis in a string",
			"CREATE TABLE t (a INT, b INT, CHECK ((a + (b * 2)) > length(')')))",
			[]db.Constraint{check("", "((a + (b * 2)) > length(')'))")},
		},
		{
			"two checks in one table",
			"CREATE TABLE t (a INT CHECK (a > 0), b INT, CONSTRAINT b_pos CHECK(b >= 0))",
			[]db.Constraint{check("", "(a > 0)"), check("b_pos", "(b >= 0)")},
		},
		{
			"lowercase keyword over lines",
			"create table t (\n  a int\n  check\n  (\n a in (1, 2)\n )\n)",
			[]db.Constraint{check("", "(\n a in (1, 2)\n )")},
		},
		{
			"CONSTRAINT not directly before CHECK",
			"CREATE TABLE t (a INT CONSTRAINT nn NOT NULL CHECK (a > 0))",
			[]db.Constraint{check("", "(a > 0)")},
		},
		{"word containing check", "CREATE TABLE t (checked INT, rechecks INT, ck_check(a))", nil},
		{"check not followed by a parenthesis", "CREATE TABLE t (check_ INT, a check)", nil},
		{"unbalanced", "CREATE TABLE t (a INT CHECK (a > (0)", nil},
		{"unterminated string", "CREATE TABLE t (a TEXT CHECK (a <> 'x))", nil},
		{"unterminated comment", "CREATE TABLE t (a INT) /* CHECK (a)", nil},
		{"unterminated bracket", "CREATE TABLE t (a INT CONSTRAINT [x CHECK (a)", nil},
		{"line comment at the end", "CREATE TABLE t (a INT CHECK (a > 0)) -- CHECK (z)", []db.Constraint{check("", "(a > 0)")}},
		{"dollar and unicode words", "CREATE TABLE t (a$b INT, ção INT CONSTRAINT ção_ck CHECK (ção > 0))", []db.Constraint{check("ção_ck", "(ção > 0)")}},
	} {
		if got := scanChecks(tc.sql); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: scanChecks = %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

func TestTokenize(t *testing.T) {
	t.Parallel()
	got := tokenize("a_1 'x''y' \"q\"\"r\" `b` [c d] ( -- c\n/* d */ $z\t\r")
	want := []token{
		{tokWord, "a_1", 0, 3},
		{tokString, "x'y", 4, 10},
		{tokQuoted, `q"r`, 11, 17},
		{tokQuoted, "b", 18, 21},
		{tokQuoted, "c d", 22, 27},
		{tokPunct, "(", 28, 29},
		{tokWord, "$z", 43, 45},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tokenize = %#v\nwant %#v", got, want)
	}
}
