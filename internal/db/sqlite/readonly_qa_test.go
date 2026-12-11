package sqlite

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The read-only policy is default-deny; these chains use spellings the other tests do not
// cover: a PRAGMA with its value in parentheses, and statements that write a new file or
// rewrite the database (T-03-03 QA: extra regression tests).
func TestReadOnlyTransactionRefusesOtherWriteSpellings(t *testing.T) {
	t.Parallel()
	for _, chain := range []string{
		"SELECT 1; PRAGMA query_only(0)",
		"SELECT 1; PRAGMA main.query_only(0)",
		"SELECT 1; ANALYZE",
		"SELECT 1; REINDEX",
	} {
		t.Run(chain, func(t *testing.T) {
			t.Parallel()
			refuseChain(t, seedPath(t, "seed.db"), false, chain)
		})
	}
}

// VACUUM INTO writes a new file. The engine may refuse it for its own reasons (a transaction
// or a statement in progress) rather than the policy; the guarantee tested is that the chain
// fails, creates no file and leaves the next read-only transaction clean.
func TestReadOnlyTransactionRefusesVacuumInto(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"SELECT 1; COMMIT; ", "SELECT 1; "} {
		p := seedPath(t, "seed.db")
		target := filepath.Join(filepath.Dir(p), "vacuumed.db")
		c := openPath(t, p, false)
		ctx := context.Background()
		tx, err := c.BeginTx(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := tx.Query(ctx, prefix+"VACUUM INTO '"+strings.ReplaceAll(target, "'", "''")+"'"); err == nil {
			_ = r.Close()
			t.Errorf("%q succeeded in a read-only transaction", prefix)
		}
		_ = tx.Rollback()
		if _, err := os.Stat(target); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q created %s: %v", prefix, target, err)
		}
		assertCleanReadOnlyTx(t, c)
	}
}
