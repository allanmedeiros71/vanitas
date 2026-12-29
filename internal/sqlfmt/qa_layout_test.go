package sqlfmt

import "testing"

// QA: clause breaks and keyword case for the clauses the spec lists, and the names it says are never keywords.
func TestFormatQAClauseLayout(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"select a from t order by a desc limit 5 offset 2", "SELECT a\nFROM t\nORDER BY a DESC\nLIMIT 5\nOFFSET 2"},
		{"select a from t group by a having count(*) > 1", "SELECT a\nFROM t\nGROUP BY a\nHAVING count(*) > 1"},
		{"select a from t left outer join u using (id)", "SELECT a\nFROM t\nLEFT OUTER JOIN u USING (id)"},
		{"select a from t cross join u", "SELECT a\nFROM t\nCROSS JOIN u"},
		{"select a from t natural left join u", "SELECT a\nFROM t\nNATURAL LEFT JOIN u"},
		{
			"select a from t where a is not null and b like 'x' or c in (1)",
			"SELECT a\nFROM t\nWHERE a IS NOT NULL\n  AND b LIKE 'x'\n  OR c IN (1)",
		},
		{
			"select name, status, date, type, key, value, count from t",
			"SELECT name, status, date, type, key, value, count\nFROM t",
		},
		{"select a- -1, a::text", "SELECT a- -1, a::text"},
		{
			"update t join u on u.id=t.id set a=1,b=2 where x=3",
			"UPDATE t\nJOIN u ON u.id = t.id\nSET a = 1, b = 2\nWHERE x = 3",
		},
		{
			"update t join u using (id) set a=1 where x=1",
			"UPDATE t\nJOIN u USING (id)\nSET a = 1\nWHERE x = 1",
		},
		{"insert into t values(1,2)", "INSERT INTO t\nVALUES(1, 2)"},
	} {
		if got := format(t, tc.in, "postgres"); got != tc.want {
			t.Errorf("Format(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}
