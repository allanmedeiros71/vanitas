package conn

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const testPw = "s3cr3t-Pw"

func TestKeyringRoundTrip(t *testing.T) {
	keyring.MockInit()
	k := Keyring{}
	if _, err := k.Get("a"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("Get on empty = %v, want ErrSecretNotFound", err)
	}
	if err := k.Set("a", testPw); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Get("a"); err != nil || got != testPw {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := k.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := k.Delete("a"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("second Delete = %v, want ErrSecretNotFound", err)
	}
}

func TestKeyringUnavailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom"))
	k := Keyring{}
	for name, err := range map[string]error{
		"get":    func() error { _, err := k.Get("a"); return err }(),
		"set":    k.Set("a", testPw),
		"delete": k.Delete("a"),
	} {
		if !errors.Is(err, ErrKeyringUnavailable) {
			t.Errorf("%s: %v, want ErrKeyringUnavailable", name, err)
		}
		if err != nil && err.Error() != "keyring unavailable: boom" {
			t.Errorf("%s: message %q", name, err)
		}
	}
}

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "connections.toml")
	s, _, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func pgConn(name string) Connection {
	return Connection{Name: name, Driver: "postgres", Host: "h", User: "u", Database: "d"}
}

func TestSaveConnectionKeepsPasswordInKeyring(t *testing.T) {
	keyring.MockInit()
	s, p := newTestStore(t)
	warn, err := SaveConnection(s, Keyring{}, "", pgConn("pg"), testPw)
	if err != nil || warn != "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
	if got, _ := (Keyring{}).Get("pg"); got != testPw {
		t.Errorf("keyring holds %q", got)
	}
	data, _ := os.ReadFile(p)
	if strings.Contains(string(data), testPw) || !strings.Contains(string(data), `name = "pg"`) {
		t.Errorf("file: %s", data)
	}
}

func TestSaveConnectionKeyringUnavailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom"))
	s, p := newTestStore(t)
	warn, err := SaveConnection(s, Keyring{}, "", pgConn("pg"), testPw)
	if err != nil {
		t.Fatal(err)
	}
	if want := "keyring unavailable: the password was not saved and will be asked when connecting"; warn != want {
		t.Errorf("warning %q", warn)
	}
	data, _ := os.ReadFile(p)
	if strings.Contains(string(data), testPw) || !strings.Contains(string(data), `name = "pg"`) {
		t.Errorf("file: %s", data)
	}
}

func TestSaveConnectionNoPasswordNoWarning(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom"))
	s, _ := newTestStore(t)
	if warn, err := SaveConnection(s, Keyring{}, "", pgConn("pg"), ""); err != nil || warn != "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
}

func TestSaveConnectionRenameMovesSecret(t *testing.T) {
	keyring.MockInit()
	s, _ := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", pgConn("old"), testPw); err != nil {
		t.Fatal(err)
	}
	if warn, err := SaveConnection(s, Keyring{}, "old", pgConn("new"), ""); err != nil || warn != "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
	if got, _ := (Keyring{}).Get("new"); got != testPw {
		t.Errorf("new holds %q", got)
	}
	if _, err := (Keyring{}).Get("old"); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("old still there: %v", err)
	}
}

func TestSaveConnectionRenameWithoutSecret(t *testing.T) {
	keyring.MockInit()
	s, _ := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", pgConn("old"), ""); err != nil {
		t.Fatal(err)
	}
	if warn, err := SaveConnection(s, Keyring{}, "old", pgConn("new"), ""); err != nil || warn != "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
}

func TestSaveConnectionRenameKeyringUnavailable(t *testing.T) {
	keyring.MockInit()
	s, _ := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", pgConn("old"), ""); err != nil {
		t.Fatal(err)
	}
	keyring.MockInitWithError(errors.New("boom"))
	warn, err := SaveConnection(s, Keyring{}, "old", pgConn("new"), "")
	if err != nil || warn == "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
}

func TestSaveConnectionErrors(t *testing.T) {
	keyring.MockInit()
	s, _ := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", Connection{Name: "bad"}, testPw); err == nil {
		t.Error("invalid connection accepted")
	}
	if _, err := SaveConnection(s, Keyring{}, "ghost", pgConn("x"), ""); !errors.Is(err, ErrUnknownConnection) {
		t.Errorf("update of unknown: %v", err)
	}
	if _, err := (Keyring{}).Get("bad"); !errors.Is(err, ErrSecretNotFound) {
		t.Error("a rejected connection stored a password")
	}
}

func TestDeleteConnection(t *testing.T) {
	keyring.MockInit()
	s, p := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", pgConn("pg"), testPw); err != nil {
		t.Fatal(err)
	}
	if warn, err := DeleteConnection(s, Keyring{}, "pg"); err != nil || warn != "" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
	if _, err := (Keyring{}).Get("pg"); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("password kept: %v", err)
	}
	if data, _ := os.ReadFile(p); strings.Contains(string(data), "pg") {
		t.Errorf("file: %s", data)
	}
	if _, err := DeleteConnection(s, Keyring{}, "pg"); !errors.Is(err, ErrUnknownConnection) {
		t.Errorf("second delete: %v", err)
	}
}

func TestDeleteConnectionKeyringUnavailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom"))
	s, p := newTestStore(t)
	if _, err := SaveConnection(s, Keyring{}, "", pgConn("pg"), ""); err != nil {
		t.Fatal(err)
	}
	warn, err := DeleteConnection(s, Keyring{}, "pg")
	if err != nil || warn != "keyring unavailable: the stored password could not be removed" {
		t.Fatalf("warn=%q err=%v", warn, err)
	}
	if data, _ := os.ReadFile(p); strings.Contains(string(data), "pg") {
		t.Errorf("entry kept: %s", data)
	}
}
