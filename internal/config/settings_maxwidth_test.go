package config

import "testing"

func TestLoadSettingsMaxColumnWidth(t *testing.T) {
	t.Parallel()
	s, _, err := LoadSettings(writeSettings(t, ""))
	if err != nil || s.MaxColumnWidth != 40 {
		t.Fatalf("default: %d, %v", s.MaxColumnWidth, err)
	}
	for _, n := range []string{"4", "500"} {
		s, warns, err := LoadSettings(writeSettings(t, "max_column_width = "+n+"\n"))
		if err != nil || len(warns) != 0 {
			t.Fatalf("max_column_width %s: err=%v warnings=%v", n, err, warns)
		}
		if got := map[string]int{"4": 4, "500": 500}[n]; s.MaxColumnWidth != got {
			t.Errorf("max_column_width %s loaded as %d", n, s.MaxColumnWidth)
		}
	}
	for _, n := range []string{"3", "501"} {
		_, _, err := LoadSettings(writeSettings(t, "max_column_width = "+n+"\n"))
		want := "settings.toml: max_column_width must be between 4 and 500, got " + n
		if err == nil || err.Error() != want {
			t.Errorf("max_column_width %s: err = %v, want %q", n, err, want)
		}
	}
}
