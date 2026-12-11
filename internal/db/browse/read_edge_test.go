package browse_test

import (
	"context"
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

// A filter that matches nothing counts zero.
func TestCountNoMatches(t *testing.T) {
	c, _ := openSeed(t)
	if n := count(t, c, "id = -1"); n != 0 {
		t.Errorf("Count = %d, want 0", n)
	}
}
