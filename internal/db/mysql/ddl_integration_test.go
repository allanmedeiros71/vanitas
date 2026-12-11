//go:build integration

package mysql_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestDDLOnClosedConnection(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		c := open(t, s, nil)
		in := c.Introspector()
		_ = c.Close()
		if _, err := in.DDL(context.Background(), ref("app", "orders")); err == nil {
			t.Error("DDL on a closed connection succeeded")
		}
	})
}

func TestDDL(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		in := open(t, s, nil).Introspector()
		table, err := in.DDL(ctx, ref("app", "orders"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(table, "CREATE TABLE `orders`") || !strings.Contains(table, "orders_status_check") ||
			!strings.HasSuffix(table, ";") {
			t.Errorf("DDL(orders) = %s", table)
		}
		view, err := in.DDL(ctx, ref("app", "active_users"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(view, "VIEW") || !strings.Contains(view, "`active_users`") ||
			strings.Contains(view, "DEFINER=") || !strings.HasSuffix(view, ";") {
			t.Errorf("DDL(active_users) = %s", view)
		}
		if _, err := in.DDL(ctx, ref("app", "nosuch")); !errors.Is(err, db.ErrObjectNotFound) {
			t.Errorf("DDL(nosuch) = %v, want ErrObjectNotFound", err)
		}
	})
}
