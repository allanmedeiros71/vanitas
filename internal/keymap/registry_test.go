package keymap

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDefaultsNoSharedKeysWithinScope(t *testing.T) {
	t.Parallel()
	r := Defaults()
	for _, s := range knownScopes {
		seen := map[string]string{}
		for _, a := range r.Actions(s) {
			if a.Desc == "" {
				t.Errorf("[%s] %s has no description", s, a.ID)
			}
			if len(a.Keys) == 0 {
				t.Errorf("[%s] %s has no default key", s, a.ID)
			}
			for _, k := range a.Keys {
				if other, ok := seen[k]; ok {
					t.Errorf("[%s] key %q shared by %s and %s", s, k, other, a.ID)
				}
				seen[k] = a.ID
			}
		}
	}
}

func TestDefaultsKnowsEveryScope(t *testing.T) {
	t.Parallel()
	r := Defaults()
	for _, s := range []Scope{
		"global", "explorer", "editor.normal", "editor.insert",
		"grid", "table", "tabs", "query", "history", "quicksearch", "connpicker", "help", "leader", "prompt",
		"completion", "fileprompt",
	} {
		if !r.known(s) {
			t.Errorf("scope %q is not known", s)
		}
	}
	if r.known("sidebar") {
		t.Error(`scope "sidebar" must not be known`)
	}
}

