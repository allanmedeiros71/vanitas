package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	msqlite "modernc.org/sqlite"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestDriverIdentity(t *testing.T) {
	t.Parallel()
	if got := (Driver{}).Name(); got != "sqlite" {
		t.Errorf("Name() = %q, want sqlite", got)
	}
	if got := (Driver{}).Dialect().Name(); got != "sqlite" {
		t.Errorf("Dialect().Name() = %q, want sqlite", got)
	}
	d, ok := db.Lookup("sqlite")
	if !ok {
		t.Fatal("driver sqlite is not registered")
	}
	if _, isDriver := d.(Driver); !isDriver {
		t.Errorf("registered driver is %T, want sqlite.Driver", d)
	}
}

func TestDSN(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path     string
		readOnly bool
		want     string
	}{
		{"/tmp/a.db", false, "file:/tmp/a.db?_pragma=foreign_keys%281%29&mode=rw"},
		{"/tmp/a.db", true, "file:/tmp/a.db?_pragma=foreign_keys%281%29&_pragma=query_only%281%29&mode=ro"},
		{"/tmp/my data?#.db", false, "file:/tmp/my%20data%3F%23.db?_pragma=foreign_keys%281%29&mode=rw"},
	} {
		if got := dsn(tc.path, tc.readOnly); got != tc.want {
			t.Errorf("dsn(%q, %v) = %q, want %q", tc.path, tc.readOnly, got, tc.want)
		}
	}
	want := "file:/tmp/a.db?_pragma=foreign_keys%281%29&_pragma=query_only%281%29&mode=ro&_pragma=busy_timeout%285000%29"
	if got := roDSN("/tmp/a.db"); got != want {
		t.Errorf("roDSN = %q, want %q", got, want)
	}
}

func TestOpenMissingFileIsNotCreated(t *testing.T) {
	t.Parallel()
	for _, ro := range []bool{false, true} {
		p := filepath.Join(t.TempDir(), "missing.db")
		_, err := db.Open(context.Background(), db.Config{Driver: "sqlite", Path: p, ReadOnly: ro})
		if err == nil || err.Error() != "sqlite: file not found: "+p {
			t.Errorf("read-only %v: error %v, want sqlite: file not found: %s", ro, err, p)
		}
		if _, statErr := os.Stat(p); !errors.Is(statErr, fs.ErrNotExist) {
			t.Errorf("read-only %v: %s exists after the failed open (stat: %v)", ro, p, statErr)
		}
	}
}

func TestOpenDirectoryIsNotAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := Driver{}.Open(context.Background(), db.Config{Path: dir})
	if err == nil || err.Error() != "sqlite: not a file: "+dir {
		t.Errorf("error %v, want sqlite: not a file: %s", err, dir)
	}
}

func TestOpenNotADatabase(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "notes.db")
	if err := os.WriteFile(p, []byte(strings.Repeat("not a database at all ", 50)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Driver{}.Open(context.Background(), db.Config{Path: p})
	if err == nil || !strings.Contains(err.Error(), "not a database") {
		t.Errorf("error %v, want a 'not a database' error", err)
	}
}

func TestOpenCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Driver{}.Open(ctx, db.Config{Path: seedPath(t, "seed.db")})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want context.Canceled", err)
	}
}

func TestOpenPathWithSpaces(t *testing.T) {
	t.Parallel()
	// The seed helper cannot create such a name itself: it passes the raw path to the engine.
	src := seedPath(t, "seed.db")
	p := filepath.Join(filepath.Dir(src), "my data#.db")
	if err := os.Rename(src, p); err != nil {
		t.Fatal(err)
	}
	c := openPath(t, p, true)
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q, want 5", got)
	}
	if got := c.ServerInfo().Database; got != "my data#.db" {
		t.Errorf("Database = %q, want the file base name", got)
	}
}

