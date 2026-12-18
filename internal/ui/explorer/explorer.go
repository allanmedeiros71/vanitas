// Package explorer is the schema explorer: a lazy tree of databases, schemas, object groups,
// objects and columns, loaded through a db.Introspector in tea.Cmds.
package explorer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

const (
	loadTimeout = 30 * time.Second
	tickEvery   = 100 * time.Millisecond
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// groupOrder is the order of the object groups of a schema and their plural names.
var groupOrder = []struct {
	kind db.ObjectKind
	name string
}{
	{db.ObjectTable, "tables"},
	{db.ObjectView, "views"},
	{db.ObjectFunction, "functions"},
	{db.ObjectProcedure, "procedures"},
	{db.ObjectSequence, "sequences"},
	{db.ObjectTrigger, "triggers"},
}

// Action ids of the explorer scope, as registered in internal/keymap.
const (
	actUp       = "up"
	actDown     = "down"
	actExpand   = "expand"
	actCollapse = "collapse"
	actOpen     = "open_node"
	actReload   = "reload"
	actFirst    = "first"
	actLast     = "last"
	actSelect   = "select"
	actInsert   = "insert"

	hintTableOrView = "select a table or view"
)

// Config is what the explorer needs from the app.
type Config struct {
	Intro     db.Introspector
	Driver    string // driver name of the session, copied into OpenMsg
	Connected string // ServerInfo.Database: the database expanded at start
	Styles    theme.Styles
	Registry  *keymap.Registry
	Gen       int // generation: messages of another generation are ignored
}

// LoadedMsg is the outcome of one load. Label names the node and Err is the error, if any.
type LoadedMsg struct {
	Gen   int
	Label string
	Err   error
	res   result
}

// TickMsg advances the spinner while a load is pending.
type TickMsg struct{ Gen int }

// OpenMsg asks the app to open a table or view.
type OpenMsg struct {
	Object db.Object
	Driver string
}

// SelectMsg asks the app to open a query tab selecting from a table or view.
type SelectMsg struct {
	Object db.Object
	Driver string
	Path   []string // the name below the database level, as the tree shows it (D-46)
}

// InsertMsg asks the app to insert the name of a table or view into the editor.
type InsertMsg SelectMsg

// HintMsg is a short message for the status bar.
type HintMsg struct{ Text string }

// Entry is a loaded object or column, as the quick search lists it.
type Entry struct {
	Name, Kind, Path string
	Object           db.Object
}

type nodeKind int

const (
	nkDatabase nodeKind = iota
	nkSchema
	nkGroup
	nkObject
	nkColumn
	nkEmpty
)

type node struct {
	kind     nodeKind
	key      string
	label    string // the name; for a group its plural and count
	typ      string // columns: the database type
	marks    string // columns: " PK", " FK" or both
	obj      db.Object
	database string // containers and objects: where they live
	schema   string
	skip     bool // database whose schema level is skipped
	parent   *node
	children []*node
	expanded bool
	opened   bool // expanded at least once: its children take part in the filter
	loaded   bool
	loading  bool
}

func (n *node) isTableLike() bool {
	return n.kind == nkObject && (n.obj.Kind == db.ObjectTable || n.obj.Kind == db.ObjectView)
}

func (n *node) expandable() bool {
	switch n.kind {
	case nkDatabase, nkSchema, nkGroup:
		return true
	}
	return n.isTableLike()
}

type reqKind int

const (
	reqDatabases reqKind = iota
	reqSchemas
	reqObjects
	reqColumns
)

type request struct {
	kind   reqKind
	n      *node
	expand bool
}

// result is the payload of a LoadedMsg.
type result struct {
	req     request
	names   []string
	objects []db.Object
	cols    []db.ColumnInfo
	pk      []string
	fks     []db.ForeignKey
}

// window is the scroll position, shared between copies of the model so View can keep the cursor
// visible without Update knowing the height.
type window struct{ top int }

// Model is the explorer component.
type Model struct {
	cfg         Config
	ctx         context.Context
	cancel      context.CancelFunc
	roots       []*node
	cursor      *node
	rootLoading bool
	pending     int
	ticking     bool
	frame       int
	prefix      string
	win         *window
	flt         filterState
	loads       int // loads started so far
}

// New builds the explorer; Init starts loading the databases.
func New(cfg Config) Model {
	if cfg.Registry == nil {
		cfg.Registry = keymap.Defaults()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return Model{
		cfg: cfg, ctx: ctx, cancel: cancel, win: &window{},
		rootLoading: true, pending: 1, ticking: true,
	}
}

// Init loads the databases.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadCmd(request{kind: reqDatabases}), m.tickCmd())
}

// Close cancels the running loads.
func (m Model) Close() {
	if m.cancel != nil {
		m.cancel()
	}
}

func (m Model) tickCmd() tea.Cmd {
	gen := m.cfg.Gen
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return TickMsg{Gen: gen} })
}