func TestDefaultsTable(t *testing.T) {
	t.Parallel()
	r := Defaults()
	want := map[Scope][]Action{
		ScopeGlobal: {
			{ID: "focus_explorer", Scope: ScopeGlobal, Desc: "explorer", Keys: []string{"alt+1"}, Footer: true},
			{ID: "focus_editor", Scope: ScopeGlobal, Desc: "editor", Keys: []string{"alt+2"}, Footer: true},
			{ID: "focus_grid", Scope: ScopeGlobal, Desc: "results", Keys: []string{"alt+3"}, Footer: true},
			{ID: "next_panel", Scope: ScopeGlobal, Desc: "next panel", Keys: []string{"tab"}},
			{ID: "prev_panel", Scope: ScopeGlobal, Desc: "prev panel", Keys: []string{"shift+tab"}},
			{ID: "help", Scope: ScopeGlobal, Desc: "help", Keys: []string{"?"}, Footer: true},
			{ID: "leader", Scope: ScopeGlobal, Desc: "menu", Keys: []string{"space"}, Footer: true},
			{ID: "quit", Scope: ScopeGlobal, Desc: "quit", Keys: []string{"ctrl+q"}, Footer: true},
			{ID: "new_query_tab", Scope: ScopeGlobal, Desc: "new query tab", Keys: []string{"ctrl+t"}},
			{ID: "history", Scope: ScopeGlobal, Desc: "history", Keys: []string{"ctrl+h"}},
			{ID: "quick_search", Scope: ScopeGlobal, Desc: "quick search", Keys: []string{"ctrl+p"}},
		},
		ScopeHelp: {
			{ID: "close", Scope: ScopeHelp, Desc: "close", Keys: []string{"esc"}, Footer: true},
			{ID: "scroll_up", Scope: ScopeHelp, Desc: "scroll up", Keys: []string{"up"}, Footer: true},
			{ID: "scroll_down", Scope: ScopeHelp, Desc: "scroll down", Keys: []string{"down"}, Footer: true},
		},
		ScopeConnPicker: {
			{ID: "connect", Scope: ScopeConnPicker, Desc: "connect", Keys: []string{"enter"}, Footer: true},
			{ID: "add", Scope: ScopeConnPicker, Desc: "add", Keys: []string{"a"}, Footer: true},
			{ID: "edit", Scope: ScopeConnPicker, Desc: "edit", Keys: []string{"e"}, Footer: true},
			{ID: "delete", Scope: ScopeConnPicker, Desc: "delete", Keys: []string{"d"}, Footer: true},
			{ID: "test", Scope: ScopeConnPicker, Desc: "test", Keys: []string{"t"}, Footer: true},
			{ID: "filter", Scope: ScopeConnPicker, Desc: "filter", Keys: []string{"/"}, Footer: true},
			{ID: "close", Scope: ScopeConnPicker, Desc: "close", Keys: []string{"esc"}, Footer: true},
			{ID: "up", Scope: ScopeConnPicker, Desc: "up", Keys: []string{"up"}},
			{ID: "down", Scope: ScopeConnPicker, Desc: "down", Keys: []string{"down"}},
		},
		ScopeConnForm: {
			{ID: "next_field", Scope: ScopeConnForm, Desc: "next field", Keys: []string{"tab", "down"}, Footer: true},
			{ID: "prev_field", Scope: ScopeConnForm, Desc: "prev field", Keys: []string{"shift+tab", "up"}},
			{ID: "prev_choice", Scope: ScopeConnForm, Desc: "prev choice", Keys: []string{"left"}},
			{ID: "next_choice", Scope: ScopeConnForm, Desc: "next choice", Keys: []string{"right"}},
			{ID: "toggle", Scope: ScopeConnForm, Desc: "toggle", Keys: []string{"space"}},
			{ID: "save", Scope: ScopeConnForm, Desc: "save", Keys: []string{"ctrl+s"}, Footer: true},
			{ID: "test", Scope: ScopeConnForm, Desc: "test", Keys: []string{"ctrl+t"}, Footer: true},
			{ID: "cancel", Scope: ScopeConnForm, Desc: "cancel", Keys: []string{"esc"}, Footer: true},
		},
		ScopeConfirm: {
			{ID: "yes", Scope: ScopeConfirm, Desc: "delete", Keys: []string{"y"}, Footer: true},
			{ID: "no", Scope: ScopeConfirm, Desc: "cancel", Keys: []string{"n", "esc"}, Footer: true},
		},
		ScopeLeader: {
			{ID: "switch_connection", Scope: ScopeLeader, Desc: "switch connection", Keys: []string{"c"}, Footer: true},
			{ID: "disconnect", Scope: ScopeLeader, Desc: "disconnect", Keys: []string{"x"}, Footer: true},
			{ID: "new_query_tab", Scope: ScopeLeader, Desc: "new query tab", Keys: []string{"n"}, Footer: true},
			{ID: "run_buffer", Scope: ScopeLeader, Desc: "run buffer", Keys: []string{"a"}, Footer: true},
			{ID: "cancel_query", Scope: ScopeLeader, Desc: "cancel query", Keys: []string{"z"}, Footer: true},
			{ID: "history", Scope: ScopeLeader, Desc: "history", Keys: []string{"h"}, Footer: true},
			{ID: "quick_search", Scope: ScopeLeader, Desc: "quick search", Keys: []string{"p"}, Footer: true},
			{ID: "maximize", Scope: ScopeLeader, Desc: "maximize panel", Keys: []string{"m"}, Footer: true},
			{ID: "format", Scope: ScopeLeader, Desc: "format SQL", Keys: []string{"f"}, Footer: true},
			{ID: "external_editor", Scope: ScopeLeader, Desc: "external editor", Keys: []string{"E"}, Footer: true},
			{ID: "open_file", Scope: ScopeLeader, Desc: "open file", Keys: []string{"o"}, Footer: true},
			{ID: "save_file", Scope: ScopeLeader, Desc: "save file", Keys: []string{"w"}, Footer: true},
			{ID: "toggle_explorer", Scope: ScopeLeader, Desc: "toggle explorer", Keys: []string{"e"}, Footer: true},
			{ID: "switch_theme", Scope: ScopeLeader, Desc: "switch theme", Keys: []string{"t"}, Footer: true},
			{ID: "quit", Scope: ScopeLeader, Desc: "quit", Keys: []string{"q"}, Footer: true},
			{ID: "close", Scope: ScopeLeader, Desc: "close", Keys: []string{"esc"}, Footer: true},
		},
		ScopePrompt: {
			{ID: "submit", Scope: ScopePrompt, Desc: "connect", Keys: []string{"enter"}, Footer: true},
			{ID: "cancel", Scope: ScopePrompt, Desc: "cancel", Keys: []string{"esc"}, Footer: true},
		},
	}
	for s, w := range want {
		if got := r.Actions(s); !reflect.DeepEqual(got, w) {
			t.Errorf("Actions(%s) = %+v, want %+v", s, got, w)
		}
	}
}

