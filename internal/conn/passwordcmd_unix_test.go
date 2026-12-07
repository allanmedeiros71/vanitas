//go:build unix

package conn

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunPasswordCommand(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, cmd, want string }{
		{"newline", `printf 'pw\n'`, "pw"},
		{"crlf", `printf 'pw\r\n'`, "pw"},
		{"only one newline", `printf 'pw\n\n'`, "pw\n"},
		{"no newline", `printf pw`, "pw"},
		{"stderr ignored", `echo noise >&2; printf pw`, "pw"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := runPasswordCommand(context.Background(), "c", tc.cmd, 5*time.Second)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestRunPasswordCommandFailure(t *testing.T) {
	t.Parallel()
	_, err := runPasswordCommand(context.Background(), "c", `echo err-secret >&2; echo out-secret; exit 3`, 5*time.Second)
	if err == nil {
		t.Fatal("no error")
	}
	if want := `connection "c": password_command failed: exit status 3`; err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error leaks output: %v", err)
	}
}

func TestRunPasswordCommandTimeout(t *testing.T) {
	t.Parallel()
	start := time.Now()
	_, err := runPasswordCommand(context.Background(), "c", `sleep 5`, 200*time.Millisecond)
	if want := `connection "c": password_command timed out after 200ms`; err == nil || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestRunPasswordCommandEmpty(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{`true`, `printf '\n'`, `printf '\r\n'`} {
		_, err := runPasswordCommand(context.Background(), "c", cmd, 5*time.Second)
		if want := `connection "c": password_command printed an empty password`; err == nil || err.Error() != want {
			t.Errorf("%q: error %v, want %q", cmd, err, want)
		}
	}
}

func TestRunPasswordCommandCapsOutput(t *testing.T) {
	t.Parallel()
	got, err := runPasswordCommand(context.Background(), "c", `head -c 100000 /dev/zero | tr '\0' x`, 5*time.Second)
	if err != nil || len(got) != maxPasswordOutput {
		t.Fatalf("len %d, %v", len(got), err)
	}
}

func TestResolverCommandWinsOverKeyring(t *testing.T) {
	t.Parallel()
	r := Resolver{Secrets: memSecrets{"c": "kr"}}
	res, err := r.Resolve(context.Background(), Connection{Name: "c", Driver: "postgres", Host: "h", PasswordCommand: `printf cmd`})
	if err != nil || res.Config.Password != "cmd" || !res.PasswordKnown {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestResolverCommandErrorStopsResolve(t *testing.T) {
	t.Parallel()
	r := Resolver{Secrets: memSecrets{"c": "kr"}}
	_, err := r.Resolve(context.Background(), Connection{Name: "c", Driver: "postgres", Host: "h", PasswordCommand: `exit 2`})
	if err == nil || !strings.Contains(err.Error(), "exit status 2") {
		t.Fatalf("error %v", err)
	}
}

func TestResolverDefaultTimeout(t *testing.T) {
	t.Parallel()
	// 0 means the 30 s default, so a quick command works
	r := Resolver{}
	res, err := r.Resolve(context.Background(), Connection{Name: "c", Driver: "mysql", Host: "h", PasswordCommand: `printf x`})
	if err != nil || res.Config.Password != "x" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestURLPasswordBeatsCommand(t *testing.T) {
	t.Parallel()
	tg, err := ParseTarget("postgres://u:urlpw@h/db")
	if err != nil {
		t.Fatal(err)
	}
	tg.Conn.PasswordCommand = `exit 9` // would fail if it ran
	res, err := Resolver{}.ResolveTarget(context.Background(), tg)
	if err != nil || res.Config.Password != "urlpw" || !res.PasswordKnown {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestURLQueryNeverBecomesACommand(t *testing.T) {
	t.Parallel()
	tg, err := ParseTarget("postgres://u@h/db?password_command=touch%20/tmp/vanitas-x")
	if err != nil {
		t.Fatal(err)
	}
	if tg.Conn.PasswordCommand != "" {
		t.Fatalf("PasswordCommand = %q", tg.Conn.PasswordCommand)
	}
	res, err := Resolver{}.ResolveTarget(context.Background(), tg)
	if err != nil || res.PasswordKnown || res.Config.Password != "" {
		t.Fatalf("%+v %v", res, err)
	}
}