// job is a copy of what a load needs, so the command never reads the tree.
type job struct {
	req      request
	label    string
	database string
	schema   string
	ref      db.ObjectRef
	table    bool
}

func (m Model) loadCmd(req request) tea.Cmd {
	j := job{req: req, label: "databases"}
	if n := req.n; n != nil {
		j.label, j.database, j.schema = n.label, n.database, n.schema
		j.ref = db.ObjectRef{Database: n.obj.Database, Schema: n.obj.Schema, Name: n.obj.Name}
		j.table = n.obj.Kind == db.ObjectTable
		if n.kind == nkDatabase {
			j.database = n.label
		}
	}
	intro, ctx, gen := m.cfg.Intro, m.ctx, m.cfg.Gen
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, loadTimeout)
		defer cancel()
		res, err := fetch(ctx, intro, j)
		return LoadedMsg{Gen: gen, Label: j.label, Err: err, res: res}
	}
}

func fetch(ctx context.Context, in db.Introspector, j job) (result, error) {
	res := result{req: j.req}
	var err error
	switch j.req.kind {
	case reqDatabases:
		res.names, err = in.Databases(ctx)
	case reqSchemas:
		res.names, err = in.Schemas(ctx, j.database)
	case reqObjects:
		res.objects, err = in.Objects(ctx, j.database, j.schema)
	case reqColumns:
		res.cols, err = in.Columns(ctx, j.ref)
		if err == nil && j.table {
			if res.pk, err = in.PrimaryKey(ctx, j.ref); err == nil {
				res.fks, err = in.ForeignKeys(ctx, j.ref)
			}
		}
	}
	return res, err
}

// start marks the node as loading and returns the command; the spinner ticks only while a load is
// pending.
func (m Model) start(req request) (Model, tea.Cmd) {
	if req.n != nil {
		if req.n.loading {
			return m, nil
		}
		req.n.loading = true
	}
	m.pending++
	m.loads++
	cmd := m.loadCmd(req)
	if !m.ticking {
		m.ticking = true
		cmd = tea.Batch(cmd, m.tickCmd())
	}
	return m, cmd
}

// load starts the load that fills n's children.
func (m Model) load(n *node, expand bool) (Model, tea.Cmd) {
	switch n.kind {
	case nkDatabase:
		return m.start(request{kind: reqSchemas, n: n, expand: expand})
	case nkSchema:
		return m.start(request{kind: reqObjects, n: n, expand: expand})
	case nkObject:
		return m.start(request{kind: reqColumns, n: n, expand: expand})
	}
	return m, nil
}

