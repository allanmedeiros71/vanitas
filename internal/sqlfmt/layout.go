package sqlfmt

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

// maxWidth is the number of columns a line with a list may take before the list is broken.
const maxWidth = 80

// The clauses the layout tells apart, named after their keyword.
const (
	clauseWith   = "WITH"
	clauseInsert = "INSERT"
	clauseInto   = "INTO"
	clauseUpdate = "UPDATE"
	clauseJoin   = "JOIN"
	clauseOn     = "ON"
	clauseSetOp  = "UNION"
)

// breakKind is a line break the syntax asks for before a token.
type breakKind int

const (
	noBreak     breakKind = iota
	breakClause           // a clause, at the indentation of its query
	breakBool             // AND / OR, one step in
	breakOpen             // the first token of a subquery
	breakClose            // the ')' of a subquery, back where its '(' line starts
)

// mark is what the analysis says about a token. It holds no column: the indentation depends on
// which lists are broken and is known only while writing.
type mark struct {
	brk    breakKind
	query  int  // the query the token belongs to (0 is the statement)
	opens  int  // the query a '(' opens, 0 for none
	comma  int  // the list a ',' belongs to, 0 for none
	item   int  // the list whose next item starts here, 0 for none
	spaced bool // next to a comparison operator
	joined bool // a string on a new line after a string: Postgres joins them only so
}

// frame is an open parenthesis, or the statement itself.
type frame struct {
	isQuery        bool
	query          int
	clause         string
	list           int  // the list a ',' belongs to here, 0 for none
	updating       bool // in the tables of an UPDATE, joins included: its SET is still to come
	between, cases int
}

// inserting reports whether the target of an INSERT is being read. MySQL allows it without INTO.
func (f *frame) inserting() bool { return f.clause == clauseInsert || f.clause == clauseInto }

// layout writes the tokens of one statement. Only the data statements get new lines; any other
// one keeps its own.
func layout(toks []token) string {
	first := slices.IndexFunc(toks, func(t token) bool { return !t.comment() })
	if first >= 0 {
		switch toks[first].kw {
		case "SELECT", clauseWith, clauseInsert, clauseUpdate, "DELETE":
			return reflow(toks)
		}
	}
	return keepLines(toks)
}

// keepLines writes toks with their own whitespace, without spaces at the end of lines.
func keepLines(toks []token) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 {
			if n := strings.Count(t.gap, "\n"); n > 0 {
				b.WriteString(strings.Repeat("\n", n))
				b.WriteString(t.gap[strings.LastIndexByte(t.gap, '\n')+1:])
			} else {
				b.WriteString(t.gap)
			}
		}
		b.WriteString(t.out())
	}
	return b.String()
}

// reflow lays a data statement out. It starts with every list on one line and breaks the ones
// whose line is too long until none is left to break.
func reflow(toks []token) string {
	a := analyze(toks)
	r := renderer{toks: toks, marks: a.marks, broken: make([]bool, a.lists+1), base: make([]int, a.queries+1)}
	for {
		text, lines := r.render()
		if !r.breakLong(text, lines) {
			return text
		}
	}
}

type analyzer struct {
	toks           []token
	marks          []mark
	stack          []*frame
	lists, queries int
	prev, prev2    int // the last two tokens that are not comments, -1 for none
}

func analyze(toks []token) *analyzer {
	a := &analyzer{
		toks: toks, marks: make([]mark, len(toks)),
		stack: []*frame{{isQuery: true}}, prev: -1, prev2: -1,
	}
	pending, newline := 0, false
	for i, t := range toks {
		a.marks[i].query = a.top().query
		newline = newline || t.newline()
		if t.comment() {
			continue
		}
		a.marks[i].item, pending = pending, 0
		a.marks[i].joined = newline && a.prev >= 0 &&
			t.kind == sqlparse.TokenString && toks[a.prev].kind == sqlparse.TokenString
		switch {
		case t.is("("):
			a.open(i)
		case t.is(")"):
			a.closeParen(i)
		case t.is(","):
			pending = a.top().list
			a.marks[i].comma = pending
		case t.kw != "" && a.top().isQuery:
			a.keyword(i)
		}
		a.prev, a.prev2, newline = i, a.prev, false
	}
	a.comparisons()
	return a
}

func (a *analyzer) top() *frame { return a.stack[len(a.stack)-1] }

// next is the index of the first token after i that is not a comment, -1 for none.
func (a *analyzer) next(i int) int {
	for j := i + 1; j < len(a.toks); j++ {
		if !a.toks[j].comment() {
			return j
		}
	}
	return -1
}

// kwAt is the keyword of the token at i, "" for none.
func (a *analyzer) kwAt(i int) string {
	if i < 0 {
		return ""
	}
	return a.toks[i].kw
}

