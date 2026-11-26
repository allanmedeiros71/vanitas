package db_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

type fakeDriver struct{ name string }

func (f fakeDriver) Name() string { return f.name }
func (f fakeDriver) Open(_ context.Context, cfg db.Config) (db.Conn, error) {
	return nil, fmt.Errorf("opened %s", cfg.Name)
}
func (f fakeDriver) Dialect() dialect.Dialect { return dialect.SQLite() }

func TestFormatBytes(t *testing.T) {
	t.Parallel()
	tests := map[int]string{
		0:              "<bytes 0 B>",
		1023:           "<bytes 1023 B>",
		1024:           "<bytes 1.0 KB>",
		1234:           "<bytes 1.2 KB>",
		1048576:        "<bytes 1.0 MB>",
		1610612736:     "<bytes 1.5 GB>",
		1073741824:     "<bytes 1.0 GB>",
		1048575:        "<bytes 1024.0 KB>",
		5 * 1073741824: "<bytes 5.0 GB>",
	}
	for n, want := range tests {
		if got := db.FormatBytes(n); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestValueDisplay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    db.Value
		want string
	}{
		{"null", db.Value{Null: true}, "NULL"},
		{"null wins over text", db.Value{Null: true, Text: "x"}, "NULL"},
		{"empty text", db.Value{}, ""},
		{"text", db.Value{Text: "hello"}, "hello"},
		{"binary", db.Value{Bytes: make([]byte, 1234)}, "<bytes 1.2 KB>"},
		{"empty binary", db.Value{Bytes: []byte{}}, "<bytes 0 B>"},
	}
	for _, tc := range tests {
		if got := tc.v.Display(); got != tc.want {
			t.Errorf("%s: Display() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestKindString(t *testing.T) {
	t.Parallel()
	want := []string{
		"text", "integer", "float", "decimal", "bool", "date", "time",
		"timestamp", "json", "uuid", "binary", "other",
	}
	for i, w := range want {
		if got := db.Kind(i).String(); got != w {
			t.Errorf("Kind(%d) = %q, want %q", i, got, w)
		}
	}
	if db.Kind(99).String() != "other" || db.Kind(-1).String() != "other" {
		t.Error("out-of-range kind should be other")
	}
}

func TestObjectRefString(t *testing.T) {
	t.Parallel()
	if got := (db.ObjectRef{Database: "d", Schema: "public", Name: "users"}).String(); got != "public.users" {
		t.Errorf("got %q", got)
	}
}

func TestConfigMasksPassword(t *testing.T) {
	t.Parallel()
	const pw = "s3cr3t-Pw"
	cfg := db.Config{
		Name: "dev", Driver: "postgres", Host: "h", Port: 5432, User: "u", Password: pw,
		Database: "d", Params: map[string]string{"password": pw, "b": "2", "a": "1"},
	}
	outs := []string{fmt.Sprint(cfg), fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), cfg.String()}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("connecting", "cfg", cfg)
	outs = append(outs, buf.String())
	for _, o := range outs {
		if strings.Contains(o, pw) {
			t.Errorf("password leaked in %q", o)
		}
		if !strings.Contains(o, "***") {
			t.Errorf("no mask in %q", o)
		}
	}
	if !strings.Contains(cfg.String(), "a=1,b=2,password=***") {
		t.Errorf("params not sorted/masked: %s", cfg)
	}
	if !strings.Contains(cfg.String(), "Host:h Port:5432 User:u") {
		t.Errorf("other fields missing: %s", cfg)
	}
}

func TestConfigEmptyPasswordStaysEmpty(t *testing.T) {
	t.Parallel()
	s := db.Config{Driver: "sqlite", Params: map[string]string{"token": ""}}.String()
	if strings.Contains(s, "***") {
		t.Errorf("empty password masked: %s", s)
	}
}

// The registry is global: these tests run sequentially and use distinct names.
func TestRegistry(t *testing.T) {
	db.Register("zz-b", fakeDriver{"zz-b"})
	db.Register("zz-a", fakeDriver{"zz-a"})

	if d, ok := db.Lookup("zz-a"); !ok || d.Name() != "zz-a" {
		t.Errorf("Lookup failed: %v %v", d, ok)
	}
	if _, ok := db.Lookup("zz-missing"); ok {
		t.Error("Lookup found a missing driver")
	}
	names := db.Drivers()
	var mine []string
	for _, n := range names {
		if strings.HasPrefix(n, "zz-") {
			mine = append(mine, n)
		}
	}
	if !reflect.DeepEqual(mine, []string{"zz-a", "zz-b"}) {
		t.Errorf("Drivers() = %v", names)
	}

	_, err := db.Open(context.Background(), db.Config{Driver: "zz-nope"})
	if !errors.Is(err, db.ErrUnknownDriver) {
		t.Errorf("Open unknown: %v", err)
	}
	_, err = db.Open(context.Background(), db.Config{Driver: "zz-a", Name: "x"})
	if err == nil || err.Error() != "opened x" {
		t.Errorf("Open did not delegate: %v", err)
	}

	mustPanic := func(what string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", what)
			}
		}()
		f()
	}
	mustPanic("duplicate", func() { db.Register("zz-a", fakeDriver{"zz-a"}) })
	mustPanic("nil", func() { db.Register("zz-nil", nil) })
}