// Update implements the component protocol.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case LoadedMsg:
		if msg.Gen != m.cfg.Gen {
			return m, nil
		}
		return m.onLoaded(msg)
	case TickMsg:
		if msg.Gen != m.cfg.Gen {
			return m, nil
		}
		if m.pending <= 0 {
			m.ticking = false
			return m, nil
		}
		m.frame = (m.frame + 1) % len(frames)
		return m, m.tickCmd()
	case tea.KeyPressMsg:
		return m.onKey(msg)
	}
	return m, nil
}

func (m Model) onLoaded(msg LoadedMsg) (Model, tea.Cmd) {
	m.pending = max(0, m.pending-1)
	req := msg.res.req
	if req.n != nil {
		req.n.loading = false
	} else {
		m.rootLoading = false
	}
	if msg.Err != nil {
		return m, nil
	}
	var cmd tea.Cmd
	switch req.kind {
	case reqDatabases:
		m, cmd = m.applyDatabases(msg.res.names)
	case reqSchemas:
		m, cmd = m.applySchemas(req, msg.res.names)
	case reqObjects:
		applyObjects(req, msg.res.objects)
	case reqColumns:
		applyColumns(req, msg.res)
	}
	m.refilter()
	m.fixCursor()
	return m, cmd
}

// merge returns fresh with the state (expansion, loaded children) of the nodes of old that have
// the same key.
func merge(parent *node, old, fresh []*node) []*node {
	out := make([]*node, 0, len(fresh))
	for _, f := range fresh {
		i := slices.IndexFunc(old, func(o *node) bool { return o.key == f.key })
		if i < 0 {
			f.parent = parent
			for _, c := range f.children {
				c.parent = f
			}
			out = append(out, f)
			continue
		}
		o := old[i]
		o.label, o.typ, o.marks, o.obj = f.label, f.typ, f.marks, f.obj
		if f.kind == nkGroup {
			o.children = merge(o, o.children, f.children)
		}
		out = append(out, o)
	}
	return out
}

func (m Model) applyDatabases(names []string) (Model, tea.Cmd) {
	fresh := make([]*node, len(names))
	for i, name := range names {
		fresh[i] = &node{kind: nkDatabase, key: "d:" + name, label: name, database: name}
	}
	m.roots = merge(nil, m.roots, fresh)
	if m.cursor == nil && len(m.roots) > 0 {
		m.cursor = m.roots[0]
	}
	for _, r := range m.roots {
		if r.label == m.cfg.Connected || len(m.roots) == 1 {
			return m.load(r, true)
		}
	}
	return m, nil
}

func (m Model) applySchemas(req request, names []string) (Model, tea.Cmd) {
	n := req.n
	if len(names) == 1 && names[0] == n.label {
		// the schema level is skipped: the database holds the groups itself
		n.skip, n.schema = true, names[0]
		return m.start(request{kind: reqObjects, n: n, expand: req.expand})
	}
	n.skip, n.schema = false, ""
	fresh := make([]*node, len(names))
	for i, name := range names {
		fresh[i] = &node{kind: nkSchema, key: "s:" + name, label: name, database: n.label, schema: name}
	}
	n.children = merge(n, n.children, fresh)
	if len(fresh) == 0 {
		n.children = []*node{emptyNode(n)}
	}
	n.loaded = true
	n.expanded = n.expanded || req.expand
	n.opened = n.opened || n.expanded
	return m, nil
}

func emptyNode(parent *node) *node {
	return &node{kind: nkEmpty, key: "empty", label: "(empty)", parent: parent}
}

func applyObjects(req request, objs []db.Object) {
	n := req.n
	var groups []*node
	for _, g := range groupOrder {
		var items []*node
		for _, o := range objs {
			if o.Kind != g.kind {
				continue
			}
			if o.Database == "" {
				o.Database = n.database
			}
			if o.Schema == "" {
				o.Schema = n.schema
			}
			items = append(items, &node{
				kind: nkObject, key: "o:" + string(o.Kind) + ":" + o.Name, label: o.Name, obj: o,
				database: n.database, schema: n.schema,
			})
		}
		if len(items) == 0 {
			continue
		}
		gn := &node{
			kind: nkGroup, key: "g:" + string(g.kind),
			label:    fmt.Sprintf("%s (%d)", g.name, len(items)),
			database: n.database, schema: n.schema, loaded: true, children: items,
		}
		groups = append(groups, gn)
	}
	if len(groups) == 0 {
		groups = []*node{emptyNode(n)}
	}
	n.children = merge(n, n.children, groups)
	n.loaded = true
	n.expanded = n.expanded || req.expand
	n.opened = n.opened || n.expanded
}

