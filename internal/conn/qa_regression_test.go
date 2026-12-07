package conn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A password given as a URL query parameter must neither show in the connection name
// nor be written to connections.toml (S-02-01, S-02-04).
func TestQueryPasswordIsNotSavedOrShown(t *testing.T) {
	t.Parallel()
	const secret = "s3cr3t-Pw"
	tg, err := ParseTarget("postgres://app@db.example.test/app?password=" + secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tg.Conn.Name, secret) {
		t.Errorf("name shows the query password: %q", tg.Conn.Name)
	}
	path := filepath.Join(t.TempDir(), "connections.toml")
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := tg.Conn
	c.Name = "notes"
	c.Temporary = false
	if err := s.Add(c); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) || strings.Contains(string(data), "password") {
		t.Errorf("saved file holds the query password:\n%s", data)
	}
}
