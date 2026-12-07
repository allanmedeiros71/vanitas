package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

// No error or output of the connections command may show the password (S-02-03, S-02-04).
func TestConnectionsOutputNeverShowsPassword(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)
	const pw = "s3cr3t-Pw"

	if code, out, e := runCLI(t, "connections", "add", "pg", "postgres://app:"+pw+"@db:5432/app", "--password-command", "echo x"); code != 0 {
		t.Fatalf("add: %d %q %q", code, out, e)
	}
	bad := [][]string{
		{"connections", "add", "pg", "postgres://app:" + pw + "@db/app"},
		{"connections", "add", "x", "postgres://app:" + pw + "@h:abc/db"},
		{"connections", "add", "x", "postgres://app:" + pw + "@[::1/db"},
		{"connections", "add", "x", "ftp://app:" + pw + "@h/db"},
		{"connections", "add", "x", "postgres:/app:" + pw + "@h/db"},
	}
	for _, args := range bad {
		code, out, e := runCLI(t, args...)
		if code != 1 {
			t.Errorf("%v: exit %d, want 1", args, code)
		}
		if strings.Contains(out+e, pw) {
			t.Errorf("%v: output shows the password: %q %q", args, out, e)
		}
	}
	code, out, e := runCLI(t, "connections", "list")
	if code != 0 || strings.Contains(out+e, pw) {
		t.Errorf("list: %d %q %q", code, out, e)
	}
}

// The password goes to the keyring and the saved command is the one that resolves.
func TestConnectionsAddKeepsBothPasswordAndCommand(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("VANITAS_CONFIG_DIR", dir)
	if code, _, e := runCLI(t, "connections", "add", "pg", "postgres://app:s3cr3t-Pw@db/app", "--password-command", "printf cmd-Pw"); code != 0 {
		t.Fatalf("add: %d %q", code, e)
	}
	got, err := conn.Keyring{}.Get("pg")
	if err != nil || got != "s3cr3t-Pw" {
		t.Fatalf("keyring = %q, %v", got, err)
	}
	s, _, err := conn.Load(filepath.Join(dir, "connections.toml"))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := s.Get("pg")
	if !ok {
		t.Fatal("pg not saved")
	}
	res, err := conn.Resolver{Secrets: conn.Keyring{}}.Resolve(t.Context(), c)
	if err != nil || res.Config.Password != "cmd-Pw" {
		t.Fatalf("resolved %q, %v; want the command output", res.Config.Password, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "connections.toml"))
	if strings.Contains(string(data), "s3cr3t-Pw") {
		t.Fatalf("file holds the password: %s", data)
	}
}