func applyColumns(req request, res result) {
	n := req.n
	inPK := func(c string) bool { return slices.Contains(res.pk, c) }
	inFK := func(c string) bool {
		return slices.ContainsFunc(res.fks, func(f db.ForeignKey) bool { return slices.Contains(f.Columns, c) })
	}
	fresh := make([]*node, len(res.cols))
	for i, c := range res.cols {
		marks := ""
		if inPK(c.Name) {
			marks += " PK"
		}
		if inFK(c.Name) {
			marks += " FK"
		}
		fresh[i] = &node{kind: nkColumn, key: "c:" + c.Name, label: c.Name, typ: c.DBType, marks: marks}
	}
	n.children = merge(n, n.children, fresh)
	n.loaded = true
	n.expanded = n.expanded || req.expand
	n.opened = n.opened || n.expanded
}

// row is a visible node with its depth.
type row struct {
	n     *node
	depth int
}

func (m Model) visible() []row {
	var out []row
	filtered := m.flt.active()
	var walk func(ns []*node, depth int)
	walk = func(ns []*node, depth int) {
		for _, n := range ns {
			if filtered && !m.flt.shown[n] {
				continue
			}
			out = append(out, row{n, depth})
			// a filter shows the matches whatever the expansion state
			if n.expanded || filtered {
				walk(n.children, depth+1)
			}
		}
	}
	walk(m.roots, 0)
	return out
}

// fixCursor puts the cursor on the nearest visible ancestor when its node is gone.
func (m *Model) fixCursor() {
	vis := m.visible()
	if len(vis) == 0 {
		m.cursor = nil
		return
	}
	for n := m.cursor; n != nil; n = n.parent {
		if slices.ContainsFunc(vis, func(r row) bool { return r.n == n }) {
			m.cursor = n
			return
		}
	}
	m.cursor = vis[0].n
}

// Captures reports whether the explorer takes k: an action key, or part of a key sequence.
func (m Model) Captures(k tea.KeyPressMsg) bool {
	if m.capturesFilter(k) {
		return true
	}
	if m.prefix != "" {
		return true
	}
	if m.cfg.Registry == nil {
		return false
	}
	s := k.String()
	if _, ok := m.cfg.Registry.Match(keymap.ScopeExplorer, s); ok {
		return true
	}
	return m.cfg.Registry.IsPrefix(keymap.ScopeExplorer, s)
}

func (m Model) onKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	reg, s := m.cfg.Registry, k.String()
	if reg == nil {
		return m, nil
	}
	if m.flt.filtering {
		return m.filterKey(k), nil
	}
	if m.flt.active() {
		if id, ok := reg.Match(keymap.ScopePrompt, s); ok && id == actCancel {
			return m.setFilter(nil), nil
		}
	}
	if m.prefix != "" {
		seq := m.prefix + " " + s
		m.prefix = ""
		if id, ok := reg.Match(keymap.ScopeExplorer, seq); ok {
			return m.act(id)
		}
	}
	if reg.IsPrefix(keymap.ScopeExplorer, s) {
		m.prefix = s
		return m, nil
	}
	if id, ok := reg.Match(keymap.ScopeExplorer, s); ok {
		return m.act(id)
	}
	return m, nil
}