func TestServerInfo(t *testing.T) {
	t.Parallel()
	for _, ro := range []bool{false, true} {
		info := openSeed(t, ro).ServerInfo()
		if info.Product != "SQLite" || info.Database != "seed.db" || info.User != "" || info.ReadOnly != ro {
			t.Errorf("ServerInfo() = %+v, want Product SQLite, Database seed.db, no user, ReadOnly %v", info, ro)
		}
		if !strings.HasPrefix(info.Version, "3.") || strings.Count(info.Version, ".") != 2 {
			t.Errorf("Version = %q, want 3.x.y", info.Version)
		}
	}
}

func TestReadOnlyRejectsWrites(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	ctx := context.Background()
	for _, stmt := range []string{
		"DELETE FROM teams",
		"INSERT INTO teams (id, name) VALUES (6, 'Team 6')",
	} {
		_, err := c.Exec(ctx, stmt)
		if err == nil || !strings.Contains(err.Error(), "readonly") {
			t.Errorf("%s: error %v, want one containing readonly", stmt, err)
		}
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q after rejected writes, want 5", got)
	}
}

func TestReadOnlyTransactionStaysReadOnly(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM users"); err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Errorf("DELETE in a transaction: error %v, want readonly", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "1" {
		t.Errorf("query_only = %q after a transaction, want 1", got)
	}
	if got := scalar(t, c, "SELECT count(*) FROM users"); got != "100" {
		t.Errorf("count(users) = %q, want 100", got)
	}
}

func TestReadWriteSession(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	if got := scalar(t, c, "PRAGMA foreign_keys"); got != "1" {
		t.Errorf("foreign_keys = %q, want 1", got)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "0" {
		t.Errorf("query_only = %q, want 0", got)
	}
	res, err := c.Exec(ctx, "DELETE FROM events WHERE kind = ?", "login")
	if err != nil {
		t.Fatal(err)
	}
	if res.RowsAffected != 2500 {
		t.Errorf("RowsAffected = %d, want 2500", res.RowsAffected)
	}
	if _, err := c.Exec(ctx, "INSERT INTO orders (user_id, total, status, created_at) VALUES (999, 1, 'new', '2026-01-01')"); err == nil {
		t.Error("an order for a missing user was accepted: foreign keys are off")
	}
	if _, err := c.Exec(ctx, "NOT SQL"); err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Errorf("syntax error: %v, want an error prefixed with sqlite:", err)
	}
}