func TestDefaultsPhase3Scopes(t *testing.T) {
	t.Parallel()
	type ak struct {
		id   string
		desc string
		keys []string
	}
	want := map[Scope][]ak{
		ScopeExplorer: {
			{"up", "up", []string{"up", "k"}},
			{"down", "down", []string{"down", "j"}},
			{"expand", "expand", []string{"right", "l"}},
			{"collapse", "collapse", []string{"left", "h"}},
			{"open_node", "open", []string{"enter"}},
			{"filter", "filter", []string{"/"}},
			{"reload", "reload", []string{"R"}},
			{"first", "first line", []string{"g g"}},
			{"last", "last line", []string{"G"}},
			{"select", "select", []string{"s"}},
			{"insert", "insert", []string{"i"}},
		},
		ScopeGrid: {
			{"left", "left", []string{"left", "h"}},
			{"down", "down", []string{"down", "j"}},
			{"up", "up", []string{"up", "k"}},
			{"right", "right", []string{"right", "l"}},
			{"next_column", "next column", []string{"w"}},
			{"prev_column", "prev column", []string{"b"}},
			{"first_column", "first column", []string{"0"}},
			{"last_column", "last column", []string{"$"}},
			{"first_row", "first row", []string{"g g"}},
			{"last_row", "last row", []string{"G"}},
			{"half_page_down", "half page down", []string{"ctrl+d"}},
			{"half_page_up", "half page up", []string{"ctrl+u"}},
			{"cell_view", "view", []string{"v", "enter"}},
			{"copy", "copy", []string{"y"}},
			{"find", "find", []string{"ctrl+f"}},
			{"wider", "wider column", []string{"+"}},
			{"narrower", "narrower column", []string{"-"}},
			{"sort_asc", "sort asc", []string{"K"}},
			{"sort_desc", "sort desc", []string{"J"}},
		},
		ScopeTable: {
			{"records", "records", []string{"1"}},
			{"columns", "columns", []string{"2"}},
			{"constraints", "constraints", []string{"3"}},
			{"foreign_keys", "foreign keys", []string{"4"}},
			{"indexes", "indexes", []string{"5"}},
			{"where", "where", []string{"/"}},
			{"next_page", "next page", []string{">"}},
			{"prev_page", "prev page", []string{"<"}},
			{"count", "count", []string{"#"}},
			{"copy_ddl", "copy DDL", []string{"D"}},
		},
		ScopeTabs: {
			{"prev_tab", "prev tab", []string{"["}},
			{"next_tab", "next tab", []string{"]"}},
			{"first_tab", "first tab", []string{"{"}},
			{"last_tab", "last tab", []string{"}"}},
			{"close_tab", "close tab", []string{"X"}},
		},
	}
	r := Defaults()
	for s, list := range want {
		var w []Action
		for _, a := range list {
			w = append(w, Action{ID: a.id, Scope: s, Desc: a.desc, Keys: a.keys})
		}
		if got := r.Actions(s); !reflect.DeepEqual(got, w) {
			t.Errorf("Actions(%s) = %+v, want %+v", s, got, w)
		}
	}
}

