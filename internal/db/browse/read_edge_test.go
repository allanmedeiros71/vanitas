package browse_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db/browse"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// A filter ending in a line comment must not swallow the closing parenthesis of ReadPage.
func TestReadPageWhereWithTrailingComment(t *testing.T) {
	c, _ := openSeed(t)
	_, rows, err := browse.ReadPage(context.Background(), c, dialect.SQLite(),
		browse.Query{Object: users, Where: "id = 1 -- x", Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Errorf("rows=%d err=%v, want 1 row and no error", len(rows), err)
	}
	canWrite(t, c)
}

// An ORDER BY column name carrying an injection payload must stay one quoted token: it cannot
// add a statement, so no row is removed. (SQLite may read an unknown double-quoted token as a
// string literal, so the query itself may succeed; the guarantee tested is that nothing is written.)
func TestOrderColumnInjectionIsAnIdentifier(t *testing.T) {
	c, _ := openSeed(t)
	ctx := context.Background()
	payload := `id" DESC; DELETE FROM users --`
	_, _, _ = browse.ReadPage(ctx, c, dialect.SQLite(),
		browse.Query{Object: users, Order: []browse.Order{{Column: payload}}, Limit: 5})
	if n := count(t, c, ""); n != 100 {
		t.Errorf("rows after injected sort = %d, want 100", n)
	}
	canWrite(t, c)
}

// An offset past the last row is an empty page, not an error.
func TestReadPageOffsetPastEnd(t *testing.T) {
	c, _ := openSeed(t)
	cols, rows, err := browse.ReadPage(context.Background(), c, dialect.SQLite(),
		browse.Query{Object: users, Limit: 40, Offset: 500})
	if err != nil || len(rows) != 0 || len(cols) != 9 {
		t.Errorf("cols=%d rows=%d err=%v, want 9 columns, 0 rows, no error", len(cols), len(rows), err)
	}
}

// A page needs a positive limit and an offset that is not negative; the boundaries pass.
func TestReadPageRejectsBadBounds(t *testing.T) {
	c, _ := openSeed(t)
	ctx := context.Background()
	for _, q := range []browse.Query{
		{Object: users, Limit: 0},
		{Object: users, Limit: -1},
		{Object: users, Limit: 5, Offset: -1},
	} {
		if _, _, err := browse.ReadPage(ctx, c, dialect.SQLite(), q); err == nil {
			t.Errorf("limit=%d offset=%d: no error", q.Limit, q.Offset)
		}
	}
	_, rows, err := browse.ReadPage(ctx, c, dialect.SQLite(), browse.Query{Object: users, Limit: 1, Offset: 0})
	if err != nil || len(rows) != 1 {
		t.Errorf("limit=1 offset=0: rows=%d err=%v", len(rows), err)
	}
}

// A blank filter is no filter: the debug line reports filtered=false.
func TestBlankFilterIsNotFiltered(t *testing.T) {
	c, _ := openSeed(t)
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	ctx := context.Background()
	if _, _, err := browse.ReadPage(ctx, c, dialect.SQLite(), browse.Query{Object: users, Where: "  ", Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := browse.Count(ctx, c, dialect.SQLite(), browse.Query{Object: users, Where: "  "}); err != nil {
		t.Fatal(err)
	}
	if _, err := browse.Count(ctx, c, dialect.SQLite(), browse.Query{Object: users, Where: "id = 1"}); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	if got := strings.Count(log, "filtered=false"); got != 2 {
		t.Errorf("filtered=false lines = %d, want 2: %q", got, log)
	}
	if got := strings.Count(log, "filtered=true"); got != 1 {
		t.Errorf("filtered=true lines = %d, want 1: %q", got, log)
	}
}

// A filter that matches nothing counts zero.
func TestCountNoMatches(t *testing.T) {
	c, _ := openSeed(t)
	if n := count(t, c, "id = -1"); n != 0 {
		t.Errorf("Count = %d, want 0", n)
	}
}
