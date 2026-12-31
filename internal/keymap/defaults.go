package keymap

// Known scopes, in declaration order. Every scope is known even when it has no actions yet, so
// an override for it reports an unknown action rather than an unknown scope.
const (
	ScopeGlobal       Scope = "global"
	ScopeExplorer     Scope = "explorer"
	ScopeEditorNormal Scope = "editor.normal"
	ScopeEditorInsert Scope = "editor.insert"
	ScopeCompletion   Scope = "completion"
	ScopeGrid         Scope = "grid"
	ScopeTable        Scope = "table"
	ScopeTabs         Scope = "tabs"
	ScopeQuery        Scope = "query"
	ScopeHistory      Scope = "history"
	ScopeQuickSearch  Scope = "quicksearch"
	ScopeConnPicker   Scope = "connpicker"
	ScopeConnForm     Scope = "connform"
	ScopeHelp         Scope = "help"
	ScopeLeader       Scope = "leader"
	ScopePrompt       Scope = "prompt"
	ScopeFilePrompt   Scope = "fileprompt"
	ScopeConfirm      Scope = "confirm"
)

// knownScopes lists every scope in declaration order.
var knownScopes = []Scope{
	ScopeGlobal, ScopeExplorer, ScopeEditorNormal, ScopeEditorInsert, ScopeCompletion,
	ScopeGrid, ScopeTable, ScopeTabs, ScopeQuery, ScopeHistory, ScopeQuickSearch, ScopeConnPicker, ScopeConnForm, ScopeHelp, ScopeLeader, ScopePrompt, ScopeFilePrompt, ScopeConfirm,
}

// normalActions are the actions of editor.normal (NORMAL and VISUAL), none in the footer.
func normalActions() []Action {
	a := func(id, desc string, keys ...string) Action {
		return Action{Scope: ScopeEditorNormal, ID: id, Keys: keys, Desc: desc}
	}
	return []Action{
		a("run", "run", "enter", "ctrl+enter"),
		a("run_all", "run all", "alt+enter", "ctrl+shift+enter"),
		a("cancel", "cancel", "ctrl+c"),
		a("insert", "insert", "i"),
		a("append", "append", "a"),
		a("insert_line_start", "insert at line start", "I"),
		a("append_line_end", "append at line end", "A"),
		a("open_below", "open line below", "o"),
		a("open_above", "open line above", "O"),
		a("visual", "visual", "v"),
		a("visual_line", "visual line", "V"),
		a("normal", "normal mode", "esc"),
		a("delete", "delete (d d: line)", "d"),
		a("change", "change (c c: line)", "c"),
		a("yank", "yank (y y: line)", "y"),
		a("delete_char", "delete character", "x"),
		a("paste_after", "paste after", "p"),
		a("paste_before", "paste before", "P"),
		a("undo", "undo", "u"),
		a("redo", "redo", "ctrl+r"),
		a("left", "left", "h", "left"),
		a("down", "down", "j", "down"),
		a("up", "up", "k", "up"),
		a("right", "right", "l", "right"),
		a("next_word", "next word", "w"),
		a("next_big_word", "next WORD", "W"),
		a("prev_word", "prev word", "b"),
		a("prev_big_word", "prev WORD", "B"),
		a("word_end", "word end", "e"),
		a("big_word_end", "WORD end", "E"),
		a("line_start", "line start", "0", "home"),
		a("first_non_blank", "first non-blank", "^"),
		a("line_end", "line end", "$", "end"),
		a("first_line", "first line", "g g"),
		a("last_line", "last line", "G"),
		a("find_char", "find character", "f"),
		a("find_char_back", "find character back", "F"),
		a("till_char", "till character", "t"),
		a("till_char_back", "till character back", "T"),
		a("match_bracket", "matching bracket", "%"),
		a("prev_paragraph", "prev paragraph", "{"),
		a("next_paragraph", "next paragraph", "}"),
		a("page_up", "page up", "pgup"),
		a("page_down", "page down", "pgdown"),
		a("search", "search", "/"),
		a("search_next", "next match", "n"),
		a("search_prev", "prev match", "N"),
		a("prev_tab", "prev tab", "["),
		a("next_tab", "next tab", "]"),
		a("history", "history", "ctrl+h"),
		a("quick_search", "quick search", "ctrl+p"),
		a("maximize", "maximize", "ctrl+w"),
		a("leader", "menu", "space"),
		a("help", "help", "?"),
		a("next_panel", "next panel", "tab"),
		a("prev_panel", "prev panel", "shift+tab"),
	}
}