func TestDefaultsPhase4Scopes(t *testing.T) {
	t.Parallel()
	type ak struct {
		id     string
		desc   string
		keys   []string
		footer bool
	}
	want := map[Scope][]ak{
		ScopeEditorInsert: {
			{"run", "run", []string{"ctrl+enter", "ctrl+r"}, false},
			{"run_all", "run all", []string{"alt+enter", "ctrl+shift+enter"}, false},
			{"cancel", "cancel", []string{"ctrl+c"}, false},
			{"history", "history", []string{"ctrl+h"}, false},
			{"quick_search", "search", []string{"ctrl+p"}, false},
			{"maximize", "maximize", []string{"ctrl+w"}, false},
			{"undo", "undo", []string{"ctrl+z"}, false},
			{"redo", "redo", []string{"ctrl+y"}, false},
			{"indent", "indent", []string{"tab"}, false},
			{"clear_selection", "leave insert / clear selection", []string{"esc"}, false},
			{"left", "left", []string{"left"}, false},
			{"right", "right", []string{"right"}, false},
			{"up", "up", []string{"up"}, false},
			{"down", "down", []string{"down"}, false},
			{"line_start", "line start", []string{"home"}, false},
			{"line_end", "line end", []string{"end"}, false},
			{"page_up", "page up", []string{"pgup"}, false},
			{"page_down", "page down", []string{"pgdown"}, false},
			{"select_left", "select left", []string{"shift+left"}, false},
			{"select_right", "select right", []string{"shift+right"}, false},
			{"select_up", "select up", []string{"shift+up"}, false},
			{"select_down", "select down", []string{"shift+down"}, false},
		},
		ScopeQuery: {
			{"result_1", "result 1", []string{"1"}, false},
			{"result_2", "result 2", []string{"2"}, false},
			{"result_3", "result 3", []string{"3"}, false},
			{"result_4", "result 4", []string{"4"}, false},
			{"result_5", "result 5", []string{"5"}, false},
			{"result_6", "result 6", []string{"6"}, false},
			{"result_7", "result 7", []string{"7"}, false},
			{"result_8", "result 8", []string{"8"}, false},
			{"result_9", "result 9", []string{"9"}, false},
		},
		ScopeHistory: {
			{"up", "up", []string{"up", "k"}, false},
			{"down", "down", []string{"down", "j"}, false},
			{"filter", "filter", []string{"/"}, true},
			{"insert", "insert", []string{"enter"}, true},
			{"copy", "copy", []string{"y"}, true},
			{"delete", "delete", []string{"d"}, true},
			{"delete_all", "delete all", []string{"D"}, true},
			{"close", "close", []string{"esc"}, true},
		},
		ScopeQuickSearch: {
			{"up", "up", []string{"up", "ctrl+p"}, false},
			{"down", "down", []string{"down", "ctrl+n"}, false},
			{"open", "open", []string{"enter"}, true},
			{"close", "close", []string{"esc"}, true},
		},
	}
	r := Defaults()
	for s, list := range want {
		var w []Action
		for _, a := range list {
			w = append(w, Action{ID: a.id, Scope: s, Desc: a.desc, Keys: a.keys, Footer: a.footer})
		}
		if got := r.Actions(s); !reflect.DeepEqual(got, w) {
			t.Errorf("Actions(%s) = %+v, want %+v", s, got, w)
		}
	}
}

func TestDefaultsPhase5Scopes(t *testing.T) {
	t.Parallel()
	r := Defaults()
	var got []string
	for _, a := range r.Actions(ScopeEditorNormal) {
		if a.Footer {
			t.Errorf("%s is in the footer", a.ID)
		}
		got = append(got, a.ID+"="+strings.Join(a.Keys, ","))
	}
	want := strings.Fields(`run=enter,ctrl+enter run_all=alt+enter,ctrl+shift+enter cancel=ctrl+c
		insert=i append=a insert_line_start=I append_line_end=A open_below=o open_above=O
		visual=v visual_line=V normal=esc delete=d change=c yank=y delete_char=x paste_after=p
		paste_before=P undo=u redo=ctrl+r left=h,left down=j,down up=k,up right=l,right next_word=w
		next_big_word=W prev_word=b prev_big_word=B word_end=e big_word_end=E line_start=0,home
		first_non_blank=^ line_end=$,end first_line=NONE last_line=G find_char=f find_char_back=F
		till_char=t till_char_back=T match_bracket=% prev_paragraph={ next_paragraph=} page_up=pgup
		page_down=pgdown search=/ search_next=n search_prev=N prev_tab=[ next_tab=] history=ctrl+h
		quick_search=ctrl+p maximize=ctrl+w leader=space help=? next_panel=tab prev_panel=shift+tab`)
	// "g g" holds a space, which Fields would split
	want[slices.Index(want, "first_line=NONE")] = "first_line=g g"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("editor.normal = %q, want %q", got, want)
	}
	for s, list := range map[Scope][]string{
		ScopeCompletion: {"accept=tab:accept", "next=ctrl+n:next", "prev=ctrl+p:prev", "close=esc:close"},
		ScopeFilePrompt: {"submit=enter:open/save", "cancel=esc:cancel"},
	} {
		var rows []string
		for _, a := range r.Actions(s) {
			if !a.Footer {
				t.Errorf("[%s] %s is not in the footer", s, a.ID)
			}
			rows = append(rows, a.ID+"="+strings.Join(a.Keys, ",")+":"+a.Desc)
		}
		if !reflect.DeepEqual(rows, list) {
			t.Errorf("Actions(%s) = %q, want %q", s, rows, list)
		}
	}
}

