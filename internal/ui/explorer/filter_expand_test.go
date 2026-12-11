package explorer

import (
	"strings"
	"testing"
)

// hasLine reports whether some line of the view is exactly s once its indentation is trimmed.
func hasLine(view, s string) bool {
	for _, l := range strings.Split(view, "\n") {
		if strings.TrimSpace(l) == s {
			return true
		}
	}
	return false
}

// A group whose children were fetched ahead (triggers (1) at connect) and never expanded does not
// take part in the filter; expanding it while the filter is set must show its matching children
// at once, without a new keystroke.
func TestFilterShowsChildrenOfGroupExpandedWhileFiltering(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	m, _ = press(m, "/")
	m = typed(m, "trg")
	if hasLine(text(m), "trg") {
		t.Fatalf("never-expanded group took part in the filter:\n%s", text(m))
	}
	m, _ = press(m, "enter", "G")
	if got := cursorLine(t, m); !strings.Contains(got, "triggers (1)") {
		t.Fatalf("cursor on %q, want triggers (1)\n%s", got, text(m))
	}
	m, _ = press(m, "l")
	if !hasLine(text(m), "trg") {
		t.Fatalf("children of the group expanded under the filter are not shown:\n%s", text(m))
	}
}
