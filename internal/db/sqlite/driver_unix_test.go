//go:build unix

package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestOpenPathWithQuestionMark(t *testing.T) {
	t.Parallel()
	// The seed helper cannot create such a name itself: it passes the raw path to the engine.
	src := seedPath(t, "seed.db")
	p := filepath.Join(filepath.Dir(src), "my data?#.db")
	if err := os.Rename(src, p); err != nil {
		t.Fatal(err)
	}
	c := openPath(t, p, true)
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q, want 5", got)
	}
	if got := c.ServerInfo().Database; got != "my data?#.db" {
		t.Errorf("Database = %q, want the file base name", got)
	}
}

func TestOpenStatError(t *testing.T) {
	t.Parallel()
	p := filepath.Join(seedPath(t, "seed.db"), "inner.db")
	_, err := Driver{}.Open(context.Background(), db.Config{Path: p})
	if err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") || strings.Contains(err.Error(), "file not found") {
		t.Errorf("error %v, want the stat error prefixed with sqlite:", err)
	}
}