func TestDefaultsPhase4Matches(t *testing.T) {
	t.Parallel()
	r := Defaults()
	for _, tc := range []struct {
		scope Scope
		key   string
		id    string
		ok    bool
	}{
		{ScopeEditorInsert, "ctrl+r", "run", true},
		{ScopeEditorInsert, "ctrl+enter", "run", true},
		{ScopeEditorInsert, "ctrl+shift+enter", "run_all", true},
		{ScopeEditorInsert, "alt+enter", "run_all", true},
		{ScopeEditorInsert, "ctrl+h", "history", true},
		{ScopeLeader, "z", "cancel_query", true},
		{ScopeLeader, "k", "", false},
		{ScopeGlobal, "ctrl+t", "new_query_tab", true},
		{ScopeGlobal, "ctrl+p", "quick_search", true},
		{ScopeGlobal, "ctrl+h", "history", true},
		{ScopeQuery, "9", "result_9", true},
	} {
		id, ok := r.Match(tc.scope, tc.key)
		if id != tc.id || ok != tc.ok {
			t.Errorf("Match(%s, %q) = %q, %v; want %q, %v", tc.scope, tc.key, id, ok, tc.id, tc.ok)
		}
	}
	if a := r.Actions(ScopeLeader); len(a) != 16 || a[2].ID != "new_query_tab" || a[12].ID != "toggle_explorer" {
		t.Errorf("leader order wrong: %+v", a)
	}
}

func TestIsPrefix(t *testing.T) {
	t.Parallel()
	r := Defaults()
	for _, tc := range []struct {
		scope Scope
		key   string
		want  bool
	}{
		{ScopeExplorer, "g", true},
		{ScopeGrid, "g", true},
		{ScopeGrid, "h", false},
		{ScopeGrid, "g g", false},
		{ScopeGrid, "", false},
		{ScopeTable, "g", false},
	} {
		if got := r.IsPrefix(tc.scope, tc.key); got != tc.want {
			t.Errorf("IsPrefix(%s, %q) = %v, want %v", tc.scope, tc.key, got, tc.want)
		}
	}
	if id, ok := r.Match(ScopeGrid, "g g"); id != "first_row" || !ok {
		t.Errorf(`Match(grid, "g g") = %q, %v`, id, ok)
	}
}

func TestIsPrefixFollowsOverrides(t *testing.T) {
	t.Parallel()
	r := Defaults()
	r.Apply(Overrides{ScopeGrid: {"first_row": {"none"}}, ScopeExplorer: {"first": {"g"}}})
	if r.IsPrefix(ScopeGrid, "g") {
		t.Error("grid: g is still a prefix after unbinding first_row")
	}
	if r.IsPrefix(ScopeExplorer, "g") {
		t.Error("explorer: g is still a prefix after rebinding first to g")
	}
}

func TestScopesOnlyWithActionsInOrder(t *testing.T) {
	t.Parallel()
	got := Defaults().Scopes()
	want := []Scope{
		ScopeGlobal, ScopeExplorer, ScopeEditorNormal, ScopeEditorInsert, ScopeCompletion,
		ScopeGrid, ScopeTable, ScopeTabs, ScopeQuery, ScopeHistory, ScopeQuickSearch,
		ScopeConnPicker, ScopeConnForm, ScopeHelp, ScopeLeader, ScopePrompt, ScopeFilePrompt,
		ScopeConfirm,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Scopes() = %v, want %v", got, want)
	}
}

