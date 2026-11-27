package db_test

import (
	"bytes"
	"fmt"
	"log/slog"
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

func TestConfigFormatterAndSlogHandlersMaskPassword(t *testing.T) {
	t.Parallel()
	const pw = "s3cr3t-Pw"
	cfg := db.Config{Name: "dev", Driver: "postgres", Password: pw}
	for _, v := range []any{cfg, &cfg} {
		for _, verb := range []string{"%d", "%10s", "%-5v", "%+d", "%#x", "%t", "%T%v", "%08.3f"} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, pw) {
				t.Errorf("password leaked by %s: %s", verb, out)
			}
		}
	}
	if out := fmt.Sprintf("%d", cfg); !strings.Contains(out, "Password:***") {
		t.Errorf("expected masked password, got %s", out)
	}
	var jb, tb bytes.Buffer
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "cfg", cfg)
	slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "cfg", &cfg)
	for _, out := range []string{jb.String(), tb.String()} {
		if strings.Contains(out, pw) || !strings.Contains(out, "***") {
			t.Errorf("slog output wrong: %s", out)
		}
	}
}
