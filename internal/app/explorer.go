package app

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/completion"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

// Action ids of the explorer scope used by its footer.
const (
	actOpenNode = "open_node"
	actSelect   = "select"
	actInsert   = "insert"
	actFilter   = "filter"
	actReload   = "reload"
)

// startExplorer replaces the explorer by a new one for the connection just opened.
func (m Model) startExplorer(c db.Conn, info db.ServerInfo, t conn.Target) (Model, tea.Cmd) {
	m.explorer.Close()
	m.explorerGen++
	m.explorer = explorer.New(explorer.Config{
		Intro:     c.Introspector(),
		Driver:    t.Conn.Driver,
		Connected: info.Database,
		Styles:    m.st,
		Registry:  m.registry(),
		Gen:       m.explorerGen,
	})
	m.completion = completionState{src: completion.NewSource(completion.Config{
		Ctx:   m.explorer.Context(),
		Intro: c.Introspector(),
		Gen:   m.explorerGen,
	})}
	return m, m.explorer.Init()
}

// resetExplorer drops the explorer; its late messages carry an old generation and are ignored.
func (m Model) resetExplorer() Model {
	m.explorer.Close()
	m.explorer = explorer.Model{}
	m.completion = completionState{}
	m.explorerGen++
	return m
}

// onExplorerMsg routes the explorer's own messages; a failed load shows in the status bar.
func (m Model) onExplorerMsg(msg tea.Msg) (Model, tea.Cmd) {
	if next, cmd, ok := m.onQuickSearchMsg(msg); ok {
		return next, cmd
	}
	var gen int
	switch msg := msg.(type) {
	case explorer.LoadedMsg:
		gen = msg.Gen
	case explorer.TickMsg:
		gen = msg.Gen
	case completion.LoadedMsg:
		gen = msg.Gen
	default:
		return m, nil
	}
	if m.session.conn == nil || gen != m.explorerGen {
		return m, nil
	}
	m.routeCompletion(msg)
	var cmd tea.Cmd
	m.explorer, cmd = m.explorer.Update(msg)
	if l, ok := msg.(explorer.LoadedMsg); ok && l.Err != nil {
		m.status, m.statusKind = fmt.Sprintf("could not load %s: %v", l.Label, l.Err), statusError
	}
	return m, cmd
}

// explorerView is the body of the explorer panel.
func (m Model) explorerView(w, h int) string {
	if m.session.conn == nil {
		return m.st.Muted.Render("No connection")
	}
	return m.explorer.View(w, h)
}

// explorerFooter lists the explorer keys from the registry, each with its shortest key.
func (m Model) explorerFooter() []key.Binding {
	reg := m.registry()
	find := func(scope keymap.Scope, id string) (keys, desc string) {
		for _, a := range reg.Actions(scope) {
			if a.ID != id || len(a.Keys) == 0 {
				continue
			}
			best := a.Keys[0]
			for _, k := range a.Keys {
				if len(k) < len(best) {
					best = k
				}
			}
			return keymap.DisplayKey(best), a.Desc
		}
		return "", ""
	}
	var out []key.Binding
	add := func(k, d string) {
		if k != "" {
			out = append(out, key.NewBinding(key.WithHelp(k, d)))
		}
	}
	add(find(keymap.ScopeExplorer, actOpenNode))
	add(find(keymap.ScopeExplorer, actSelect))
	add(find(keymap.ScopeExplorer, actInsert))
	add(find(keymap.ScopeExplorer, actFilter))
	add(find(keymap.ScopeExplorer, actReload))
	add(find(keymap.ScopeGlobal, actLeader))
	add(find(keymap.ScopeGlobal, actHelp))
	return out
}
