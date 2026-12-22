package sqlcomplete

import (
	"reflect"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// QA edge cases for T-05-04, derived from the spec's Context and Suggest rules.

type qaCase struct {
	marked string
	want   []string
}

func TestQAScopesAliasesAndQuotedQualifiers(t *testing.T) {
	t.Parallel()
	users := columns("id", "team_id", "email", "name", "balance", "external_id", "profile", "avatar", "created_at")
	orders := columns("id", "user_id", "total", "status", "created_at")
	for _, tc := range []qaCase{
		{"SELECT users.| FROM users WHERE id = 1", users},
		{"SELECT * FROM users AS u WHERE u.|", users},
		{"SELECT * FROM users u JOIN orders o ON o.|", orders},
		{"SELECT * FROM users u WHERE EXISTS (SELECT 1 FROM orders u WHERE u.|)", orders},
		{"SELECT * FROM users u WHERE EXISTS (SELECT 1 FROM orders o WHERE o.user_id = u.|)", users},
		{"SELECT u.| -- x\nFROM users u", users},
		{"SELECT * FROM users /* x */ u WHERE u.|", users},
		{"DELETE FROM users u WHERE u.|", users},
		{"SELECT * FROM users u, orders o WHERE u.|", users},
		{"SELECT \"users\".| FROM users", users},
		{"SELECT u.em| FROM users u", columns("email")},
		{"SELECT * FROM users u WHERE u.em|", columns("email")},
	} {
		if got := listed(suggest(t, tc.marked, seed(), dialect.Postgres())); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Suggest(%q) = %q, want %q", tc.marked, got, tc.want)
		}
	}
}

func TestQAQuotedMixedCaseTable(t *testing.T) {
	t.Parallel()
	cat := seed()
	quoted := Ref{"public", "Users"}
	cat.Objects["public"] = append(cat.Objects["public"], Object{quoted, "table"})
	cat.Columns[quoted] = []string{"Id"}
	for _, tc := range []qaCase{
		{"SELECT \"Users\".| FROM \"Users\"", []string{"Id:column"}},
		{"SELECT u.| FROM \"Users\" u", []string{"Id:column"}},
	} {
		if got := listed(suggest(t, tc.marked, cat, dialect.Postgres())); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Suggest(%q) = %q, want %q", tc.marked, got, tc.want)
		}
	}
}

func TestQAMissingForAJoinedAlias(t *testing.T) {
	t.Parallel()
	objectsOnly := seed()
	objectsOnly.Columns = nil
	got := Missing(at(t, "SELECT * FROM users u JOIN teams t ON t.|", "postgres"), objectsOnly)
	want := []Ref{{"public", "teams"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Missing = %v, want %v", got, want)
	}
}

func TestQAAtAcceptsTheCursorAfterAQuotedQualifier(t *testing.T) {
	t.Parallel()
	c := at(t, "SELECT \"users\".| FROM users", "postgres")
	if !reflect.DeepEqual(c.Qualifier, []string{"users"}) || c.Prefix != "" {
		t.Errorf("Context = %+v, want qualifier [users] and no prefix", c)
	}
}
