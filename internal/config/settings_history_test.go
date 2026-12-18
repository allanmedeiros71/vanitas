package config

import (
	"path/filepath"
	"testing"
)

func TestLoadSettingsHistoryDefaults(t *testing.T) {
	t.Parallel()
	s, _, err := LoadSettings(writeSettings(t, "theme = \"nord\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !s.History || s.HistoryLimit != 1000 {
		t.Errorf("History=%v HistoryLimit=%d, want true and 1000", s.History, s.HistoryLimit)
	}
}

func TestLoadSettingsHistoryValid(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		content string
		history bool
		limit   int
	}{
		{"history_limit = 0\n", true, 0},
		{"history_limit = 100000\n", true, 100000},
		{"history = false\nhistory_limit = 5\n", false, 5},
	} {
		s, warns, err := LoadSettings(writeSettings(t, tc.content))
		if err != nil || len(warns) != 0 {
			t.Fatalf("%q: err=%v warnings=%v", tc.content, err, warns)
		}
		if s.History != tc.history || s.HistoryLimit != tc.limit {
			t.Errorf("%q: History=%v HistoryLimit=%d", tc.content, s.History, s.HistoryLimit)
		}
	}
}

func TestLoadSettingsHistoryErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ content, want string }{
		{"history_limit = -1\n", "settings.toml:1: history_limit must be between 0 and 100000, got -1"},
		{"theme = \"nord\"\nhistory_limit = 100001\n", "settings.toml:2: history_limit must be between 0 and 100000, got 100001"},
		{"history = \"yes\"\n", "settings.toml:1: history must be true or false"},
		{"history = 1\n", "settings.toml:1: history must be true or false"},
		{"history_limit = \"x\"\n", `settings.toml:1: history_limit must be between 0 and 100000, got "x"`},
		{"\n  history_limit\t= 2.5\n", `settings.toml:2: history_limit must be between 0 and 100000, got "2.5"`},
	} {
		_, _, err := LoadSettings(writeSettings(t, tc.content))
		if err == nil || err.Error() != tc.want {
			t.Errorf("%q: err = %v, want %q", tc.content, err, tc.want)
		}
	}
}

func TestKeyLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, data string
		want       int
	}{
		{"first line", "history = true\n", 1},
		{"indented", "a = 1\n\t history=true\n", 2},
		{"before table only", "a = 1\n[t]\nhistory = true\n", 0},
		{"absent", "a = 1\n", 0},
		{"prefix only", "history_limit = 1\n", 0},
		{"no equals", "history is\n", 0},
	} {
		if got := keyLine([]byte(tc.data), "history"); got != tc.want {
			t.Errorf("%s: keyLine = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestSettingsHistoryRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.toml")
	want := DefaultSettings()
	want.History = false
	want.HistoryLimit = 42
	if err := SaveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	got, _, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.History || got.HistoryLimit != 42 {
		t.Errorf("got History=%v HistoryLimit=%d", got.History, got.HistoryLimit)
	}
}
