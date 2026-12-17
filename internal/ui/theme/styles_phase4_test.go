package theme

import (
	"testing"

	"charm.land/lipgloss/v2"
)

func TestPhase4EditorStylesNoColor(t *testing.T) {
	t.Parallel()
	th, _, _ := Load("dracula", nil)
	s := NewStyles(th, true)
	for name, st := range map[string]lipgloss.Style{
		"SQLKeyword": s.SQLKeyword, "SQLString": s.SQLString, "SQLNumber": s.SQLNumber,
		"SQLComment": s.SQLComment, "SQLFunction": s.SQLFunction, "SQLOperator": s.SQLOperator,
		"LineNumber": s.LineNumber, "LineNumberCurrent": s.LineNumberCurrent,
	} {
		if got := st.Render("x"); got != "x" {
			t.Errorf("%s = %q, want plain under NO_COLOR", name, got)
		}
	}
	if got := s.Bracket.Render("x"); colourEscape.MatchString(got) || !s.Bracket.GetBold() {
		t.Errorf("Bracket = %q, want bold without colour", got)
	}
	if got := s.Cursor.Render("x"); colourEscape.MatchString(got) || got == "x" || !s.Cursor.GetReverse() {
		t.Errorf("Cursor = %q, want reverse video", got)
	}
}

func TestPhase4EditorStylesWithTheme(t *testing.T) {
	t.Parallel()
	th, _, _ := Load("catppuccin-mocha", nil)
	s := NewStyles(th, false)
	if s.SQLKeyword.Render("x") == s.SQLString.Render("x") {
		t.Error("SQLKeyword and SQLString render the same")
	}
	if s.SQLKeyword.Render("x") == "x" || s.LineNumber.Render("x") == s.LineNumberCurrent.Render("x") {
		t.Error("keyword must be coloured and line numbers must differ")
	}
	if !s.Bracket.GetBold() || s.Bracket.Render("x") == "x" {
		t.Error("Bracket must be accent and bold")
	}
}
