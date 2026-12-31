package sqlfmt

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

var dialects = []string{"postgres", "mysql", "sqlite"}

func format(t *testing.T, sql, dialect string) string {
	t.Helper()
	out, err := Format(sql, dialect)
	if err != nil {
		t.Fatalf("Format(%q, %s): %v", sql, dialect, err)
	}
	return out
}

var exact = []struct{ in, want string }{
	{
		"select * from a where x in (select id from b where c=1) and d=2",
		"SELECT *\nFROM a\nWHERE x IN (\n  SELECT id\n  FROM b\n  WHERE c = 1\n)\n  AND d = 2",
	},
	{
		"with r as (select 1) select * from r union all select 2",
		"WITH r AS (\n  SELECT 1\n)\nSELECT *\nFROM r\nUNION ALL\nSELECT 2",
	},
	{"insert into t(a,b) values(1,2),(3,4)", "INSERT INTO t(a, b)\nVALUES(1, 2), (3, 4)"},
	{"update t set a=1,b=2 where id=3", "UPDATE t\nSET a = 1, b = 2\nWHERE id = 3"},
	{"delete from t where a=1 or b=2", "DELETE FROM t\nWHERE a = 1\n  OR b = 2"},
	{"create table t (a int,\n  b int)", "CREATE TABLE t (a int,\n  b int)"},
	{
		"select case when a and b then 1 end from t left join u on u.id=t.id and u.x=1",
		"SELECT CASE WHEN a AND b THEN 1 END\nFROM t\nLEFT JOIN u ON u.id = t.id\n  AND u.x = 1",
	},
	{"", ""},
	{" \n\t ", ""},
	{";", ";"},
	{";;select 1;;", ";;\n\nSELECT 1;;"},
	{"  select 1  ;  select 2 ; ", "SELECT 1;\n\nSELECT 2;"},
	{"select 1; -- a\nselect 2", "SELECT 1; -- a\n\nSELECT 2"},
	{"select 1; /* a */ select 2", "SELECT 1; /* a */\n\nSELECT 2"},
	{"select 1;\n-- a\nselect 2", "SELECT 1;\n\n-- a\nSELECT 2"},
	{"select 1 -- a\n;select 2", "SELECT 1 -- a\n;\n\nSELECT 2"},
	{"select 1; -- a\n;", "SELECT 1; -- a\n;"},
	{"select 1\n/* a */\n;", "SELECT 1\n/* a */;"},
	{"/* a */ select 1", "/* a */ SELECT 1"},
	{"/* a */\nselect 1", "/* a */\nSELECT 1"},
	{"select a /* c */ from t", "SELECT a /* c */\nFROM t"},
	{"select a\n  -- c\nfrom t", "SELECT a\n-- c\nFROM t"},
	{"select a, -- c\nb from t", "SELECT a, -- c\nb\nFROM t"},
	{"select a\n/* c */\n, b", "SELECT a\n/* c */\n, b"},
	{"select 'a'\n   'b'", "SELECT 'a'\n'b'"},
	{"select 'a' 'b'", "SELECT 'a' 'b'"},
	{"select a ,b", "SELECT a, b"},
	{"select a<>1,b!=2,c<=3,d>=4,e<5,f>6", "SELECT a <> 1, b != 2, c <= 3, d >= 4, e < 5, f > 6"},
	{"select a+1, b - 2, c  *  d, count (*), lower(x)", "SELECT a+1, b - 2, c * d, count (*), lower(x)"},
	{"select x from t where a between 1 and 2 and b=3", "SELECT x\nFROM t\nWHERE a BETWEEN 1 AND 2\n  AND b = 3"},
	{"select x from t where (a or b) and c", "SELECT x\nFROM t\nWHERE (a OR b)\n  AND c"},
	{"select a and b from t", "SELECT a AND b\nFROM t"},
	{
		"select x from t where case when a then b or c end and d",
		"SELECT x\nFROM t\nWHERE CASE WHEN a THEN b OR c END\n  AND d",
	},
	{"select extract(year from x), trim(both from y)", "SELECT extract(year FROM x), trim(both FROM y)"},
	{"select 1 where a is distinct from b", "SELECT 1\nWHERE a IS DISTINCT FROM b"},
	{"select 1 where a is not distinct from b", "SELECT 1\nWHERE a IS NOT DISTINCT FROM b"},
	{"select distinct from_ from t", "SELECT DISTINCT from_\nFROM t"},
	{
		"select a, count(*) from t group by a having count(*)>1 and a>0 order by a desc limit 1 offset 2",
		"SELECT a, count(*)\nFROM t\nGROUP BY a\nHAVING count(*) > 1\n  AND a > 0\nORDER BY a DESC\nLIMIT 1\nOFFSET 2",
	},
	{
		"select 1 from a natural left outer join b cross join c join d using(id)",
		"SELECT 1\nFROM a\nNATURAL LEFT OUTER JOIN b\nCROSS JOIN c\nJOIN d USING(id)",
	},
	{"select left(a,1) from t", "SELECT LEFT(a, 1)\nFROM t"},
	{"select 1 intersect select 2 except select 3", "SELECT 1\nINTERSECT\nSELECT 2\nEXCEPT\nSELECT 3"},
	{
		"insert into t(a) values(1) on duplicate key update a=values(a)",
		"INSERT INTO t(a)\nVALUES(1) ON duplicate key UPDATE a = VALUES(a)",
	},
	{
		"insert into t(a) values(1) on conflict (a) do update set a=2 returning a",
		"INSERT INTO t(a)\nVALUES(1) ON conflict (a) do UPDATE\nSET a = 2\nRETURNING a",
	},
	{"insert into t default values", "INSERT INTO t DEFAULT VALUES"},
	{"insert into t set a=1", "INSERT INTO t\nSET a = 1"},
	{"insert t(a,b) values(1,2),(3,4)", "INSERT t(a, b)\nVALUES(1, 2), (3, 4)"},
	{"insert t set a=1,b=2", "INSERT t\nSET a = 1, b = 2"},
	{
		"update t join u on u.id=t.id and u.x=1 set t.a=1,t.b=x and y where t.c=3",
		"UPDATE t\nJOIN u ON u.id = t.id\n  AND u.x = 1\nSET t.a = 1, t.b = x AND y\nWHERE t.c = 3",
	},
	{
		"update t left join u using(id) set t.a=1,t.b=2 where t.c=3",
		"UPDATE t\nLEFT JOIN u USING(id)\nSET t.a = 1, t.b = 2\nWHERE t.c = 3",
	},
	// SET is a valid column name in Postgres: only the first one of an UPDATE is the clause
	{"select 1 from t join u on set=1", "SELECT 1\nFROM t\nJOIN u ON SET = 1"},
	{"update t set a=1 from u join v on set=1", "UPDATE t\nSET a = 1\nFROM u\nJOIN v ON SET = 1"},
	{
		"select exists(select 1 from b), 2",
		"SELECT EXISTS(\n  SELECT 1\n  FROM b\n), 2",
	},
	{
		"select 1 from (select 2 from (select 3) x) y",
		"SELECT 1\nFROM (\n  SELECT 2\n  FROM (\n    SELECT 3\n  ) x\n) y",
	},
	{"select t.from, :from, @set, x::text from t", "SELECT t.from, :from, @set, x::text\nFROM t"},
	{"select ſelect from t", "SELECT ſelect\nFROM t"},
	{"select a -from", "SELECT a -FROM"},
	{"create view v as\r\n\r\n  select *   from t ;", "CREATE view v AS\n\n  SELECT *   FROM t;"},
	{"drop table t -- c\n;", "DROP TABLE t -- c\n;"},
}

