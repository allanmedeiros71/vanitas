package theme

import (
	"testing"

	"charm.land/lipgloss/v2"
)

func TestPhase3StylesNoColor(t *testing.T) {
	t.Parallel()
	th, _, _ := Load("dracula", nil)
	s := NewStyles(th, true)
	for name, st := range map[string]lipgloss.Style{
		"Accent": s.Accent, "Header": s.Header, "Zebra": s.Zebra, "Null": s.Null,
		"TabActive": s.TabActive, "TabInactive": s.TabInactive,
	} {
		if got := st.Render("x"); colourEscape.MatchString(got) {
			t.Errorf("%s renders a colour under NO_COLOR: %q", name, got)
		}
	}
	if got := s.Null.Render("NULL"); got == "NULL" {
		t.Error("Null must differ from the plain text NULL under NO_COLOR")
	}
	if !s.Header.GetBold() || !s.TabActive.GetBold() {
		t.Error("Header and TabActive must be bold under NO_COLOR")
	}
	for name, st := range map[string]lipgloss.Style{"Accent": s.Accent, "TabInactive": s.TabInactive, "Zebra": s.Zebra} {
		if got := st.Render("x"); got != "x" {
			t.Errorf("%s = %q, want plain", name, got)
		}
	}
}

func TestPhase3StylesWithTheme(t *testing.T) {
	t.Parallel()
	th, _, _ := Load("catppuccin-mocha", nil)
	s := NewStyles(th, false)
	status := s.Status.Render("x")
	if s.Zebra.Render("x") == status {
		t.Error("Zebra renders like Status")
	}
	if s.Null.Render("x") == status {
		t.Error("Null renders like Status")
	}
	for _, c := range []struct {
		name string
		st   lipgloss.Style
		tok  string
	}{
		{"Accent", s.Accent, "accent"},
		{"Null", s.Null, "null"},
		{"TabActive", s.TabActive, "focus"},
		{"TabInactive", s.TabInactive, "muted"},
		{"Header", s.Header, "fg"},
	} {
		wr, wg, wb, _ := lipgloss.Color(th.Color(c.tok)).RGBA()
		gr, gg, gb, _ := c.st.GetForeground().RGBA()
		if wr != gr || wg != gg || wb != gb {
			t.Errorf("%s foreground = %v, want token %s", c.name, c.st.GetForeground(), c.tok)
		}
	}
	wr, wg, wb, _ := lipgloss.Color(th.Color("zebra")).RGBA()
	gr, gg, gb, _ := s.Zebra.GetBackground().RGBA()
	if wr != gr || wg != gg || wb != gb {
		t.Errorf("Zebra background = %v, want token zebra", s.Zebra.GetBackground())
	}
	if !s.Header.GetBold() || !s.TabActive.GetBold() {
		t.Error("Header and TabActive must be bold")
	}
}