func TestTransactions(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()

	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tx.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6'), (7, 'Team 7')")
	if err != nil || res.RowsAffected != 2 {
		t.Fatalf("insert in tx: %+v, %v", res, err)
	}
	if got := scalar(t, tx, "SELECT count(*) FROM teams"); got != "7" {
		t.Errorf("count inside tx = %q, want 7", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count after rollback = %q, want 5", got)
	}

	tx, err = c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6')"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "BROKEN"); err == nil {
		t.Error("syntax error in tx accepted")
	}
	if _, err := tx.Query(ctx, "BROKEN"); err == nil {
		t.Error("syntax error in tx query accepted")
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "6" {
		t.Errorf("count after commit = %q, want 6", got)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.BeginTx(cctx, false); !errors.Is(err, context.Canceled) {
		t.Errorf("BeginTx with a cancelled context: %v, want context.Canceled", err)
	}
}

func TestReadOnlyTransactionRefusesChainedWrites(t *testing.T) {
	t.Parallel()
	const breakout = "SELECT * FROM users WHERE (1=1); PRAGMA query_only = 0; DELETE FROM order_items; DELETE FROM users; COMMIT; SELECT (1\n) LIMIT 10"
	for _, ro := range []bool{false, true} {
		p := seedPath(t, "seed.db")
		c := openPath(t, p, ro)
		ctx := context.Background()
		items := scalar(t, c, "SELECT count(*) FROM order_items")
		tx, err := c.BeginTx(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := tx.Query(ctx, breakout); err == nil {
			_ = r.Close()
			t.Errorf("readOnly conn %v: chained writes in a read-only transaction succeeded", ro)
		}
		_ = tx.Rollback()
		fresh := openPath(t, p, false)
		if got := scalar(t, fresh, "SELECT count(*) FROM users"); got != "100" {
			t.Errorf("readOnly conn %v: count(users) = %q after the breakout, want 100", ro, got)
		}
		if got := scalar(t, fresh, "SELECT count(*) FROM order_items"); got != items {
			t.Errorf("readOnly conn %v: count(order_items) = %q after the breakout, want %s", ro, got, items)
		}
		if !ro {
			if _, err := c.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6')"); err != nil {
				t.Errorf("INSERT after the refused breakout: %v", err)
			}
		}
	}
}

// attachTargets are the files an ATTACH chain tries to open writable: the open file itself, a
// mode=rw URI of it, and a mode=rwc URI that would create a new file next to it.
func attachTargets(p string) map[string]string {
	dir := filepath.Dir(p)
	return map[string]string{
		"path":    p,
		"rw URI":  "file:" + filepath.ToSlash(p) + "?mode=rw",
		"rwc URI": "file:" + filepath.ToSlash(filepath.Join(dir, "created.db")) + "?mode=rwc",
	}
}

// attachChains close the read-only transaction, turn query_only off, attach a target (%s) and
// delete through the alias (S-03-01, review of attempt 2); "attach only" skips the PRAGMA, so
// the ATTACH itself must be refused.
var attachChains = map[string]string{
	"full chain":  "SELECT * FROM users WHERE (1=1); COMMIT; PRAGMA query_only = 0; ATTACH '%s' AS w; DELETE FROM w.order_items; SELECT (1\n) LIMIT 10",
	"attach only": "SELECT * FROM users WHERE (1=1); ATTACH '%s' AS w; DELETE FROM w.order_items; SELECT (1\n) LIMIT 10",
}

func TestReadOnlyTransactionRefusesAttach(t *testing.T) {
	t.Parallel()
	for _, ro := range []bool{false, true} {
		for label, chain := range attachChains {
			for _, name := range []string{"path", "rw URI", "rwc URI"} {
				t.Run(fmt.Sprintf("readOnly=%v/%s/%s", ro, label, name), func(t *testing.T) {
					t.Parallel()
					p := seedPath(t, "seed.db")
					target := strings.ReplaceAll(attachTargets(p)[name], "'", "''")
					refuseChain(t, p, ro, fmt.Sprintf(chain, target))
				})
			}
		}
	}
}

func TestReadOnlyTransactionRefusesStateChanges(t *testing.T) {
	t.Parallel()
	for _, chain := range []string{
		"SELECT 1; PRAGMA query_only = 0",
		"SELECT 1; PRAGMA main.query_only = OFF",
		"SELECT 1; CREATE TEMP TABLE leak(x)",
		"SELECT 1; CREATE TEMP VIEW leak AS SELECT 1",
		"SELECT 1; INSERT INTO teams (id, name) VALUES (6, 'Team 6')",
	} {
		t.Run(chain, func(t *testing.T) {
			t.Parallel()
			refuseChain(t, seedPath(t, "seed.db"), false, chain)
		})
	}
}

func TestReadOnlyTransactionStillReads(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for stmt, want := range map[string]string{
		"SELECT count(*) FROM users WHERE upper(email) LIKE 'USER%'":                                       "100",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3) SELECT max(i) FROM n": "3",
		"PRAGMA foreign_keys": "1",
		"PRAGMA busy_timeout": "5000",
	} {
		if got := scalar(t, tx, stmt); got != want {
			t.Errorf("%s = %q, want %s", stmt, got, want)
		}
	}
}

func TestReadOnlyPolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		action msqlite.AuthorizerActionCode
		arg2   string
		want   msqlite.AuthorizerReturnCode
	}{
		{msqlite.AuthSelect, "", msqlite.AuthorizerOK},
		{msqlite.AuthRead, "id", msqlite.AuthorizerOK},
		{msqlite.AuthFunction, "upper", msqlite.AuthorizerOK},
		{msqlite.AuthRecursive, "", msqlite.AuthorizerOK},
		{msqlite.AuthTransaction, "", msqlite.AuthorizerOK},
		{msqlite.AuthPragma, "", msqlite.AuthorizerOK},
		{msqlite.AuthPragma, "0", msqlite.AuthorizerDeny},
		{msqlite.AuthAttach, "", msqlite.AuthorizerDeny},
		{msqlite.AuthDetach, "", msqlite.AuthorizerDeny},
		{msqlite.AuthInsert, "", msqlite.AuthorizerDeny},
		{msqlite.AuthUpdate, "name", msqlite.AuthorizerDeny},
		{msqlite.AuthDelete, "", msqlite.AuthorizerDeny},
		{msqlite.AuthCreateTempTable, "", msqlite.AuthorizerDeny},
		{msqlite.AuthSavepoint, "x", msqlite.AuthorizerDeny},
	} {
		if got := readOnlyPolicy(tc.action, "", tc.arg2, "", ""); got != tc.want {
			t.Errorf("readOnlyPolicy(%d, arg2 %q) = %d, want %d", tc.action, tc.arg2, got, tc.want)
		}
	}
}