func TestFormat(t *testing.T) {
	t.Parallel()
	for _, tc := range exact {
		if got := format(t, tc.in, "postgres"); got != tc.want {
			t.Errorf("Format(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatListWidth(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 30), strings.Repeat("b", 39) // "SELECT a, b, cccc" is 80 wide
	on := "SELECT " + a + ", " + b
	if got := format(t, "select "+a+","+b, "sqlite"); got != on {
		t.Errorf("short list broken: %q", got)
	}
	exactly80 := "select " + a + "," + b + "b"
	for n := len(format(t, exactly80, "sqlite")); n < 80; n++ {
		exactly80 += "b"
	}
	if got := format(t, exactly80, "sqlite"); len(got) != 80 || strings.Contains(got, "\n") {
		t.Errorf("80 columns: %d %q", len(got), got)
	}
	want := "SELECT " + a + ",\n  " + exactly80[len("select ")+len(a)+1:] + "b"
	if got := format(t, exactly80+"b", "sqlite"); got != want {
		t.Errorf("81 columns:\n got %q\nwant %q", got, want)
	}
}

func TestFormatBreaksEveryKindOfList(t *testing.T) {
	t.Parallel()
	x, y := strings.Repeat("x", 45), strings.Repeat("y", 45)
	for _, tc := range []struct{ in, want string }{
		{
			"select 1 from t group by " + x + "," + y + " order by " + x + "," + y,
			"SELECT 1\nFROM t\nGROUP BY " + x + ",\n  " + y + "\nORDER BY " + x + ",\n  " + y,
		},
		{"update t set " + x + "=1," + y + "=2", "UPDATE t\nSET " + x + " = 1,\n  " + y + " = 2"},
		{
			"insert into t(" + x + "," + y + ") values(1),(2)",
			"INSERT INTO t(" + x + ",\n  " + y + ")\nVALUES(1), (2)",
		},
		{
			"insert t(" + x + "," + y + ") values(1),(2)",
			"INSERT t(" + x + ",\n  " + y + ")\nVALUES(1), (2)",
		},
		{
			"insert t values('" + x + "'),('" + y + "')",
			"INSERT t\nVALUES('" + x + "'),\n  ('" + y + "')",
		},
		{
			"update t join u on u.id=t.id set " + x + "=1," + y + "=2",
			"UPDATE t\nJOIN u ON u.id = t.id\nSET " + x + " = 1,\n  " + y + " = 2",
		},
		{
			"update t join u using(id) set " + x + "=1," + y + "=2",
			"UPDATE t\nJOIN u USING(id)\nSET " + x + " = 1,\n  " + y + " = 2",
		},
		// MySQL's insert() is a function: its arguments are no column list
		{"select insert(" + x + ",1,2," + y + "), 1", "SELECT INSERT(" + x + ", 1, 2, " + y + "),\n  1"},
		{
			"insert into t values('" + x + "'),('" + y + "')",
			"INSERT INTO t\nVALUES('" + x + "'),\n  ('" + y + "')",
		},
		{
			"with r(" + x + "," + y + ") as (select 1) select 2",
			// the '(' line is the indented one, so the subquery and its ')' follow it
			"WITH r(" + x + ",\n  " + y + ") AS (\n    SELECT 1\n  )\nSELECT 2",
		},
		{
			"select (select " + x + "," + y + "), 2",
			"SELECT (\n  SELECT " + x + ",\n    " + y + "\n), 2",
		},
		{"select f(" + x + "," + y + ")", "SELECT f(" + x + ", " + y + ")"},
	} {
		got := format(t, tc.in, "postgres")
		if got != tc.want {
			t.Errorf("Format(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
		if again := format(t, got, "postgres"); again != got {
			t.Errorf("not stable: %q then %q", got, again)
		}
	}
}

func TestFormatErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want error
	}{
		{"select 'abc from t", ErrString},
		{`select "abc`, ErrString},
		{"select 1 /* from t", ErrComment},
		{"select count(* from t", ErrParens},
		{"select 1)", ErrParens},
		{"select )(", ErrParens},
		{"select (1; select 2)", ErrParens},
		{"select (", ErrParens},
	} {
		got, err := Format(tc.in, "sqlite")
		if !errors.Is(err, tc.want) || got != tc.in {
			t.Errorf("Format(%q) = %q, %v; want the text and %v", tc.in, got, err, tc.want)
		}
	}
	for _, ok := range []string{"select ')'", "select 1 -- ("} {
		if _, err := Format(ok, "sqlite"); err != nil {
			t.Errorf("Format(%q): %v", ok, err)
		}
	}
}

var corpus = []string{
	"a- -1", "select a- -1", "select a - - 1, 1 / *", "select a::text, j->>'k', x@>y, a<=>b, a:=1, a&&b, a||b",
	"select 'a'\n'b'", "select 'a' -- c\n'b'", "select $$ from $$", `select E'\''`, "/*!40101 x */",
	"/*!40101 SET NAMES utf8 */;\nselect 1", "select :p, $1, ?, @v, @@w", "select\t*\r\nfrom\tt\r\nwhere a=?",
	"select 1 -- c\r\nfrom t -- d\r\n", "select a--1", "select a --1\n", "select 1 # c\nfrom t", "# c\nselect 1",
	"select a=-1, b=$1, c=:p, d=?, e=.5, f=$$x$$, g=E'x'", "select 1.e, 1e-5, x'AF', N'n'",
	"select `select`, `a b` from `from`", "select [a b] from [from]", `select "from", "a""b" from "t"`,
	"with recursive a(x) as (select 1 union all select x+1 from a where x<5), b as (select 2) select * from a, b",
	"insert into t(a,b) select a,b from u where not exists (select 1 from t)",
	"update t set a=(select max(b) from u where u.id=t.id) where a is null",
	"delete from t using u where t.id=u.id returning *", "select * from t where a in (1,2,3) for update",
	"select sum(a) over (partition by b order by c) from t", "select ((select 1))", "select ( /* a */ select 1 /* b */ )",
	"select ( -- a\nselect 1 -- b\n) x", "select a from t where x=1 /* y */ and /* z */ y=2", "select 1;;\n;select 2",
	"select 1 union /* c */ select 2", "select 1\n\n/* a */\n/* b */\n\nfrom t", "select a,\n-- c\nb", "select a, /* c */ b",
	"create table t (a int, -- c\n b int)", "alter table t drop column a", "explain select * from t", "pragma x",
	"select 1 -- from  here", "select 'from  x' from t", "select t.order from t", "select * from t where a between 1 and 2",
	"select u.id,u.name from users u join teams t on t.id=u.team_id where u.id>10 and t.name='and  b' order by u.name;select 1",
	// from the sqlparse tests
	`SELECT 'it''s; ok'; SELECT 2`, `SELECT E'a\';b'; SELECT 2`, "SELECT 1 /* a /* ; */ ; */ + 1",
	`SELECT $body$ x; $$y$$; $body$; SELECT $1`, "SELECT `a;``b` FROM t; # x\nSELECT [a;b], 5--3",
	"SELECT 'é;'; SELECT 'ü'\r\n", "/* a */ -- b\n SELECT 1",
}

// statements is the corpus of the property test: the cases above, the ones of the exact tables
// and the statements of the seed files.
func statements(t *testing.T) []string {
	t.Helper()
	out := append([]string(nil), corpus...)
	for _, tc := range exact {
		out = append(out, tc.in)
	}
	for _, d := range dialects {
		seed, err := os.ReadFile("../../testdata/seed/" + d + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(seed))
		for _, s := range sqlparse.Split(string(seed), d) {
			out = append(out, s.Text)
		}
	}
	return out
}

// words are the tokens of sql with the keywords in upper case.
func words(sql, dialect string) []string {
	var out []string
	for _, t := range sqlparse.Tokens(sql, dialect) {
		s := sql[t.Start:t.End]
		if t.Kind == sqlparse.TokenWord && reserved[upperASCII(s)] {
			s = upperASCII(s)
		}
		out = append(out, s)
	}
	return out
}

func TestFormatProperties(t *testing.T) {
	t.Parallel()
	all := statements(t)
	if len(all) < 60 {
		t.Fatalf("only %d statements", len(all))
	}
	for _, sql := range all {
		for _, d := range dialects {
			out, err := Format(sql, d)
			if err != nil {
				if out != sql {
					t.Errorf("%s %q: changed on %v", d, sql, err)
				}
				continue
			}
			if got, want := strings.Join(words(out, d), "\x00"), strings.Join(words(sql, d), "\x00"); got != want {
				t.Errorf("%s %q: tokens changed in %q", d, sql, out)
			}
			if again := format(t, out, d); again != out {
				t.Errorf("%s %q: not stable\n %q\n %q", d, sql, out, again)
			}
			checkLines(t, sql, out, d)
		}
	}
}

// checkLines requires a line break after every line comment and no space around the result.
func checkLines(t *testing.T, sql, out, dialect string) {
	t.Helper()
	for _, tok := range sqlparse.Tokens(out, dialect) {
		text := out[tok.Start:tok.End]
		if tok.Kind == sqlparse.TokenComment && !strings.HasPrefix(text, "/*") &&
			tok.End < len(out) && out[tok.End] != '\n' {
			t.Errorf("%s %q: no line break after %q in %q", dialect, sql, text, out)
		}
	}
	if strings.Trim(out, " \t\n") != out || strings.Contains(out, " \n") {
		t.Errorf("%s %q: stray spaces in %q", dialect, sql, out)
	}
}

func TestFormatLargeBuffer(t *testing.T) {
	t.Parallel()
	for name, sql := range map[string]string{
		"statements": strings.Repeat("select a, b from t where id = 1 and x = 'y';\n", 5000),
		"one":        "insert into t(a) values\n" + strings.Repeat("(1),\n", 5000) + "(2)",
	} {
		start := time.Now()
		format(t, sql, "postgres")
		if took := time.Since(start); took > 200*time.Millisecond {
			t.Errorf("%s: 5000 lines took %v", name, took)
		}
	}
}
