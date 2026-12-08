package conn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in       string
		driver   string
		shown    string
		name     string
		password string
		sslmode  string
	}{
		{"postgres://app:s3cr3t-Pw@db.example.test:5433/app?sslmode=require", "postgres", "app@db.example.test:5433/app", "postgres://app:***@db.example.test:5433/app?sslmode=require", "s3cr3t-Pw", "require"},
		{"postgresql://app@localhost/app", "postgres", "app@localhost:5432/app", "postgresql://app@localhost/app", "", ""},
		{"mysql://root:pw-123@127.0.0.1:3307/shop", "mysql", "root@127.0.0.1:3307/shop", "mysql://root:***@127.0.0.1:3307/shop", "pw-123", ""},
		{"mariadb://root@localhost/shop", "mysql", "root@localhost:3306/shop", "mariadb://root@localhost/shop", "", ""},
		{"sqlite:///var/data/app.db", "sqlite", "/var/data/app.db", "sqlite:///var/data/app.db", "", ""},
		{"./notes.sqlite3", "sqlite", "./notes.sqlite3", "./notes.sqlite3", "", ""},
		{"postgres://u@[::1]:5432/db", "postgres", "u@::1:5432/db", "postgres://u@[::1]:5432/db", "", ""},
		{"postgres://u:p%40ss@h/db", "postgres", "u@h:5432/db", "postgres://u:***@h/db", "p@ss", ""},
		{"sqlite:///C:/data/a.db", "sqlite", "C:/data/a.db", "sqlite:///C:/data/a.db", "", ""},
		{"DATA.SQLITE3", "sqlite", "DATA.SQLITE3", "DATA.SQLITE3", "", ""},
		{"x.DB", "sqlite", "x.DB", "x.DB", "", ""},
		{"Postgres://h", "postgres", "h:5432", "Postgres://h", "", ""},
	}
	for _, tc := range tests {
		got, err := ParseTarget(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got.Conn.Driver != tc.driver || got.Conn.Target() != tc.shown || got.Conn.Name != tc.name ||
			got.Password != tc.password || got.Conn.SSLMode != tc.sslmode || !got.Conn.Temporary {
			t.Errorf("%s: got %+v password %q", tc.in, got.Conn, got.Password)
		}
		if tc.password != "" && (strings.Contains(got.Conn.Target(), tc.password) || strings.Contains(got.Conn.Name, tc.password)) {
			t.Errorf("%s: password leaks into %q / %q", tc.in, got.Conn.Target(), got.Conn.Name)
		}
	}
}

func TestParseTargetParams(t *testing.T) {
	t.Parallel()
	got, err := ParseTarget("mysql://u@h/d?charset=utf8&sslmode=skip")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Conn.Params, map[string]string{"charset": "utf8"}) || got.Conn.SSLMode != "skip" {
		t.Errorf("params %v sslmode %q", got.Conn.Params, got.Conn.SSLMode)
	}
}

func TestParseTargetErrors(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"oracle://x":                     `unsupported URL scheme "oracle" (use postgres, mysql, mariadb or sqlite)`,
		"./notes.txt":                    `"./notes.txt" is not a URL or a SQLite file (.db, .sqlite, .sqlite3)`,
		"postgres:/app:topsecret@h/db":   `"***@h/db" is not a URL or a SQLite file (.db, .sqlite, .sqlite3)`,
		"a@b:topsecret@h/db":             `"***@h/db" is not a URL or a SQLite file (.db, .sqlite, .sqlite3)`,
		"postgres://u:topsecret@h:x/d":   "invalid URL",
		"postgres://u:topsecret@h:0/d":   "invalid URL: port must be a number from 1 to 65535",
		"postgres://u:topsecret@h:99999": "invalid URL: port must be a number from 1 to 65535",
	}
	for in, want := range tests {
		_, err := ParseTarget(in)
		if err == nil || err.Error() != want {
			t.Errorf("%s: error %v, want %q", in, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "topsecret") {
			t.Errorf("%s: error leaks the password", in)
		}
	}
}

