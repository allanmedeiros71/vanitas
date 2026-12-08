package mysql

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	drv "github.com/go-sql-driver/mysql"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestParseVersion(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, product, version string }{
		{"8.4.3", "MySQL", "8.4.3"},
		{"8.0.36-0ubuntu0.22.04.1", "MySQL", "8.0.36-0ubuntu0.22.04.1"},
		{"11.4.3-MariaDB-ubu2404", "MariaDB", "11.4.3"},
		{"5.5.5-10.6.12-MariaDB-log", "MariaDB", "10.6.12"},
		{" 10.11.2-MariaDB ", "MariaDB", "10.11.2"},
	}
	for _, tc := range tests {
		product, version := parseVersion(tc.in)
		if product != tc.product || version != tc.version {
			t.Errorf("parseVersion(%q) = %q, %q; want %q, %q", tc.in, product, version, tc.product, tc.version)
		}
	}
}

func TestKindOf(t *testing.T) {
	t.Parallel()
	tests := map[string]db.Kind{
		"int": db.KindInteger, "bigint": db.KindInteger, "tinyint": db.KindInteger, "smallint": db.KindInteger,
		"mediumint": db.KindInteger, "year": db.KindInteger, "unsigned bigint": db.KindInteger,
		"decimal": db.KindDecimal, "float": db.KindFloat, "double": db.KindFloat,
		"date": db.KindDate, "datetime": db.KindTimestamp, "timestamp": db.KindTimestamp, "time": db.KindTime,
		"json": db.KindJSON, "blob": db.KindBinary, "tinyblob": db.KindBinary, "mediumblob": db.KindBinary,
		"longblob": db.KindBinary, "binary": db.KindBinary, "varbinary": db.KindBinary,
		"bit": db.KindOther, "varchar": db.KindText, "text": db.KindText, "char": db.KindText, "enum": db.KindText,
	}
	for name, want := range tests {
		if got := kindOf(name); got != want {
			t.Errorf("kindOf(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestStripDisplayWidth(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"int(11)":          "int",
		"int(11) unsigned": "int unsigned",
		"bigint(20)":       "bigint",
		"smallint(6)":      "smallint",
		"mediumint(9)":     "mediumint",
		"tinyint(1)":       "tinyint(1)",
		"int":              "int",
		"varchar(120)":     "varchar(120)",
		"decimal(12,2)":    "decimal(12,2)",
		"point(11)":        "point(11)",
	}
	for in, want := range tests {
		if got := stripDisplayWidth(in); got != want {
			t.Errorf("stripDisplayWidth(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildConfig(t *testing.T) {
	t.Parallel()
	const pw = "s3cret-Pw"
	base := db.Config{Host: "db.test", Port: 3307, User: "app", Password: pw, Database: "app"}
	mc := buildConfig(base)
	if mc.Net != "tcp" || mc.Addr != "db.test:3307" || mc.User != "app" || mc.DBName != "app" || mc.Passwd != pw {
		t.Errorf("config = %+v", mc)
	}
	if mc.ParseTime || mc.Timeout != 10*time.Second {
		t.Errorf("ParseTime=%v Timeout=%v", mc.ParseTime, mc.Timeout)
	}
	if mc.TLSConfig != "preferred" {
		t.Errorf("default TLSConfig = %q, want preferred", mc.TLSConfig)
	}
	if _, ok := mc.Params[readOnlyParam]; ok {
		t.Errorf("read-only param set on a read-write config: %v", mc.Params)
	}
	for k, v := range mc.Params {
		if strings.Contains(k, pw) || strings.Contains(v, pw) {
			t.Errorf("password in param %s=%s", k, v)
		}
	}
	if s := mc.Addr + mc.User + mc.DBName + fmt.Sprint(mc.Params); strings.Contains(s, pw) {
		t.Errorf("password in %q", s)
	}
}

func TestBuildConfigDefaultsAndReadOnly(t *testing.T) {
	t.Parallel()
	mc := buildConfig(db.Config{ReadOnly: true, Params: map[string]string{"charset": "utf8mb4"}})
	if mc.Addr != "localhost:3306" || mc.DBName != "" {
		t.Errorf("Addr=%q DBName=%q", mc.Addr, mc.DBName)
	}
	if mc.Params[readOnlyParam] != "1" || mc.Params["charset"] != "utf8mb4" {
		t.Errorf("Params = %v", mc.Params)
	}
}

func TestBuildConfigTLS(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"false", "skip-verify", "true"} {
		mc := buildConfig(db.Config{Params: map[string]string{"tls": mode}})
		if mc.TLSConfig != mode {
			t.Errorf("tls=%s: TLSConfig = %q", mode, mc.TLSConfig)
		}
		if _, ok := mc.Params["tls"]; ok {
			t.Errorf("tls=%s leaked into session params %v", mode, mc.Params)
		}
	}
}

func TestWrapErr(t *testing.T) {
	t.Parallel()
	if wrapErr(nil) != nil {
		t.Error("wrapErr(nil) != nil")
	}
	for _, n := range []uint16{1044, 1045} {
		err := wrapErr(&drv.MySQLError{Number: n, SQLState: [5]byte{'2', '8', '0', '0', '0'}, Message: "Access denied"})
		if !errors.Is(err, db.ErrAuth) || !strings.Contains(err.Error(), fmt.Sprint(n)) {
			t.Errorf("error %d = %v", n, err)
		}
	}
	other := wrapErr(&drv.MySQLError{Number: 1792, Message: "read only"})
	if errors.Is(other, db.ErrAuth) || !strings.Contains(other.Error(), "1792") {
		t.Errorf("1792 error = %v", other)
	}
	if err := wrapErr(errors.New("boom")); errors.Is(err, db.ErrAuth) || err.Error() != "mysql: boom" {
		t.Errorf("plain error = %v", err)
	}
}

func TestToValue(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 1, 1, 1, 10, 0, 0, time.UTC)
	tests := []struct {
		name   string
		in     any
		binary bool
		want   db.Value
	}{
		{"null", nil, false, db.Value{Null: true}},
		{"null binary", nil, true, db.Value{Null: true}},
		{"text", []byte("87.50"), false, db.Value{Text: "87.50"}},
		{"empty text", []byte{}, false, db.Value{}},
		{"binary", []byte{1, 2}, true, db.Value{Bytes: []byte{1, 2}}},
		{"empty binary", []byte{}, true, db.Value{Bytes: []byte{}}},
		{"string", "x", false, db.Value{Text: "x"}},
		{"int", int64(7), false, db.Value{Text: "7"}},
		{"time", ts, false, db.Value{Text: "2026-01-01 01:10:00"}},
	}
	for _, tc := range tests {
		got := toValue(tc.in, tc.binary)
		if got.Null != tc.want.Null || got.Text != tc.want.Text || string(got.Bytes) != string(tc.want.Bytes) ||
			(got.Bytes == nil) != (tc.want.Bytes == nil) {
			t.Errorf("%s: toValue = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	src := []byte{9}
	v := toValue(src, true)
	src[0] = 0
	if v.Bytes[0] != 9 {
		t.Error("binary value aliases the driver buffer")
	}
}

func TestDriverIdentity(t *testing.T) {
	t.Parallel()
	d, ok := db.Lookup("mysql")
	if !ok {
		t.Fatal("mysql driver not registered")
	}
	if d.Name() != "mysql" || d.Dialect().Name() != "mysql" {
		t.Errorf("name=%q dialect=%v", d.Name(), d.Dialect())
	}
}
