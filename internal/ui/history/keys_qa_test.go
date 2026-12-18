package history

import "testing"

// S-17 binds k and j to the cursor moves as well as the arrows; the cursor is checked through
// the entry that d removes.
func TestJAndKMoveTheCursorLikeTheArrows(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = press(m, "j")
	if _, msg := press(m, "d"); msg != (DeleteMsg{ID: 2}) {
		t.Errorf("after j, d emitted %v, want DeleteMsg{ID: 2}", msg)
	}
	m = newModel(t, entries(), false)
	m, _ = press(m, "j")
	m, _ = press(m, "k")
	if _, msg := press(m, "d"); msg != (DeleteMsg{ID: 3}) {
		t.Errorf("after j and k, d emitted %v, want DeleteMsg{ID: 3}", msg)
	}
}