func (a *analyzer) newList() int {
	a.lists++
	return a.lists
}

// open handles a '(': a subquery, a column list or any other parenthesis.
func (a *analyzer) open(i int) {
	if j := a.next(i); j >= 0 && (a.toks[j].kw == "SELECT" || a.toks[j].kw == clauseWith) {
		a.queries++
		a.marks[i].opens = a.queries
		a.marks[j].brk = breakOpen
		a.stack = append(a.stack, &frame{isQuery: true, query: a.queries})
		return
	}
	f := &frame{query: a.top().query}
	if a.columnList() {
		f.list = a.newList()
	}
	a.stack = append(a.stack, f)
}

// columnList reports whether a '(' here holds a list of column names.
func (a *analyzer) columnList() bool {
	f, kw := a.top(), a.kwAt(a.prev)
	return f.isQuery && (f.inserting() || kw == "USING" || f.clause == clauseWith && kw != "AS")
}

func (a *analyzer) closeParen(i int) {
	if len(a.stack) == 1 {
		return
	}
	if a.top().isQuery {
		a.marks[i].brk = breakClose
	}
	a.stack = a.stack[:len(a.stack)-1]
}

// keyword handles a keyword at the level of a query.
func (a *analyzer) keyword(i int) {
	f, kw := a.top(), a.toks[i].kw
	switch kw {
	case "CASE":
		f.cases++
	case "END":
		f.cases = max(0, f.cases-1)
	}
	if f.cases > 0 {
		return // no clause starts inside a CASE
	}
	switch kw {
	case "BETWEEN":
		f.between++
	case "AND", "OR":
		a.boolean(i)
	case "SELECT", clauseInsert, clauseUpdate, "DELETE":
		a.verb(i)
	default:
		a.clause(i)
	}
}

func (a *analyzer) boolean(i int) {
	f := a.top()
	if a.toks[i].kw == "AND" && f.between > 0 {
		f.between--
		return
	}
	if f.clause == "WHERE" || f.clause == "HAVING" || f.clause == clauseOn {
		a.marks[i].brk = breakBool
	}
}

// enter starts a clause on a new line when brk is set.
func (a *analyzer) enter(i int, clause string, brk bool, list int) {
	if brk {
		a.marks[i].brk = breakClause
	}
	f := a.top()
	f.clause, f.list = clause, list
}

// verb handles the word a statement or a part of it starts with.
func (a *analyzer) verb(i int) {
	f, kw := a.top(), a.toks[i].kw
	if j := a.next(i); kw == clauseInsert && j >= 0 && a.toks[j].is("(") {
		return // MySQL's insert() function
	}
	f.updating = kw == clauseUpdate
	mainOfWith := f.clause == clauseWith && a.prev >= 0 && a.toks[a.prev].is(")")
	brk := mainOfWith || kw == "SELECT" && f.clause == clauseSetOp
	list := 0
	if kw == "SELECT" {
		list = a.newList()
	}
	a.enter(i, kw, brk, list)
}

// clause handles the words that start, or may start, a clause.
func (a *analyzer) clause(i int) {
	f, kw := a.top(), a.toks[i].kw
	switch kw {
	case "WHERE", "HAVING", "LIMIT", "OFFSET", "RETURNING":
		a.enter(i, kw, true, 0)
	case "UNION", "INTERSECT", "EXCEPT":
		a.enter(i, clauseSetOp, true, 0)
	case "GROUP", "ORDER":
		if a.kwAt(a.next(i)) == "BY" {
			a.enter(i, kw, true, a.newList())
		}
	case "VALUES":
		if f.inserting() && a.kwAt(a.prev) != "DEFAULT" {
			a.enter(i, kw, true, a.newList())
		}
	case "SET":
		if f.updating || f.inserting() {
			f.updating = false
			a.enter(i, kw, true, a.newList())
		}
	case "FROM":
		a.from(i)
	default:
		a.other(i)
	}
}

func (a *analyzer) from(i int) {
	before := a.kwAt(a.prev2)
	if a.kwAt(a.prev) == "DISTINCT" && (before == "IS" || before == "NOT") {
		return
	}
	a.enter(i, "FROM", a.kwAt(a.prev) != "DELETE", 0)
}

// other handles joins and the words that only change which clause this is.
func (a *analyzer) other(i int) {
	f, kw := a.top(), a.toks[i].kw
	if a.joinStart(i) {
		a.marks[i].brk = breakClause
	}
	switch {
	case kw == clauseJoin:
		a.enter(i, clauseJoin, false, 0)
	case kw == clauseOn && f.clause == clauseJoin:
		a.enter(i, clauseOn, false, 0)
	case kw == clauseInto:
		a.enter(i, clauseInto, false, 0)
	case kw == clauseWith && f.clause == "":
		a.enter(i, clauseWith, false, 0)
	}
}

