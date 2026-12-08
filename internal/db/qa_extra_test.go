package db_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// QA (T-02-02): Go-syntax formatting must not print the password (S-02-02).
func TestQAConfigGoSyntaxDoesNotLeakPassword(t *testing.T) {
	t.Parallel()
	const pw = "s3cr3t-Pw"
	cfg := db.Config{Name: "dev", Driver: "postgres", Password: pw}
	for _, out := range []string{fmt.Sprintf("%#v", cfg), fmt.Sprintf("%#v", &cfg)} {
		if strings.Contains(out, pw) {
			t.Errorf("password leaked by %%#v: %s", out)
		}
	}
}

// QA (T-02-02): Drivers() must return the full list sorted.
func TestQADriversFullListSorted(t *testing.T) {
	t.Parallel()
	names := db.Drivers()
	if !sort.StringsAreSorted(names) {
		t.Errorf("Drivers() not sorted: %v", names)
	}
}
