package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := execute(BuildInfo{}, args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestConnectionsLifecycle(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)

	code, out, _ := runCLI(t, "connections", "list")
	if code != 0 || !strings.HasPrefix(out, "No saved connections.") {
		t.Fatalf("empty list: %d %q", code, out)
	}
	code, out, _ = runCLI(t, "connections", "add", "pg", "postgres://app:s3cr3t-Pw@db:5432/app", "--production", "--password-command", "echo x")
	if code != 0 || out != "saved pg\n" {
		t.Fatalf("add: %d %q", code, out)
	}
	code, out, _ = runCLI(t, "connections", "list")
	if code != 0 || strings.Contains(out, "s3cr3t-Pw") || !strings.Contains(out, "app@db:5432/app  PROD") {
		t.Fatalf("list: %d %q", code, out)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "connections.toml"))
	if strings.Contains(string(data), "s3cr3t-Pw") || !strings.Contains(string(data), `password_command = "echo x"`) {
		t.Fatalf("file: %s", data)
	}
	if code, _, e := runCLI(t, "connections", "add", "pg", "./x.db"); code != 1 || !strings.Contains(e, "already exists") {
		t.Fatalf("duplicate: %d %q", code, e)
	}
	if code, _, e := runCLI(t, "connections", "add", "x", "nonsense"); code != 1 || !strings.Contains(e, "not a URL") {
		t.Fatalf("bad target: %d %q", code, e)
	}
	code, out, _ = runCLI(t, "connections", "remove", "pg")
	if code != 0 || out != "removed pg\n" {
		t.Fatalf("remove: %d %q", code, out)
	}
	if code, _, e := runCLI(t, "connections", "remove", "pg"); code != 1 || !strings.Contains(e, `unknown connection "pg"`) {
		t.Fatalf("remove unknown: %d %q", code, e)
	}
}

func TestConnectionsWarnings(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom"))
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)
	_, _, e := runCLI(t, "connections", "add", "pg", "postgres://app:pw@db/app")
	if !strings.Contains(e, "keyring unavailable: the password was not saved") {
		t.Fatalf("add warning: %q", e)
	}
	code, _, e := runCLI(t, "connections", "remove", "pg")
	if code != 0 || !strings.Contains(e, "the stored password could not be removed") {
		t.Fatalf("remove warning: %d %q", code, e)
	}
}

func TestConnectionsBadFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "connections.toml"), []byte("[[connection]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list"}, {"add", "a", "./a.db"}, {"remove", "a"}} {
		if code, _, e := runCLI(t, append([]string{"connections"}, args...)...); code != 1 || e == "" {
			t.Errorf("%v: %d %q", args, code, e)
		}
	}
}

func TestConnectionsUnknownKeyWarning(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)
	doc := "[[connection]]\nname = \"a\"\ndriver = \"sqlite\"\npath = \"a.db\"\nbogus = 1\n"
	if err := os.WriteFile(filepath.Join(dir, "connections.toml"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, e := runCLI(t, "connections", "list")
	if code != 0 || !strings.Contains(e, `unknown key "bogus"`) {
		t.Fatalf("%d %q", code, e)
	}
}
