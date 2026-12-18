package app

import (
	"slices"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

// A Postgres schema whose name needs quotes is quoted on its own (S-04-02); the table part that
// needs none stays bare, and the session runs exactly that statement in the object's database.
func TestSelectQuotesOnlyTheSchemaPartThatNeedsIt(t *testing.T) {
	t.Parallel()
	const name = "qs-sel-qa-schema"
	const want = `SELECT * FROM "My Schema".users LIMIT 100`
	m := started(t, tabTarget(name, ""))
	o := db.Object{Database: "app", Name: "users", Kind: db.ObjectTable}
	m = send(m, explorer.SelectMsg{Object: o, Driver: "qs-pg", Path: []string{"My Schema", "users"}})
	if got, ok := m.EditorText(); !ok || got != want {
		t.Fatalf("editor %q (%v), want %q", got, ok, want)
	}
	waitFor(t, "the session", func() bool { return sessionOf(tabConnFor(name)) != nil })
	s := sessionOf(tabConnFor(name))
	waitFor(t, "the statement", func() bool { return len(s.statements()) > 0 })
	if got := s.statements(); !slices.Equal(got, []string{want}) {
		t.Errorf("the session ran %q, want exactly %q", got, want)
	}
	if s.database != "app" {
		t.Errorf("session database %q, want %q", s.database, "app")
	}
}
