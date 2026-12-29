package sqlfmt

import "strings"

// reserved holds the words written in upper case: reserved words of clauses and operators only.
// A name people give to columns (name, status, date, type, key, value, count) or a function name
// never belongs here, because its case would change.
var reserved = wordSet(`
	ALL ALTER AND ANY AS ASC BETWEEN BY CASE CHECK CONSTRAINT CREATE CROSS DEFAULT DELETE DESC
	DISTINCT DROP ELSE END EXCEPT EXISTS FOR FOREIGN FROM FULL GROUP HAVING ILIKE IN INNER INSERT
	INTERSECT INTO IS JOIN LEFT LIKE LIMIT NATURAL NOT NULL OFFSET ON OR ORDER OUTER PRIMARY
	RECURSIVE REFERENCES RETURNING RIGHT SELECT SET TABLE THEN UNION UNIQUE UPDATE USING VALUES
	WHEN WHERE WITH`)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// upperASCII upper-cases the ASCII letters only: Unicode case mapping would turn a name such as
// "ſelect" into a keyword.
func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}
