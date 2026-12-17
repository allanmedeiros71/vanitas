package sqlparse

import "strings"

// reserved are the words that cannot be used as a bare identifier in at least one dialect.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`all and any as asc between by case check collate column
		constraint create cross current_date current_time current_timestamp current_user default
		delete desc distinct drop else end except exists false fetch for foreign from full grant
		group having in index inner insert intersect into is join key left like limit natural not
		null offset on or order outer primary references right select session_user set some table
		then to true union unique update user using values when where window with`) {
		reserved[w] = true
	}
}

// NeedsQuote reports whether name must be quoted to be used as an identifier in dialect.
// The caller quotes with dialect.QuoteIdent, which doubles the quote character.
func NeedsQuote(name, dialect string) bool {
	if name == "" {
		return true
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return true
		}
		if dialect == "postgres" && c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return reserved[strings.ToLower(name)]
}