// defaultActions is the default keymap; its order is the listing order everywhere.
func defaultActions() []Action {
	return append(normalActions(), otherActions()...)
}

// otherActions are the actions of every scope but editor.normal.
func otherActions() []Action {
	return []Action{
		{Scope: ScopeGlobal, ID: "focus_explorer", Keys: []string{"alt+1"}, Desc: "explorer", Footer: true},
		{Scope: ScopeGlobal, ID: "focus_editor", Keys: []string{"alt+2"}, Desc: "editor", Footer: true},
		{Scope: ScopeGlobal, ID: "focus_grid", Keys: []string{"alt+3"}, Desc: "results", Footer: true},
		{Scope: ScopeGlobal, ID: "next_panel", Keys: []string{"tab"}, Desc: "next panel"},
		{Scope: ScopeGlobal, ID: "prev_panel", Keys: []string{"shift+tab"}, Desc: "prev panel"},
		{Scope: ScopeGlobal, ID: "help", Keys: []string{"?"}, Desc: "help", Footer: true},
		{Scope: ScopeGlobal, ID: "leader", Keys: []string{"space"}, Desc: "menu", Footer: true},
		{Scope: ScopeGlobal, ID: "quit", Keys: []string{"ctrl+q"}, Desc: "quit", Footer: true},
		{Scope: ScopeGlobal, ID: "new_query_tab", Keys: []string{"ctrl+t"}, Desc: "new query tab"},
		{Scope: ScopeGlobal, ID: "history", Keys: []string{"ctrl+h"}, Desc: "history"},
		{Scope: ScopeGlobal, ID: "quick_search", Keys: []string{"ctrl+p"}, Desc: "quick search"},
		{Scope: ScopeExplorer, ID: "up", Keys: []string{"up", "k"}, Desc: "up"},
		{Scope: ScopeExplorer, ID: "down", Keys: []string{"down", "j"}, Desc: "down"},
		{Scope: ScopeExplorer, ID: "expand", Keys: []string{"right", "l"}, Desc: "expand"},
		{Scope: ScopeExplorer, ID: "collapse", Keys: []string{"left", "h"}, Desc: "collapse"},
		{Scope: ScopeExplorer, ID: "open_node", Keys: []string{"enter"}, Desc: "open"},
		{Scope: ScopeExplorer, ID: "filter", Keys: []string{"/"}, Desc: "filter"},
		{Scope: ScopeExplorer, ID: "reload", Keys: []string{"R"}, Desc: "reload"},
		{Scope: ScopeExplorer, ID: "first", Keys: []string{"g g"}, Desc: "first line"},
		{Scope: ScopeExplorer, ID: "last", Keys: []string{"G"}, Desc: "last line"},
		{Scope: ScopeExplorer, ID: "select", Keys: []string{"s"}, Desc: "select"},
		{Scope: ScopeExplorer, ID: "insert", Keys: []string{"i"}, Desc: "insert"},
		{Scope: ScopeEditorInsert, ID: "run", Keys: []string{"ctrl+enter", "ctrl+r"}, Desc: "run"},
		{Scope: ScopeEditorInsert, ID: "run_all", Keys: []string{"alt+enter", "ctrl+shift+enter"}, Desc: "run all"},
		{Scope: ScopeEditorInsert, ID: "cancel", Keys: []string{"ctrl+c"}, Desc: "cancel"},
		{Scope: ScopeEditorInsert, ID: "history", Keys: []string{"ctrl+h"}, Desc: "history"},
		{Scope: ScopeEditorInsert, ID: "quick_search", Keys: []string{"ctrl+p"}, Desc: "search"},
		{Scope: ScopeEditorInsert, ID: "maximize", Keys: []string{"ctrl+w"}, Desc: "maximize"},
		{Scope: ScopeEditorInsert, ID: "undo", Keys: []string{"ctrl+z"}, Desc: "undo"},
		{Scope: ScopeEditorInsert, ID: "redo", Keys: []string{"ctrl+y"}, Desc: "redo"},
		{Scope: ScopeEditorInsert, ID: "indent", Keys: []string{"tab"}, Desc: "indent"},
		{Scope: ScopeEditorInsert, ID: "clear_selection", Keys: []string{"esc"}, Desc: "leave insert / clear selection"},
		{Scope: ScopeEditorInsert, ID: "left", Keys: []string{"left"}, Desc: "left"},
		{Scope: ScopeEditorInsert, ID: "right", Keys: []string{"right"}, Desc: "right"},
		{Scope: ScopeEditorInsert, ID: "up", Keys: []string{"up"}, Desc: "up"},
		{Scope: ScopeEditorInsert, ID: "down", Keys: []string{"down"}, Desc: "down"},
		{Scope: ScopeEditorInsert, ID: "line_start", Keys: []string{"home"}, Desc: "line start"},
		{Scope: ScopeEditorInsert, ID: "line_end", Keys: []string{"end"}, Desc: "line end"},
		{Scope: ScopeEditorInsert, ID: "page_up", Keys: []string{"pgup"}, Desc: "page up"},
		{Scope: ScopeEditorInsert, ID: "page_down", Keys: []string{"pgdown"}, Desc: "page down"},
		{Scope: ScopeEditorInsert, ID: "select_left", Keys: []string{"shift+left"}, Desc: "select left"},
		{Scope: ScopeEditorInsert, ID: "select_right", Keys: []string{"shift+right"}, Desc: "select right"},
		{Scope: ScopeEditorInsert, ID: "select_up", Keys: []string{"shift+up"}, Desc: "select up"},
		{Scope: ScopeEditorInsert, ID: "select_down", Keys: []string{"shift+down"}, Desc: "select down"},
		{Scope: ScopeCompletion, ID: "accept", Keys: []string{"tab"}, Desc: "accept", Footer: true},
		{Scope: ScopeCompletion, ID: "next", Keys: []string{"ctrl+n"}, Desc: "next", Footer: true},
		{Scope: ScopeCompletion, ID: "prev", Keys: []string{"ctrl+p"}, Desc: "prev", Footer: true},
		{Scope: ScopeCompletion, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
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
		{Scope: ScopeQuery, ID: "result_1", Keys: []string{"1"}, Desc: "result 1"},
		{Scope: ScopeQuery, ID: "result_2", Keys: []string{"2"}, Desc: "result 2"},
		{Scope: ScopeQuery, ID: "result_3", Keys: []string{"3"}, Desc: "result 3"},
		{Scope: ScopeQuery, ID: "result_4", Keys: []string{"4"}, Desc: "result 4"},
		{Scope: ScopeQuery, ID: "result_5", Keys: []string{"5"}, Desc: "result 5"},
		{Scope: ScopeQuery, ID: "result_6", Keys: []string{"6"}, Desc: "result 6"},
		{Scope: ScopeQuery, ID: "result_7", Keys: []string{"7"}, Desc: "result 7"},
		{Scope: ScopeQuery, ID: "result_8", Keys: []string{"8"}, Desc: "result 8"},
		{Scope: ScopeQuery, ID: "result_9", Keys: []string{"9"}, Desc: "result 9"},
		{Scope: ScopeHistory, ID: "up", Keys: []string{"up", "k"}, Desc: "up"},
		{Scope: ScopeHistory, ID: "down", Keys: []string{"down", "j"}, Desc: "down"},
		{Scope: ScopeHistory, ID: "filter", Keys: []string{"/"}, Desc: "filter", Footer: true},
		{Scope: ScopeHistory, ID: "insert", Keys: []string{"enter"}, Desc: "insert", Footer: true},
		{Scope: ScopeHistory, ID: "copy", Keys: []string{"y"}, Desc: "copy", Footer: true},
		{Scope: ScopeHistory, ID: "delete", Keys: []string{"d"}, Desc: "delete", Footer: true},
		{Scope: ScopeHistory, ID: "delete_all", Keys: []string{"D"}, Desc: "delete all", Footer: true},
		{Scope: ScopeHistory, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
		{Scope: ScopeQuickSearch, ID: "up", Keys: []string{"up", "ctrl+p"}, Desc: "up"},
		{Scope: ScopeQuickSearch, ID: "down", Keys: []string{"down", "ctrl+n"}, Desc: "down"},
		{Scope: ScopeQuickSearch, ID: "open", Keys: []string{"enter"}, Desc: "open", Footer: true},
		{Scope: ScopeQuickSearch, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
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
		{Scope: ScopeLeader, ID: "new_query_tab", Keys: []string{"n"}, Desc: "new query tab", Footer: true},
		{Scope: ScopeLeader, ID: "run_buffer", Keys: []string{"a"}, Desc: "run buffer", Footer: true},
		{Scope: ScopeLeader, ID: "cancel_query", Keys: []string{"z"}, Desc: "cancel query", Footer: true},
		{Scope: ScopeLeader, ID: "history", Keys: []string{"h"}, Desc: "history", Footer: true},
		{Scope: ScopeLeader, ID: "quick_search", Keys: []string{"p"}, Desc: "quick search", Footer: true},
		{Scope: ScopeLeader, ID: "maximize", Keys: []string{"m"}, Desc: "maximize panel", Footer: true},
		{Scope: ScopeLeader, ID: "format", Keys: []string{"f"}, Desc: "format SQL", Footer: true},
		{Scope: ScopeLeader, ID: "external_editor", Keys: []string{"E"}, Desc: "external editor", Footer: true},
		{Scope: ScopeLeader, ID: "open_file", Keys: []string{"o"}, Desc: "open file", Footer: true},
		{Scope: ScopeLeader, ID: "save_file", Keys: []string{"w"}, Desc: "save file", Footer: true},
		{Scope: ScopeLeader, ID: "toggle_explorer", Keys: []string{"e"}, Desc: "toggle explorer", Footer: true},
		{Scope: ScopeLeader, ID: "switch_theme", Keys: []string{"t"}, Desc: "switch theme", Footer: true},
		{Scope: ScopeLeader, ID: "quit", Keys: []string{"q"}, Desc: "quit", Footer: true},
		{Scope: ScopeLeader, ID: "close", Keys: []string{"esc"}, Desc: "close", Footer: true},
		{Scope: ScopePrompt, ID: "submit", Keys: []string{"enter"}, Desc: "connect", Footer: true},
		{Scope: ScopePrompt, ID: "cancel", Keys: []string{"esc"}, Desc: "cancel", Footer: true},
		{Scope: ScopeFilePrompt, ID: "submit", Keys: []string{"enter"}, Desc: "open/save", Footer: true},
		{Scope: ScopeFilePrompt, ID: "cancel", Keys: []string{"esc"}, Desc: "cancel", Footer: true},
		{Scope: ScopeConfirm, ID: "yes", Keys: []string{"y"}, Desc: "delete", Footer: true},
		{Scope: ScopeConfirm, ID: "no", Keys: []string{"n", "esc"}, Desc: "cancel", Footer: true},
	}
}

// Defaults returns a new registry holding the default keymap. Each call returns an
// independent registry.
func Defaults() *Registry {
	return newRegistry(knownScopes, defaultActions())
}