func TestDefaultsIndependent(t *testing.T) {
	t.Parallel()
	a, b := Defaults(), Defaults()
	a.Apply(Overrides{ScopeGlobal: {"quit": {"f10"}}})
	if id, ok := b.Match(ScopeGlobal, "ctrl+q"); !ok || id != "quit" {
		t.Errorf("second registry changed: ctrl+q → %q %v", id, ok)
	}
	if _, ok := b.Match(ScopeGlobal, "f10"); ok {
		t.Error("second registry sees f10")
	}
	if _, ok := Defaults().Match(ScopeGlobal, "f10"); ok {
		t.Error("a new registry sees f10")
	}
}

func TestActionsReturnsCopies(t *testing.T) {
	t.Parallel()
	r := Defaults()
	acts := r.Actions(ScopeGlobal)
	acts[0].Keys[0] = "x"
	acts[0].ID = "y"
	if id, ok := r.Match(ScopeGlobal, "alt+1"); !ok || id != "focus_explorer" {
		t.Errorf("mutating Actions result changed the registry: %q %v", id, ok)
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	r := Defaults()
	tests := []struct {
		scope  Scope
		key    string
		want   string
		wantOK bool
	}{
		{ScopeGlobal, "ctrl+q", "quit", true},
		{ScopeGlobal, "?", "help", true},
		{ScopeGlobal, "space", "leader", true},
		{ScopeGlobal, "alt+3", "focus_grid", true},
		{ScopeLeader, "q", "quit", true},
		{ScopeLeader, "esc", "close", true},
		{ScopeHelp, "down", "scroll_down", true},
		{ScopeGlobal, "q", "", false},
		{ScopeGlobal, "CTRL+Q", "", false},
		{ScopeGrid, "ctrl+q", "", false},
		{"nope", "ctrl+q", "", false},
	}
	for _, tt := range tests {
		got, ok := r.Match(tt.scope, tt.key)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("Match(%s, %q) = %q %v, want %q %v", tt.scope, tt.key, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestBindings(t *testing.T) {
	t.Parallel()
	r := Defaults()
	r.Apply(Overrides{
		ScopeGlobal: {"focus_editor": {"none"}, "quit": {"ctrl+q", "space"}, "leader": {"f2"}},
	})
	got := r.Bindings(ScopeGlobal)
	type row struct {
		action string
		footer bool
		keys   []string
		help   string
		desc   string
	}
	want := []row{
		{"focus_explorer", true, []string{"alt+1"}, "alt+1", "explorer"},
		{"focus_grid", true, []string{"alt+3"}, "alt+3", "results"},
		{"next_panel", false, []string{"tab"}, "tab", "next panel"},
		{"prev_panel", false, []string{"shift+tab"}, "shift+tab", "prev panel"},
		{"help", true, []string{"?"}, "?", "help"},
		{"leader", true, []string{"f2"}, "f2", "menu"},
		{"quit", true, []string{"ctrl+q", "space"}, "ctrl+q/␣", "quit"},
		{"new_query_tab", false, []string{"ctrl+t"}, "ctrl+t", "new query tab"},
		{"history", false, []string{"ctrl+h"}, "ctrl+h", "history"},
		{"quick_search", false, []string{"ctrl+p"}, "ctrl+p", "quick search"},
	}
	if len(got) != len(want) {
		t.Fatalf("Bindings = %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		h := g.Help()
		if g.Action != w.action || g.Footer != w.footer || !reflect.DeepEqual(g.Keys(), w.keys) ||
			h.Key != w.help || h.Desc != w.desc || !g.Enabled() {
			t.Errorf("row %d = {%s %v %v %q %q}, want %+v", i, g.Action, g.Footer, g.Keys(), h.Key, h.Desc, w)
		}
	}
	if b := r.Bindings("nope"); b != nil {
		t.Errorf("Bindings(unknown) = %+v", b)
	}
}

func TestDisplayKey(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"space": "␣", "ctrl+q": "ctrl+q", "?": "?", "": ""} {
		if got := DisplayKey(in); got != want {
			t.Errorf("DisplayKey(%q) = %q, want %q", in, got, want)
		}
	}
}