func (m Model) act(id string) (Model, tea.Cmd) {
	if id == actFilter {
		m.flt.filtering = true
		return m, nil
	}
	vis := m.visible()
	if len(vis) == 0 {
		return m, nil
	}
	idx := slices.IndexFunc(vis, func(r row) bool { return r.n == m.cursor })
	if idx < 0 {
		idx = 0
		m.cursor = vis[0].n
	}
	n := m.cursor
	switch id {
	case actUp:
		m.cursor = vis[max(0, idx-1)].n
	case actDown:
		m.cursor = vis[min(len(vis)-1, idx+1)].n
	case actFirst:
		m.cursor = vis[0].n
	case actLast:
		m.cursor = vis[len(vis)-1].n
	case actExpand:
		return m.expand(n)
	case actCollapse:
		if n.expanded {
			n.expanded = false
		} else if n.parent != nil {
			m.cursor = n.parent
		}
	case actOpen:
		return m.enter(n)
	case actSelect, actInsert:
		return m.toEditor(n, id == actInsert)
	case actReload:
		return m.reload(n)
	}
	return m, nil
}

func (m Model) expand(n *node) (Model, tea.Cmd) {
	if !n.expandable() || n.expanded || n.loading {
		return m, nil
	}
	if n.loaded {
		n.expanded, n.opened = true, true
		m.refilter()
		return m, nil
	}
	return m.load(n, true)
}

func (m Model) enter(n *node) (Model, tea.Cmd) {
	if n.isTableLike() {
		msg := OpenMsg{Object: n.obj, Driver: m.cfg.Driver}
		return m, func() tea.Msg { return msg }
	}
	switch n.kind {
	case nkDatabase, nkSchema, nkGroup:
		if n.expanded {
			n.expanded = false
			return m, nil
		}
		return m.expand(n)
	}
	return m, nil
}

// toEditor emits the SelectMsg or InsertMsg of a table or view, else a hint.
func (m Model) toEditor(n *node, insert bool) (Model, tea.Cmd) {
	if !n.isTableLike() {
		return m, func() tea.Msg { return HintMsg{Text: hintTableOrView} }
	}
	msg := SelectMsg{Object: n.obj, Driver: m.cfg.Driver, Path: m.objectPath(n)}
	if insert {
		return m, func() tea.Msg { return InsertMsg(msg) }
	}
	return m, func() tea.Msg { return msg }
}

// objectPath is the name of an object below the database level as the tree shows it: schema and
// name, the name alone when the schema level is skipped, database and name for a MySQL database
// other than the connected one.
func (m Model) objectPath(n *node) []string {
	c := container(n)
	switch {
	case c != nil && c.kind == nkSchema:
		return []string{c.label, n.obj.Name}
	case c != nil && m.cfg.Driver == "mysql" && c.label != m.cfg.Connected:
		return []string{c.label, n.obj.Name}
	}
	return []string{n.obj.Name}
}

// Loads is the number of loads started so far.
func (m Model) Loads() int { return m.loads }

// Entries lists the objects and columns below every node expanded at least once; it never loads.
func (m Model) Entries() []Entry {
	var out []Entry
	var walk func(ns []*node)
	walk = func(ns []*node) {
		for _, n := range ns {
			switch n.kind {
			case nkObject:
				out = append(out, Entry{Name: n.obj.Name, Kind: string(n.obj.Kind), Path: m.entryPath(n), Object: n.obj})
			case nkColumn:
				out = append(out, Entry{Name: n.label, Kind: "column", Path: m.tableName(n.parent), Object: n.parent.obj})
			}
			walk(n.filterChildren())
		}
	}
	walk(m.roots)
	return out
}

// entryPath is the schema of an object when the schema level is shown, else its database.
func (m Model) entryPath(n *node) string {
	if c := container(n); c != nil {
		return c.label
	}
	return n.database
}

// tableName is schema.table when the schema level is shown, else the table.
func (m Model) tableName(n *node) string {
	if c := container(n); c != nil && c.kind == nkSchema {
		return c.label + "." + n.obj.Name
	}
	return n.obj.Name
}

