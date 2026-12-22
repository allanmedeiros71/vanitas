// Package sqlcomplete says what can be completed at a cursor in an SQL buffer: the context,
// the metadata still missing and the ordered suggestions. It reads tokens only, it does not
// parse SQL, and it does no I/O.
package sqlcomplete

import (
	"slices"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

// Ref names a table or view; Schema "" means it was not written.
type Ref struct{ Schema, Name string }

// TableRef is a table named by the statement. CTE marks a name of the leading WITH.
type TableRef struct {
	Ref
	Alias string
	CTE   bool
}

// Context describes the cursor position.
type Context struct {
	Start     int        // byte offset of the prefix in the buffer
	Prefix    string     // word before the cursor, "" right after a "."
	Qualifier []string   // unquoted parts before the ".", outermost first
	Tables    bool       // position after FROM, JOIN, UPDATE, INTO or a "," of a FROM list
	Refs      []TableRef // tables visible at the cursor, nearest first
	CTEs      []string

	// near is how many of Refs belong to the innermost parentheses that name a table;
	// 0 means all of them.
	near int
}

// At reads the context at offset, a byte offset between bytes. It reports false where nothing
// can be completed: inside a string, quoted name or comment, after a number, and when there is
// neither a prefix nor a "." right before the cursor.
func At(sql, dialect string, offset int) (Context, bool) {
	offset = max(0, min(offset, len(sql)))
	start, end := sqlparse.Segment(sql, dialect, offset)
	text := sql[start:end]
	cursor := offset - start

	s := statement{sql: text}
	k := -1 // the token that holds or ends right before the cursor
	for _, t := range sqlparse.Tokens(text, dialect) {
		// Comments are left out: the lookups below go by adjacent token. One right before the
		// cursor stops the completion.
		if t.Kind == sqlparse.TokenComment {
			if t.Start < cursor {
				k = -1
			}
			continue
		}
		if t.Start < cursor {
			k = len(s.toks)
		}
		s.toks = append(s.toks, t)
	}
	if k < 0 {
		return Context{}, false
	}

	c := Context{Start: offset}
	first := k // the first token of the name being completed
	switch t := s.toks[k]; {
	case t.Kind == sqlparse.TokenWord && cursor <= t.End:
		c.Start, c.Prefix = start+t.Start, text[t.Start:cursor]
	case s.punct(k, '.') && cursor == t.End:
		first = k + 1
	default:
		return Context{}, false
	}
	for s.punct(first-1, '.') {
		if !s.isName(first - 2) {
			return Context{}, false
		}
		c.Qualifier = append(c.Qualifier, s.name(first-2))
		first -= 2
	}
	slices.Reverse(c.Qualifier)

	s.analyse()
	c.Tables = first > 0 && s.intro[first-1]
	c.CTEs = s.ctes()
	c.Refs, c.near = s.refs(k, c.CTEs)
	return c, true
}

// statement is the cursor's segment as tokens, with its parentheses.
type statement struct {
	sql  string
	toks []sqlparse.Token

	group  []int  // the parentheses each token is directly in; 0 is the top level
	parent []int  // the parentheses around each group
	close  []int  // for a "(" token, the index of its ")" or len(toks)
	intro  []bool // the token is followed by a table name
}

func (s *statement) punct(i int, c byte) bool {
	return i >= 0 && i < len(s.toks) && s.toks[i].Kind == sqlparse.TokenPunct && s.sql[s.toks[i].Start] == c
}

// word is token i in lower case, "" when it is not a word.
func (s *statement) word(i int) string {
	if i < 0 || i >= len(s.toks) || s.toks[i].Kind != sqlparse.TokenWord {
		return ""
	}
	return strings.ToLower(s.sql[s.toks[i].Start:s.toks[i].End])
}

func (s *statement) isName(i int) bool {
	if i < 0 || i >= len(s.toks) {
		return false
	}
	k := s.toks[i].Kind
	return k == sqlparse.TokenWord || k == sqlparse.TokenQuotedIdent
}

// name is the identifier of token i without its quotes.
func (s *statement) name(i int) string {
	t := s.toks[i]
	text := s.sql[t.Start:t.End]
	if t.Kind != sqlparse.TokenQuotedIdent {
		return text
	}
	quote := text[:1]
	body := text[1:]
	if quote == "[" {
		return strings.TrimSuffix(body, "]")
	}
	if t.Terminated {
		body = body[:len(body)-1]
	}
	return strings.ReplaceAll(body, quote+quote, quote)
}

// analyse finds the parentheses and the tokens that introduce a table.
func (s *statement) analyse() {
	n := len(s.toks)
	s.group, s.close, s.intro = make([]int, n), make([]int, n), make([]bool, n)
	s.parent = []int{-1}
	query := []bool{true} // the group holds a SELECT or DELETE, so its FROM is a clause
	var open []int
	g := 0
	for i := range s.toks {
		if s.punct(i, ')') && len(open) > 0 {
			s.close[open[len(open)-1]] = i
			open = open[:len(open)-1]
			g = s.parent[g]
		}
		s.group[i] = g
		if w := s.word(i); w == "select" || w == "delete" {
			query[g] = true
		}
		if s.punct(i, '(') {
			s.close[i] = n
			open = append(open, i)
			s.parent = append(s.parent, g)
			query = append(query, false)
			g = len(s.parent) - 1
		}
	}

	clause := make([]string, len(s.parent)) // the last clause keyword of each group
	for i := range s.toks {
		g := s.group[i]
		switch w := s.word(i); {
		case w == "join":
			s.intro[i] = true
		case clauseWords[w] && s.isClause(i, query[g]):
			clause[g] = w
			s.intro[i] = w == "from" || w == "into" || w == "update"
		case s.punct(i, ','):
			s.intro[i] = clause[g] == "from"
		}
	}
}

// isClause tells a clause keyword from the same word used otherwise: extract(year FROM x),
// IS DISTINCT FROM, FOR UPDATE and ON DUPLICATE KEY UPDATE.
func (s *statement) isClause(i int, query bool) bool {
	prev := s.word(i - 1)
	switch s.word(i) {
	case "from":
		return query && prev != "distinct"
	case "update":
		return prev != "for" && prev != "key"
	}
	return true
}

// ctes are the names of the leading WITH.
func (s *statement) ctes() []string {
	if s.word(0) != "with" {
		return nil
	}
	i := 1
	if s.word(i) == "recursive" {
		i++
	}
	var out []string
	for s.isName(i) {
		name := s.name(i)
		i = s.skipParens(i + 1) // the column list
		if s.word(i) != "as" {
			break
		}
		out = append(out, name)
		i++
		for s.word(i) == "not" || s.word(i) == "materialized" {
			i++
		}
		i = s.skipParens(i)
		if !s.punct(i, ',') {
			break
		}
		i++
	}
	return out
}

// skipParens is the token after the parentheses that open at i, or i when none do.
func (s *statement) skipParens(i int) int {
	if s.punct(i, '(') {
		return s.close[i] + 1
	}
	return i
}

// refs are the tables of the cursor's parentheses and of those around them, nearest first,
// and how many belong to the first that names any. k is the cursor's token.
func (s *statement) refs(k int, ctes []string) (out []TableRef, near int) {
	byGroup := make([][]TableRef, len(s.parent))
	for i, intro := range s.intro {
		if !intro {
			continue
		}
		if r, ok := s.ref(i, k); ok {
			r.CTE = r.Schema == "" && containsFold(ctes, r.Name)
			byGroup[s.group[i]] = append(byGroup[s.group[i]], r)
		}
	}
	for g := s.group[k]; g >= 0; g = s.parent[g] {
		out = append(out, byGroup[g]...)
		if near == 0 {
			near = len(out)
		}
	}
	return out, near
}

// ref reads the table named after token i. The name under the cursor is still being typed, so
// it is not a table of the statement.
func (s *statement) ref(i, k int) (TableRef, bool) {
	first := i + 1
	if !s.isName(first) || clauseWords[s.word(first)] {
		return TableRef{}, false
	}
	var r TableRef
	r.Name = s.name(first)
	last := first
	for s.punct(last+1, '.') && s.isName(last+2) {
		last += 2
		r.Schema, r.Name = r.Name, s.name(last)
	}
	if k >= first && k <= last || s.punct(last+1, '.') {
		return TableRef{}, false
	}
	// A name followed by "(" is a function call, except for the column list of INSERT INTO.
	if s.punct(last+1, '(') && s.word(i) != "into" {
		return TableRef{}, false
	}
	alias := last + 1
	if s.word(alias) == "as" {
		alias++
	}
	if s.isName(alias) && !reservedWord(s.word(alias)) {
		r.Alias = s.name(alias)
	}
	return r, true
}

func containsFold(list []string, name string) bool {
	return slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, name) })
}
