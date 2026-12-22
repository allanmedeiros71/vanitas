package sqlcomplete

import (
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

// The keywords suggested: those common to the dialects, then the ones of each.
const commonKeywords = `add all alter analyze and any as asc begin between by case cast check column
	commit constraint create cross default delete desc distinct drop else end except exists explain
	false foreign from full group having in index inner insert intersect into is join key left like
	limit natural not null offset on or order outer over partition primary recursive references right
	rollback select set table then true union unique update using values view when where window with`

var dialectKeywords = map[string]string{
	"postgres": `conflict do fetch ilike lateral materialized nothing only returning similar truncate`,
	"mysql":    `auto_increment describe duplicate ignore regexp rlike show straight_join truncate use`,
	"sqlite":   `attach autoincrement conflict detach do glob nothing pragma returning vacuum`,
}

// The functions suggested: those common to the dialects, then the ones of each.
const commonFunctions = `abs avg coalesce count length lower max min nullif replace round sum trim upper`

var dialectFunctions = map[string]string{
	"postgres": `array_agg date_trunc generate_series jsonb_build_object now string_agg to_char`,
	"mysql":    `concat date_format group_concat ifnull json_extract now`,
	"sqlite":   `group_concat ifnull json_extract julianday printf strftime`,
}

// clauseWords are the keywords that start a clause; JOIN belongs to the FROM clause.
var clauseWords = wordSet(`except from group having intersect into limit offset on order returning
	select set union update using values where window`)

// notAliases can follow a table but are not in sqlparse's reserved words.
var notAliases = wordSet(`for force ignore lateral offset partition returning straight_join
	tablesample use`)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// reservedWord reports whether the lower-case word w cannot be a table alias.
func reservedWord(w string) bool {
	// NeedsQuote also refuses names that are not plain ASCII, which are fine as typed.
	plain := !strings.ContainsFunc(w, func(r rune) bool { return r == '$' || r >= 0x80 })
	return notAliases[w] || w != "" && plain && sqlparse.NeedsQuote(w, "sqlite")
}
