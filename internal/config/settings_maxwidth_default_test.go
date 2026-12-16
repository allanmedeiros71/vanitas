package config

import "testing"

// QA: max_column_width absent from settings.toml keeps the default of 40.
func TestMaxColumnWidthDefaultWhenAbsent(t *testing.T) {
	t.Parallel()
	s, _, err := LoadSettings(writeSettings(t, "theme = \"vanitas\"\n"))
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if s.MaxColumnWidth != 40 {
		t.Errorf("MaxColumnWidth = %d, want 40", s.MaxColumnWidth)
	}
	if d := DefaultSettings(); d.MaxColumnWidth != 40 {
		t.Errorf("DefaultSettings().MaxColumnWidth = %d, want 40", d.MaxColumnWidth)
	}
}