// container is the node whose objects n belongs to: a schema, or a database without schemas.
func container(n *node) *node {
	for ; n != nil; n = n.parent {
		if n.kind == nkSchema || n.kind == nkDatabase {
			return n
		}
	}
	return nil
}

func (m Model) reload(n *node) (Model, tea.Cmd) {
	switch {
	case n.kind == nkDatabase:
		return m.load(n, false)
	case n.kind == nkColumn:
		return m.load(n.parent, false)
	case n.isTableLike():
		return m.load(n, false)
	}
	c := container(n)
	if c == nil {
		return m, nil
	}
	if c.kind == nkDatabase {
		return m.start(request{kind: reqObjects, n: c})
	}
	return m.load(c, false)
}

// View renders exactly height lines of at most width cells: only the visible window of the tree.
func (m Model) View(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	lines := make([]string, 0, height)
	if m.rootLoading {
		lines = append(lines, m.cfg.Styles.Muted.Render(ansi.Truncate(frames[m.frame]+" Loading databases…", width, "…")))
	} else {
		vis := m.visible()
		if m.flt.filtering || m.flt.active() {
			lines = append(lines, m.filterLine(width))
			if len(vis) == 0 {
				lines = append(lines, m.cfg.Styles.Muted.Render(ansi.Truncate("No matching objects", width, "…")))
			}
		}
		room := height - len(lines)
		cur := slices.IndexFunc(vis, func(r row) bool { return r.n == m.cursor })
		top := m.scroll(cur, room, len(vis))
		for i := top; i < len(vis) && len(lines) < height; i++ {
			lines = append(lines, m.line(vis[i], i == cur, width))
		}
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// scroll keeps the cursor line inside the window and returns the first visible line.
func (m Model) scroll(cur, height, total int) int {
	if m.win == nil {
		return 0
	}
	top := m.win.top
	if cur >= 0 {
		top = min(top, cur)
		top = max(top, cur-height+1)
	}
	top = max(0, min(top, total-1))
	m.win.top = top
	return top
}

func (m Model) line(r row, cursor bool, width int) string {
	n, st := r.n, m.cfg.Styles
	marker := " "
	if cursor {
		marker = "›"
	}
	arrow := "  "
	if n.expandable() {
		arrow = "▸ "
		if n.expanded {
			arrow = "▾ "
		}
	}
	label := safe.Text(n.label)
	var pos []int
	if n.kind != nkEmpty {
		pos = matchPositions(label, m.flt.text)
	}
	prefix := marker + strings.Repeat("  ", r.depth) + arrow
	suffix := ""
	if n.kind == nkColumn {
		suffix = "  " + safe.Text(n.typ)
	}
	if n.loading {
		suffix += " " + frames[m.frame]
	}
	if cursor {
		sel := st.Selected
		if len(pos) == 0 {
			text := ansi.Truncate(prefix+label+suffix+n.marks, width, "…")
			return sel.Render(text + strings.Repeat(" ", max(0, width-lipgloss.Width(text))))
		}
		styled := sel.Render(prefix) + highlight(label, pos, sel, sel.Inherit(st.Accent)) + sel.Render(suffix+n.marks)
		text := ansi.Truncate(styled, width, "…")
		return text + sel.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(text))))
	}
	plain := prefix + label + suffix
	head := prefix + highlight(label, pos, lipgloss.NewStyle(), st.Accent) + suffix
	if n.kind == nkEmpty {
		return st.Muted.Render(ansi.Truncate(plain, width, "…"))
	}
	if t := ansi.Truncate(head, width, "…"); lipgloss.Width(plain) > width || n.marks == "" {
		return t
	}
	return head + st.Muted.Render(ansi.Truncate(n.marks, width-lipgloss.Width(plain), "…"))
}
