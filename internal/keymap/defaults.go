package keymap

// Known scopes, in declaration order. Every scope is known even when it has no actions yet, so
// an override for it reports an unknown action rather than an unknown scope.
const (
	ScopeGlobal       Scope = "global"
	ScopeExplorer     Scope = "explorer"
	ScopeEditorNormal Scope = "editor.normal"
	ScopeEditorInsert Scope = "editor.insert"
	ScopeGrid         Scope = "grid"
	ScopeTable        Scope = "table"
	ScopeTabs         Scope = "tabs"
	ScopeConnPicker   Scope = "connpicker"
	ScopeConnForm     Scope = "connform"
	ScopeHelp         Scope = "help"
	ScopeLeader       Scope = "leader"
	ScopePrompt       Scope = "prompt"
	ScopeConfirm      Scope = "confirm"
)

// knownScopes lists every scope in declaration order.
var knownScopes = []Scope{
	ScopeGlobal, ScopeExplorer, ScopeEditorNormal, ScopeEditorInsert,
	ScopeGrid, ScopeTable, ScopeTabs, ScopeConnPicker, ScopeConnForm, ScopeHelp, ScopeLeader, ScopePrompt, ScopeConfirm,
}

// defaultActions is the phase 1 keymap; its order is the listing order everywhere.
func defaultActions() []Action {
	return []Action{
		{Scope: ScopeGlobal, ID: "focus_explorer", Keys: []string{"alt+1"}, Desc: "explorer", Footer: true},
		{Scope: ScopeGlobal, ID: "focus_editor", Keys: []string{"alt+2"}, Desc: "editor", Footer: true},
		{Scope: ScopeGlobal, ID: "focus_grid", Keys: []string{"alt+3"}, Desc: "results", Footer: true},
		{Scope: ScopeGlobal, ID: "next_panel", Keys: []string{"tab"}, Desc: "next panel"},
		{Scope: ScopeGlobal, ID: "prev_panel", Keys: []string{"shift+tab"}, Desc: "prev panel"},
		{Scope: ScopeGlobal, ID: "help", Keys: []string{"?"}, Desc: "help", Footer: true},
		{Scope: ScopeGlobal, ID: "leader", Keys: []string{"space"}, Desc: "menu", Footer: true},
		{Scope: ScopeGlobal, ID: "quit", Keys: []string{"ctrl+q"}, Desc: "quit", Footer: true},
		{Scope: ScopeExplorer, ID: "up", Keys: []string{"up", "k"}, Desc: "up"},
		{Scope: ScopeExplorer, ID: "down", Keys: []string{"down", "j"}, Desc: "down"},
		{Scope: ScopeExplorer, ID: "expand", Keys: []string{"right", "l"}, Desc: "expand"},
		{Scope: ScopeExplorer, ID: "collapse", Keys: []string{"left", "h"}, Desc: "collapse"},
		{Scope: ScopeExplorer, ID: "open_node", Keys: []string{"enter"}, Desc: "open"},
		{Scope: ScopeExplorer, ID: "filter", Keys: []string{"/"}, Desc: "filter"},
		{Scope: ScopeExplorer, ID: "reload", Keys: []string{"R"}, Desc: "reload"},
		{Scope: ScopeExplorer, ID: "first", Keys: []string{"g g"}, Desc: "first line"},
		{Scope: ScopeExplorer, ID: "last", Keys: []string{"G"}, Desc: "last line"},
		{Scope: ScopeGrid, ID: "left", Keys: []string{"left", "h"}, Desc: "left"},
		{Scope: ScopeGrid, ID: "down", Keys: []string{"down", "j"}, Desc: "down"},
		{Scope: ScopeGrid, ID: "up", Keys: []string{"up", "k"}, Desc: "up"},
		{Scope: ScopeGrid, ID: "right", Keys: []string{"right", "l"}, Desc: "right"},
		{Scope: ScopeGrid, ID: "next_column", Keys: []string{"w"}, Desc: "next column"},
		{Scope: ScopeGrid, ID: "prev_column", Keys: []string{"b"}, Desc: "prev column"},
		{Scope: ScopeGrid, ID: "first_column", Keys: []string{"0"}, Desc: "first column"},
		{Scope: ScopeGrid, ID: "last_column", Keys: []string{"$"}, Desc: "last column"},
		{Scope: ScopeGrid, ID: "first_row", Keys: []string{"g g"}, Desc: "first row"},
		{Scope: ScopeGrid, ID: "last_row", Keys: []string{"G"}, Desc: "last row"},
		{Scope: ScopeGrid, ID: "half_page_down", Keys: []string{"ctrl+d"}, Desc: "half page down"},
		{Scope: ScopeGrid, ID: "half_page_up", Keys: []string{"ctrl+u"}, Desc: "half page up"},
		{Scope: ScopeGrid, ID: "cell_view", Keys: []string{"v", "enter"}, Desc: "view"},
		{Scope: ScopeGrid, ID: "copy", Keys: []string{"y"}, Desc: "copy"},
		{Scope: ScopeGrid, ID: "find", Keys: []string{"ctrl+f"}, Desc: "find"},
		{Scope: ScopeGrid, ID: "wider", Keys: []string{"+"}, Desc: "wider column"},
		{Scope: ScopeGrid, ID: "narrower", Keys: []string{"-"}, Desc: "narrower column"},
		{Scope: ScopeGrid, ID: "sort_asc", Keys: []string{"K"}, Desc: "sort asc"},
		{Scope: ScopeGrid, ID: "sort_desc", Keys: []string{"J"}, Desc: "sort desc"},
		{Scope: ScopeTable, ID: "records", Keys: []string{"1"}, Desc: "records"},
		{Scope: ScopeTable, ID: "columns", Keys: []string{"2"}, Desc: "columns"},
		{Scope: ScopeTable, ID: "constraints", Keys: []string{"3"}, Desc: "constraints"},
		{Scope: ScopeTable, ID: "foreign_keys", Keys: []string{"4"}, Desc: "foreign keys"},
		{Scope: ScopeTable, ID: "indexes", Keys: []string{"5"}, Desc: "indexes"},
		{Scope: ScopeTable, ID: "where", Keys: []string{"/"}, Desc: "where"},
		{Scope: ScopeTable, ID: "next_page", Keys: []string{">"}, Desc: "next page"},
		{Scope: ScopeTable, ID: "prev_page", Keys: []string{"<"}, Desc: "prev page"},
		{Scope: ScopeTable, ID: "count", Keys: []string{"#"}, Desc: "count"},
		{Scope: ScopeTable, ID: "copy_ddl", Keys: []string{"D"}, Desc: "copy DDL"},
		{Scope: ScopeTabs, ID: "prev_tab", Keys: []string{"["}, Desc: "prev tab"},
		{Scope: ScopeTabs, ID: "next_tab", Keys: []string{"]"}, Desc: "next tab"},
		{Scope: ScopeTabs, ID: "first_tab", Keys: []string{"{"}, Desc: "first tab"},
		{Scope: ScopeTabs, ID: "last_tab", Keys: []string{"}"}, Desc: "last tab"},
		{Scope: ScopeTabs, ID: "close_tab", Keys: []string{"X"}, Desc: "close tab"},
		{Scope: ScopeConnPicker, ID: "connect", Keys: []string{"enter"}, Desc: "connect", Footer: true},
		{Scope: ScopeConnPicker, ID: "add", Keys: []string{"a"}, Desc: "add", Footer: true},
		{Scope: ScopeConnPicker, ID: "edit", Keys: []string{"e"}, Desc: "edit", Footer: true},
		{Scope: ScopeConnPicker, ID: "delete", Keys: []string{"d"}, Desc: "delete", Footer: true},
		{Scope: ScopeConnPicker, ID: "test", Keys: []string{"t"}, Desc: "test", Footer: true},
		{Scope: ScopeConnPicker, ID: "filter", Keys: []string{"/"}, Desc: "filter", Footer: true},
		{Scope: ScopeConnPicker, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
		{Scope: ScopeConnPicker, ID: "up", Keys: []string{"up"}, Desc: "up"},
		{Scope: ScopeConnPicker, ID: "down", Keys: []string{"down"}, Desc: "down"},
		{Scope: ScopeConnForm, ID: "next_field", Keys: []string{"tab", "down"}, Desc: "next field", Footer: true},
		{Scope: ScopeConnForm, ID: "prev_field", Keys: []string{"shift+tab", "up"}, Desc: "prev field"},
		{Scope: ScopeConnForm, ID: "prev_choice", Keys: []string{"left"}, Desc: "prev choice"},
		{Scope: ScopeConnForm, ID: "next_choice", Keys: []string{"right"}, Desc: "next choice"},
		{Scope: ScopeConnForm, ID: "toggle", Keys: []string{"space"}, Desc: "toggle"},
		{Scope: ScopeConnForm, ID: "save", Keys: []string{"ctrl+s"}, Desc: "save", Footer: true},
		{Scope: ScopeConnForm, ID: "test", Keys: []string{"ctrl+t"}, Desc: "test", Footer: true},
		{Scope: ScopeConnForm, ID: "cancel", Keys: []string{"esc"}, Desc: "cancel", Footer: true},
		{Scope: ScopeHelp, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
		{Scope: ScopeHelp, ID: "scroll_up", Keys: []string{"up"}, Desc: "scroll up", Footer: true},
		{Scope: ScopeHelp, ID: "scroll_down", Keys: []string{"down"}, Desc: "scroll down", Footer: true},
		{Scope: ScopeLeader, ID: "switch_connection", Keys: []string{"c"}, Desc: "switch connection", Footer: true},
		{Scope: ScopeLeader, ID: "disconnect", Keys: []string{"x"}, Desc: "disconnect", Footer: true},
		{Scope: ScopeLeader, ID: "toggle_explorer", Keys: []string{"e"}, Desc: "toggle explorer", Footer: true},
		{Scope: ScopeLeader, ID: "switch_theme", Keys: []string{"t"}, Desc: "switch theme", Footer: true},
		{Scope: ScopeLeader, ID: "quit", Keys: []string{"q"}, Desc: "quit", Footer: true},
		{Scope: ScopeLeader, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
		{Scope: ScopePrompt, ID: "submit", Keys: []string{"enter"}, Desc: "connect", Footer: true},
		{Scope: ScopePrompt, ID: "cancel", Keys: []string{"esc"}, Desc: "cancel", Footer: true},
		{Scope: ScopeConfirm, ID: "yes", Keys: []string{"y"}, Desc: "delete", Footer: true},
		{Scope: ScopeConfirm, ID: "no", Keys: []string{"n", "esc"}, Desc: "cancel", Footer: true},
	}
}

// Defaults returns a new registry holding the default keymap. Each call returns an
// independent registry.
func Defaults() *Registry {
	return newRegistry(knownScopes, defaultActions())
}
