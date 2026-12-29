package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOverlayAtKeepsTheWidthOfEveryLine(t *testing.T) {
	t.Parallel()
	base := strings.Join([]string{"abcdefgh", "界界界界", "abcdefgh"}, "\n")
	got := strings.Split(overlayAt(base, "XX\nYY\nZZ", 3, 1), "\n")
	if got[0] != "abcdefgh" {
		t.Errorf("line 0 = %q", got[0])
	}
	for i, l := range got {
		if w := ansi.StringWidth(l); w != 8 {
			t.Errorf("line %d = %q is %d cells wide, want 8", i, l, w)
		}
	}
	// both edges of the box cut a wide character: a space stands for each half
	if got[1] != "界 XX 界" || got[2] != "abcYYfgh" {
		t.Errorf("lines %q and %q", got[1], got[2])
	}
}

func TestOverlayBottomRight(t *testing.T) {
	t.Parallel()
	if got := overlayBottomRight("abcd\nefgh\nijkl", "XY"); got != "abcd\nefgh\nijXY" {
		t.Errorf("got %q", got)
	}
}
