package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestDDLTableWithIndexes(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	create := scalar(t, c, "SELECT sql FROM sqlite_schema WHERE name = 'users'")
	got, err := c.Introspector().DDL(context.Background(), ref("users"))
	if err != nil {
		t.Fatal(err)
	}
	want := create + ";\n\nCREATE INDEX idx_users_name ON users(name);"
	if got != want {
		t.Errorf("DDL(users) =\n%s\nwant\n%s", got, want)
	}
}

func TestDDLView(t *testing.T) {
	t.Parallel()
	got, err := openSeed(t, true).Introspector().DDL(context.Background(), ref("active_users"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "CREATE VIEW active_users AS") || !strings.HasSuffix(got, ";") || strings.Contains(got, "\n\n") {
		t.Errorf("DDL(active_users) = %q", got)
	}
}

func TestDDLErrors(t *testing.T) {
	t.Parallel()
	in := openSeed(t, true).Introspector()
	ctx := context.Background()
	if _, err := in.DDL(ctx, ref("nosuch")); !errors.Is(err, db.ErrObjectNotFound) {
		t.Errorf("DDL(nosuch) = %v, want ErrObjectNotFound", err)
	}
	// A trigger or index name is not a table or view.
	if _, err := in.DDL(ctx, ref("idx_users_name")); !errors.Is(err, db.ErrObjectNotFound) {
		t.Errorf("DDL(index) = %v, want ErrObjectNotFound", err)
	}
	if _, err := in.DDL(ctx, db.ObjectRef{Database: "main", Schema: "other", Name: "users"}); !errors.Is(err, errNotMain) {
		t.Errorf("DDL(other schema) = %v, want errNotMain", err)
	}
}

func TestDDLOnClosedConnection(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	in := c.Introspector()
	_ = c.Close()
	if _, err := in.DDL(context.Background(), ref("users")); err == nil {
		t.Error("DDL on a closed connection succeeded")
	}
}
