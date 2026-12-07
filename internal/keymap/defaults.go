package keymap

// Known scopes, in declaration order. Every scope is known even when it has no actions yet, so
// an override for it reports an unknown action rather than an unknown scope.
const (
	ScopeGlobal       Scope = "global"
	ScopeExplorer     Scope = "explorer"
	ScopeEditorNormal Scope = "editor.normal"
	ScopeEditorInsert Scope = "editor.insert"
	ScopeGrid         Scope = "grid"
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
	ScopeGrid, ScopeConnPicker, ScopeConnForm, ScopeHelp, ScopeLeader, ScopePrompt, ScopeConfirm,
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
