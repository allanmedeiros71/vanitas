package conn

import (
	"strings"
	"testing"
)

// A password in a URL whose host is an IPv6 literal must be masked in the name and
// never reach the shown target (S-02-04).
func TestParseTargetIPv6WithPassword(t *testing.T) {
	t.Parallel()
	const secret = "s3cr3t"
	tg, err := ParseTarget("postgres://u:" + secret + "@[::1]:5432/db")
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgres://u:***@[::1]:5432/db"; tg.Conn.Name != want {
		t.Errorf("Name = %q, want %q", tg.Conn.Name, want)
	}
	if tg.Conn.Host != "::1" || tg.Conn.Port != 5432 {
		t.Errorf("host/port = %q/%d", tg.Conn.Host, tg.Conn.Port)
	}
	if tg.Password != secret {
		t.Errorf("Password = %q, want %q", tg.Password, secret)
	}
	if strings.Contains(tg.Conn.Target(), secret) || strings.Contains(tg.Conn.Name, secret) {
		t.Errorf("password shown: target %q name %q", tg.Conn.Target(), tg.Conn.Name)
	}
}
