package db_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// QA (T-02-02): no formatting verb may print the password (S-02-02).
func TestQAConfigAnyVerbDoesNotLeakPassword(t *testing.T) {
	t.Parallel()
	const pw = "s3cr3t-Pw"
	cfg := db.Config{Name: "dev", Driver: "postgres", Password: pw}
	for _, verb := range []string{"%d", "%s", "%q", "%x", "%+v", "%#v", "%v"} {
		out := fmt.Sprintf(verb, cfg)
		if strings.Contains(out, pw) {
			t.Errorf("password leaked by %s: %s", verb, out)
		}
	}
}