func TestMaskURL(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"postgres://app:s3cr3t@db:5433/app?sslmode=require": "postgres://app:***@db:5433/app?sslmode=require",
		"postgres://app@db/app":                             "postgres://app@db/app",
		"postgres://db/app@x:y":                             "postgres://db/app@x:y",
		"postgres://db":                                     "postgres://db",
		"postgres://:pw@db":                                 "postgres://:***@db",
		"postgres://a:b@c@db/x":                             "postgres://a:***@db/x",
		"./a.db":                                            "./a.db",
	}
	for in, want := range tests {
		if got := MaskURL(in); got != want {
			t.Errorf("MaskURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedact(t *testing.T) {
	t.Parallel()
	in := "failed: s3cr3t then s3cr3t at postgres://app:s3cr3t@h/db and mysql://root:other@h"
	want := "failed: *** then *** at postgres://app:***@h/db and mysql://root:***@h"
	if got := Redact(in, "s3cr3t", ""); got != want {
		t.Errorf("got %q", got)
	}
	if got := Redact("nothing to hide", ""); got != "nothing to hide" {
		t.Errorf("empty secret changed text: %q", got)
	}
	if got := Redact("abcd abc", "abc", "abcd"); got != "*** ***" {
		t.Errorf("longest secret first: %q", got)
	}
}

func TestRedactError(t *testing.T) {
	t.Parallel()
	base := errors.New("auth failed for hunter2")
	err := RedactError(base, "hunter2")
	if err.Error() != "auth failed for ***" {
		t.Errorf("got %q", err.Error())
	}
	if !errors.Is(err, base) {
		t.Error("errors.Is lost")
	}
	if RedactError(nil, "x") != nil {
		t.Error("nil error must stay nil")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	ok := Connection{Name: "a", Driver: "postgres", Host: "h"}
	tests := []struct {
		mut   func(*Connection)
		field string
		msg   string
	}{
		{func(c *Connection) { c.Name = "" }, "name", "name is required"},
		{func(c *Connection) { c.Name = "-x" }, "name", `name must start with a letter or digit and use only letters, digits, ".", "_" or "-" (max 64)`},
		{func(c *Connection) { c.Name = strings.Repeat("a", 65) }, "name", `name must start with a letter or digit and use only letters, digits, ".", "_" or "-" (max 64)`},
		{func(c *Connection) { c.Driver = "oracle" }, "driver", "driver must be postgres, mysql or sqlite"},
		{func(c *Connection) { c.Host = "" }, "host", "host is required"},
		{func(c *Connection) { c.Port = -1 }, "port", "port must be a number from 1 to 65535"},
		{func(c *Connection) { c.Port = 65536 }, "port", "port must be a number from 1 to 65535"},
		{func(c *Connection) { c.Driver, c.Path = "sqlite", "" }, "path", "file is required"},
		{func(c *Connection) { c.Color = "red" }, "color", "color must be #RRGGBB"},
	}
	for _, tc := range tests {
		c := ok
		tc.mut(&c)
		err := Validate(c)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != tc.field || fe.Error() != tc.msg {
			t.Errorf("got %v, want %s: %s", err, tc.field, tc.msg)
		}
	}
	for _, c := range []Connection{ok, {Name: "a.b_c-1", Driver: "mysql", Host: "h", Port: 65535, Color: "#a1B2c3"}, {Name: "n", Driver: "sqlite", Path: "x.db"}} {
		if err := Validate(c); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestTargetAndFlags(t *testing.T) {
	t.Parallel()
	if got := (Connection{Driver: "mysql", Host: "h"}).Target(); got != "h:3306" {
		t.Errorf("got %q", got)
	}
	if got := (Connection{Driver: "postgres", Host: "h", Port: 1, User: "u", Database: "d"}).Target(); got != "u@h:1/d" {
		t.Errorf("got %q", got)
	}
	for _, tc := range []struct {
		ro, prod bool
		want     string
	}{{false, false, ""}, {true, false, "RO"}, {false, true, "PROD"}, {true, true, "RO,PROD"}} {
		if got := (Connection{ReadOnly: tc.ro, Production: tc.prod}).Flags(); got != tc.want {
			t.Errorf("flags %v/%v = %q", tc.ro, tc.prod, got)
		}
	}
	if DefaultPort("sqlite") != 0 || DefaultPort("postgres") != 5432 {
		t.Error("default ports")
	}
}

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "connections.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"[[connection]]\nname = \"x\nz":                         "connections.toml: line 2: ",
		"[[connection]]\nname = \"a\"\ndriver = \"postgres\"\n": `connections.toml: connection "a": host is required`,
		"[[connection]]\nfoo = 1\n":                             `connections.toml: connection "": name is required`,
		"[[connection]]\nname=\"a\"\ndriver=\"sqlite\"\npath=\"p\"\n[[connection]]\nname=\"a\"\ndriver=\"sqlite\"\npath=\"q\"": `connections.toml: duplicate connection name "a"`,
	}
	for in, want := range tests {
		_, _, err := Load(write(t, in))
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: error %v, want prefix %q", in, err, want)
		}
	}
}

func TestLoadMissingAndUnreadable(t *testing.T) {
	t.Parallel()
	s, w, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || w != nil || len(s.List()) != 0 {
		t.Errorf("missing file: %v %v", err, w)
	}
	if _, _, err := Load(t.TempDir()); err == nil {
		t.Error("reading a directory must fail")
	}
}

func TestLoadUnknownKeyWarning(t *testing.T) {
	t.Parallel()
	_, w, err := Load(write(t, "[[connection]]\nname=\"a\"\ndriver=\"sqlite\"\npath=\"p\"\nzeta=1\nalpha=2\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`connections.toml: connection "a": unknown key "alpha" ignored`,
		`connections.toml: connection "a": unknown key "zeta" ignored`,
	}
	if !reflect.DeepEqual(w, want) {
		t.Errorf("warnings %v", w)
	}
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "sub", "connections.toml")
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	full := Connection{
		Name: "full", Driver: "postgres", Host: "h", Port: 5433, User: "u", Database: "d", SSLMode: "require",
		PasswordCommand: "pass show x", Params: map[string]string{"application_name": "v"},
		ReadOnly: true, Production: true, Color: "#ff0000",
		SSH: map[string]any{"host": "bastion", "port": int64(22), "nested": map[string]any{"k": "v"}},
	}
	lite := Connection{Name: "lite", Driver: "sqlite", Path: "~/a.db"}
	for _, c := range []Connection{full, lite} {
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(strings.ToLower(string(data)), "password =") {
		t.Errorf("file holds a password key:\n%s", data)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 && filepath.Separator == '/' {
		t.Errorf("mode %v", fi.Mode())
	}
	back, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := back.List(); !reflect.DeepEqual(got, []Connection{full, lite}) {
		t.Errorf("round trip changed:\n%+v\n%+v", got, []Connection{full, lite})
	}
}

func TestStoreMutations(t *testing.T) {
	t.Parallel()
	s, _, _ := Load(filepath.Join(t.TempDir(), "c.toml"))
	a := Connection{Name: "a", Driver: "sqlite", Path: "a.db", Params: map[string]string{"k": "v"}}
	b := Connection{Name: "b", Driver: "sqlite", Path: "b.db"}
	if err := s.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(b); err != nil {
		t.Fatal(err)
	}
	err := s.Add(a)
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "name" || err.Error() != `a connection named "a" already exists` {
		t.Errorf("duplicate add: %v", err)
	}
	if err := s.Add(Connection{Name: "bad"}); err == nil {
		t.Error("invalid add accepted")
	}
	got, ok := s.Get("a")
	if !ok || got.Path != "a.db" {
		t.Fatalf("get: %+v", got)
	}
	got.Params["k"] = "changed"
	if again, _ := s.Get("a"); again.Params["k"] != "v" {
		t.Error("Get exposes internal map")
	}
	if _, ok := s.Get("zzz"); ok {
		t.Error("unknown connection found")
	}
	// rename to a name used by another fails, to its own name succeeds
	if err := s.Update("a", Connection{Name: "b", Driver: "sqlite", Path: "x"}); err == nil {
		t.Error("rename onto existing accepted")
	}
	if err := s.Update("a", Connection{Name: "a", Driver: "sqlite", Path: "new.db"}); err != nil {
		t.Error(err)
	}
	if err := s.Update("a", Connection{Name: "c", Driver: "sqlite", Path: "new.db"}); err != nil {
		t.Error(err)
	}
	if err := s.Update("a", Connection{Name: "c", Driver: "sqlite", Path: "new.db"}); !errors.Is(err, ErrUnknownConnection) {
		t.Errorf("update unknown: %v", err)
	}
	if err := s.Update("c", Connection{}); err == nil {
		t.Error("invalid update accepted")
	}
	names := []string{}
	for _, c := range s.List() {
		names = append(names, c.Name)
	}
	if !reflect.DeepEqual(names, []string{"c", "b"}) {
		t.Errorf("order %v", names)
	}
	if err := s.Remove("c"); err != nil {
		t.Error(err)
	}
	err = s.Remove("c")
	if !errors.Is(err, ErrUnknownConnection) || err.Error() != `unknown connection "c"` {
		t.Errorf("remove unknown: %v", err)
	}
	if _, err := s.Lookup("c"); !errors.Is(err, ErrUnknownConnection) || err.Error() != `unknown connection "c"` {
		t.Errorf("lookup: %v", err)
	}
	if c, err := s.Lookup("b"); err != nil || c.Name != "b" {
		t.Errorf("lookup b: %v", err)
	}
}

func TestSaveFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Store{path: filepath.Join(blocker, "connections.toml")}
	if err := s.Save(); err == nil {
		t.Error("save under a file must fail")
	}
}

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestExpand(t *testing.T) {
	t.Parallel()
	lookup := env(map[string]string{"SET": "val", "EMPTY": ""})
	tests := []struct{ in, want string }{
		{"${UNSET:-def}", "def"},
		{"${SET:-def}", "val"},
		{"${EMPTY:-def}", ""},
		{"${SET}", "val"},
		{"a$$b", "a$b"},
		{"$$${SET}", "$val"},
		{"cost $5 $", "cost $5 $"},
		{"${UNSET:-}", ""},
		{"x${SET}y${SET}", "xvalyval"},
	}
	for _, tc := range tests {
		got, err := expand(tc.in, lookup)
		if err != nil || got != tc.want {
			t.Errorf("expand(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for in, want := range map[string]string{
		"${UNSET}":    "environment variable UNSET is not set",
		"${A${B}}":    `invalid variable reference "${A${B}"`,
		"${A:-${B}}":  `invalid variable reference "${A:-${B}"`,
		"${bad name}": `invalid variable reference "${bad name}"`,
		"${}":         `invalid variable reference "${}"`,
		"${SET":       `unclosed variable reference in "${SET"`,
	} {
		if _, err := expand(in, lookup); err == nil || err.Error() != want {
			t.Errorf("expand(%q): %v, want %q", in, err, want)
		}
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()
	r := Resolver{
		LookupEnv: env(map[string]string{"U": "report", "P": "hidden"}),
		HomeDir:   func() (string, error) { return "/home/x", nil },
	}
	c := Connection{
		Name: "prod", Driver: "mysql", Host: "${H:-10.0.0.5}", User: "${U}", Database: "shop",
		Params: map[string]string{"k": "${P}"}, SSH: map[string]any{"host": "b"},
	}
	res, err := r.Resolve(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	cfg := res.Config
	if cfg.Host != "10.0.0.5" || cfg.User != "report" || cfg.Port != 3306 || cfg.Params["k"] != "hidden" ||
		cfg.Name != "prod" || cfg.Driver != "mysql" || cfg.Database != "shop" || res.PasswordKnown {
		t.Errorf("config %v", cfg)
	}
	// the connection keeps its templates (S-02-07)
	if c.User != "${U}" || c.Params["k"] != "${P}" {
		t.Errorf("resolve modified the connection: %+v", c)
	}
	path := filepath.Join(t.TempDir(), "c.toml")
	s, _, _ := Load(path)
	if err := s.Add(c); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Resolve(context.Background(), s.List()[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `user = "${U}"`) || strings.Contains(string(data), "hidden") {
		t.Errorf("file after resolve:\n%s", data)
	}
}

func TestResolveErrorsAndPaths(t *testing.T) {
	r := Resolver{LookupEnv: env(nil), HomeDir: func() (string, error) { return "/home/x", nil }}
	_, err := r.Resolve(context.Background(), Connection{Name: "p", Driver: "mysql", Host: "h", User: "${U}"})
	if err == nil || err.Error() != `connection "p": environment variable U is not set` {
		t.Errorf("got %v", err)
	}
	_, err = r.Resolve(context.Background(), Connection{Name: "p", Driver: "mysql", Host: "h", Params: map[string]string{"k": "${Z}"}})
	if err == nil || !strings.Contains(err.Error(), "Z is not set") {
		t.Errorf("params: %v", err)
	}
	res, err := r.Resolve(context.Background(), Connection{Name: "n", Driver: "sqlite", Path: "~/data/n.db", ReadOnly: true})
	if err != nil || res.Config.Path != filepath.Join("/home/x", "data/n.db") || !res.PasswordKnown || !res.Config.ReadOnly || res.Config.Port != 0 {
		t.Errorf("sqlite: %v %v", res, err)
	}
	// a temporary connection is not expanded
	res, err = r.Resolve(context.Background(), Connection{Name: "t", Driver: "sqlite", Path: "${X}.db", Temporary: true})
	if err != nil || res.Config.Path != "${X}.db" {
		t.Errorf("temporary: %v %v", res, err)
	}
	bad := Resolver{HomeDir: func() (string, error) { return "", errors.New("no home") }}
	if _, err := bad.Resolve(context.Background(), Connection{Name: "n", Driver: "sqlite", Path: "~/a.db"}); err == nil {
		t.Error("missing home accepted")
	}
	// nil functions fall back to the process
	t.Setenv("VANITAS_TEST_HOST", "from-env")
	res, err = Resolver{}.Resolve(context.Background(), Connection{Name: "e", Driver: "postgres", Host: "${VANITAS_TEST_HOST}"})
	if err != nil || res.Config.Host != "from-env" || res.Config.Port != 5432 {
		t.Errorf("default resolver: %v %v", res, err)
	}
	if home, herr := os.UserHomeDir(); herr == nil {
		res, err = Resolver{}.Resolve(context.Background(), Connection{Name: "h", Driver: "sqlite", Path: "~/a.db"})
		if err != nil || res.Config.Path != filepath.Join(home, "a.db") {
			t.Errorf("default home: %v %v", res, err)
		}
	}
}