func joinModifier(kw string) bool {
	switch kw {
	case "NATURAL", "INNER", "LEFT", "RIGHT", "FULL", "OUTER", "CROSS":
		return true
	}
	return false
}

// joinStart reports whether i is the first word of a JOIN and its modifiers.
func (a *analyzer) joinStart(i int) bool {
	if joinModifier(a.kwAt(a.prev)) {
		return false
	}
	for i >= 0 && joinModifier(a.toks[i].kw) {
		i = a.next(i)
	}
	return a.kwAt(i) == clauseJoin
}

// comparisons marks both sides of every comparison operator. An operator is the whole run of
// adjacent operator bytes, so "->>" or "<=>" are never taken apart.
func (a *analyzer) comparisons() {
	for i := 0; i < len(a.toks); {
		j, op := i, ""
		for j < len(a.toks) && operatorByte(a.toks[j]) && (j == i || a.toks[j].gap == "") {
			op += a.toks[j].text
			j++
		}
		switch op {
		case "=", "<>", "!=", "<", ">", "<=", ">=":
			a.marks[i].spaced = true
			if j < len(a.toks) {
				a.marks[j].spaced = true
			}
		}
		i = max(j, i+1)
	}
}

func operatorByte(t token) bool {
	return t.kind == sqlparse.TokenPunct && strings.Contains("=<>!+-*/%|&^~#@:?", t.text)
}

type renderer struct {
	toks   []token
	marks  []mark
	broken []bool // by list
	base   []int  // indentation by query, set when its '(' is written
}

// render returns the text and the line each token starts on.
func (r *renderer) render() (string, []int) {
	var b strings.Builder
	lines := make([]int, len(r.toks))
	line, indent := 0, 0
	for i, t := range r.toks {
		if i > 0 {
			if n, ok := r.lineBreak(i, indent); ok {
				indent = n
				line++
				b.WriteByte('\n')
				b.WriteString(strings.Repeat(" ", indent))
			} else {
				b.WriteString(r.space(i))
			}
		}
		if q := r.marks[i].opens; q > 0 {
			r.base[q] = indent + 2
		}
		lines[i] = line
		b.WriteString(t.out())
		line += strings.Count(t.text, "\n")
	}
	return b.String(), lines
}

// forced is the indentation of the line the syntax or a broken list asks for before token i.
func (r *renderer) forced(i int) (int, bool) {
	m := r.marks[i]
	base := r.base[m.query]
	switch {
	case m.brk == breakClause || m.brk == breakOpen:
		return base, true
	case m.brk == breakBool || r.broken[m.item]:
		return base + 2, true
	case m.brk == breakClose:
		return base - 2, true
	}
	return 0, false
}

// lineBreak reports whether token i starts a line, and its indentation; current is the one of
// the line being written.
func (r *renderer) lineBreak(i, current int) (int, bool) {
	// MySQL reads "--" as a comment only before whitespace: an adjacent one must stay so
	dash := r.toks[i].gap == "" && r.toks[i-1].is("-")
	if n, ok := r.forced(i); ok && !dash {
		return n, true
	}
	must := r.toks[i-1].lineComment() || r.alone(i) || r.alone(i-1) || r.marks[i].joined
	if !must {
		return 0, false
	}
	// a comment takes the indentation of the line that follows it
	j := i
	for j < len(r.toks)-1 && r.toks[j].comment() {
		j++
	}
	if n, ok := r.forced(j); ok {
		return n, true
	}
	return current, true
}

// alone reports whether token i is a comment that was by itself on its line.
func (r *renderer) alone(i int) bool {
	t := r.toks[i]
	return t.comment() && (i == 0 || t.newline()) && (i == len(r.toks)-1 || r.toks[i+1].newline())
}

// space is what separates token i from the one before it on the same line.
func (r *renderer) space(i int) string {
	t, prev := r.toks[i], r.toks[i-1]
	switch {
	case t.is(","):
		return ""
	case prev.is(",") || r.marks[i].spaced:
		return " "
	case t.gap == "":
		return ""
	}
	return " "
}

// breakLong breaks the lists that have a comma or the start of an item on a line wider than
// maxWidth, and reports whether it broke any.
func (r *renderer) breakLong(text string, lines []int) bool {
	rows := strings.Split(text, "\n")
	changed := false
	for i, m := range r.marks {
		for _, list := range [2]int{m.comma, m.item} {
			if list > 0 && !r.broken[list] && utf8.RuneCountInString(rows[lines[i]]) > maxWidth {
				r.broken[list], changed = true, true
			}
		}
	}
	return changed
}
