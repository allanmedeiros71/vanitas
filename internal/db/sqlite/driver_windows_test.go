//go:build windows

package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// On Windows, a path through a file is reported as not found, not as a distinct stat error.
func TestOpenThroughFile(t *testing.T) {
	t.Parallel()
	p := filepath.Join(seedPath(t, "seed.db"), "inner.db")
	_, err := Driver{}.Open(context.Background(), db.Config{Path: p})
	if err == nil || err.Error() != "sqlite: file not found: "+p {
		t.Errorf("error %v, want sqlite: file not found: %s", err, p)
	}
}
