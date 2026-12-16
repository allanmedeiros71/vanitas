package tabletab_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
)

// A failing structure read on a table is an error status, not an empty list, and the sub-tab is
// read again on the next visit (it was not kept as loaded).
func TestFailedStructureReadIsAnErrorAndIsRetried(t *testing.T) {
	t.Parallel()
	base := newConn(3, 3)
	intro := &structIntro{fakeIntro: fakeIntro{c: base}, viewErr: errors.New("catalog unavailable")}
	tab := newTab(structConn{base, intro})
	tab, _ = run(tab, tab.Init())

	tab, msg := pressKey(tab, "5")
	st, ok := msg.(tabletab.StatusMsg)
	if !ok || !st.Error || !strings.Contains(st.Text, "catalog unavailable") {
		t.Fatalf("status after a failed read = %#v", msg)
	}
	if strings.Contains(ansi.Strip(tab.View(80, 6)), "No indexes") {
		t.Error("a failed read shows the empty text")
	}

	intro.viewErr = nil
	tab, _ = pressKey(tab, "1")
	_, msg = pressKey(tab, "5")
	if n := intro.indexes.Load(); n != 2 {
		t.Errorf("Indexes called %d times after a failed read, want 2", n)
	}
	if msg != nil {
		t.Errorf("a retried read produced %#v", msg)
	}
}

// D still copies the DDL when the structure reads of the sub-tab fail: the DDL read is separate.
func TestDDLWorksWhenStructureReadsFail(t *testing.T) {
	t.Parallel()
	base := newConn(3, 3)
	intro := &structIntro{fakeIntro: fakeIntro{c: base}, ddl: "CREATE TABLE users (id)", viewErr: errors.New("no catalog")}
	tab := newTab(structConn{base, intro})
	tab, _ = run(tab, tab.Init())
	tab, _ = pressKey(tab, "3")
	_, msg := pressKey(tab, "D")
	cp, ok := msg.(grid.CopyMsg)
	if !ok || cp.What != "DDL of users" || cp.Text != "CREATE TABLE users (id)" {
		t.Errorf("DDL copy = %#v", msg)
	}
}