// refuseChain runs chain in a read-only transaction of a connection to p and checks that it
// fails, wrote nothing, created no file and left no state for the next read-only transaction.
func refuseChain(t *testing.T, p string, ro bool, chain string) {
	t.Helper()
	c := openPath(t, p, ro)
	ctx := context.Background()
	items := scalar(t, c, "SELECT count(*) FROM order_items")
	tx, err := c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := tx.Query(ctx, chain); err == nil {
		_ = r.Close()
		t.Error("chain in a read-only transaction succeeded")
	} else if !strings.Contains(err.Error(), "not authorized") {
		t.Errorf("chain error = %v, want the engine's not authorized", err)
	}
	_ = tx.Rollback()
	fresh := openPath(t, p, false)
	if got := scalar(t, fresh, "SELECT count(*) FROM order_items"); got != items {
		t.Errorf("count(order_items) = %q after the chain, want %s", got, items)
	}
	if got := scalar(t, fresh, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q after the chain, want 5", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "created.db")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the chain created a file: %v", err)
	}
	assertCleanReadOnlyTx(t, c)
}

// assertCleanReadOnlyTx checks that the next read-only transaction starts with query_only on,
// no attached database and no write possible.
func assertCleanReadOnlyTx(t *testing.T, c *Conn) {
	t.Helper()
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if got := scalar(t, tx, "SELECT query_only FROM pragma_query_only"); got != "1" {
		t.Errorf("next read-only transaction has query_only = %s, want 1", got)
	}
	if got := scalar(t, tx, "SELECT count(*) FROM pragma_database_list WHERE name NOT IN ('main', 'temp')"); got != "0" {
		t.Errorf("next read-only transaction has %s attached databases, want 0", got)
	}
	if got := scalar(t, tx, "SELECT count(*) FROM sqlite_temp_schema"); got != "0" {
		t.Errorf("next read-only transaction sees %s temp objects, want 0", got)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM order_items"); err == nil {
		t.Error("DELETE in the next read-only transaction succeeded")
	}
}

func TestReadWriteTransactionUsesWritableHandle(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM events WHERE kind = 'view'"); err != nil {
		t.Errorf("DELETE in a read-write transaction: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tx, err = c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if got := scalar(t, tx, "SELECT count(*) FROM events WHERE kind = 'view'"); got != "0" {
		t.Errorf("read-only transaction sees %s view events after the commit, want 0", got)
	}
}

func TestReadOnlyTransactionOnReadWriteConn(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM teams"); err == nil {
		t.Error("DELETE in a read-only transaction succeeded")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
		t.Errorf("second Rollback: %v, want sql.ErrTxDone", err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q, want 5", got)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "0" {
		t.Errorf("query_only = %q after the read-only transaction, want 0", got)
	}
	tx, err = c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "DELETE FROM events WHERE kind = 'view'"); err != nil {
		t.Errorf("write after a committed read-only transaction: %v", err)
	}
}
