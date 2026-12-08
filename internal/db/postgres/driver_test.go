package postgres

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestRegistered(t *testing.T) {
	t.Parallel()
	d, ok := db.Lookup("postgres")
	if !ok || d.Name() != "postgres" {
		t.Fatalf("driver not registered: %v %v", d, ok)
	}
	if got := d.Dialect().Name(); got != "postgres" {
		t.Errorf("dialect = %q", got)
	}
}

func TestStripVersion(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"16.4":                       "16.4",
		"16.4 (Debian 16.4-1.pgdg1)": "16.4",
		" 12.0 ":                     "12.0",
		"":                           "",
	} {
		if got := stripVersion(in); got != want {
			t.Errorf("stripVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKindOf(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]db.Kind{
		"int2": db.KindInteger, "int4": db.KindInteger, "int8": db.KindInteger, "oid": db.KindInteger,
		"float4": db.KindFloat, "float8": db.KindFloat, "numeric": db.KindDecimal, "bool": db.KindBool,
		"date": db.KindDate, "time": db.KindTime, "timetz": db.KindTime,
		"timestamp": db.KindTimestamp, "timestamptz": db.KindTimestamp,
		"json": db.KindJSON, "jsonb": db.KindJSON, "uuid": db.KindUUID, "bytea": db.KindBinary,
		"text": db.KindText, "varchar": db.KindText, "bpchar": db.KindText, "name": db.KindText, "char": db.KindText,
		"interval": db.KindOther, "oid 99999": db.KindOther,
	} {
		if got := kindOf(name); got != want {
			t.Errorf("kindOf(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestTypeName(t *testing.T) {
	t.Parallel()
	tm := pgtype.NewMap()
	if got := typeName(tm, 23); got != "int4" {
		t.Errorf("typeName(23) = %q", got)
	}
	if got := typeName(tm, 4000000); got != "oid 4000000" {
		t.Errorf("typeName(unknown) = %q", got)
	}
}

func TestToValue(t *testing.T) {
	t.Parallel()
	if v := toValue(25, nil); !v.Null {
		t.Errorf("nil should be NULL: %+v", v)
	}
	if v := toValue(25, []byte("a b")); v.Null || v.Text != "a b" || v.Bytes != nil {
		t.Errorf("text: %+v", v)
	}
	if v := toValue(oidBool, []byte("t")); v.Text != "true" {
		t.Errorf("bool t: %+v", v)
	}
	if v := toValue(oidBool, []byte("f")); v.Text != "false" {
		t.Errorf("bool f: %+v", v)
	}
	src := []byte{1, 2}
	v := toValue(oidBytea, src)
	src[0] = 9
	if len(v.Bytes) != 2 || v.Bytes[0] != 1 {
		t.Errorf("bytea must be copied: %+v", v)
	}
	if v := toValue(oidBytea, []byte{}); v.Null || v.Bytes == nil || len(v.Bytes) != 0 {
		t.Errorf("empty bytea must stay apart from NULL: %+v", v)
	}
}

func TestBuildConfig(t *testing.T) {
	t.Parallel()
	const secret = "s3cr'et pw"
	cfg := db.Config{Host: "db.example.test", User: "app", Password: secret, Params: map[string]string{"application_name": "vanitas"}}
	pc, err := buildConfig(cfg, "app")
	if err != nil {
		t.Fatal(err)
	}
	cc := pc.ConnConfig
	if cc.Host != "db.example.test" || cc.Port != 5432 || cc.User != "app" || cc.Database != "app" {
		t.Errorf("config = %s %d %s %s", cc.Host, cc.Port, cc.User, cc.Database)
	}
	if cc.Password != secret {
		t.Error("password not set on the config")
	}
	// sslmode=prefer: TLS first with one clear-text fallback.
	if cc.TLSConfig == nil || len(cc.Fallbacks) != 1 || cc.Fallbacks[0].TLSConfig != nil {
		t.Errorf("sslmode default is not prefer: tls=%v fallbacks=%d", cc.TLSConfig, len(cc.Fallbacks))
	}
	if cc.ConnectTimeout.Seconds() != 10 {
		t.Errorf("connect timeout = %v", cc.ConnectTimeout)
	}
	if cc.RuntimeParams["application_name"] != "vanitas" {
		t.Errorf("params not passed: %v", cc.RuntimeParams)
	}
	if _, ok := cc.RuntimeParams[readOnlyParam]; ok {
		t.Error("read-only param set on a read-write config")
	}
}

func TestBuildConfigReadOnlyAndSSL(t *testing.T) {
	t.Parallel()
	pc, err := buildConfig(db.Config{
		Host: "h", Port: 6543, SSLMode: "disable", ReadOnly: true,
		Params: map[string]string{readOnlyParam: "off"},
	}, "x")
	if err != nil {
		t.Fatal(err)
	}
	cc := pc.ConnConfig
	if cc.RuntimeParams[readOnlyParam] != "on" {
		t.Errorf("read-only must win over params: %v", cc.RuntimeParams)
	}
	if cc.TLSConfig != nil || cc.Port != 6543 {
		t.Errorf("sslmode=disable / port: tls=%v port=%d", cc.TLSConfig, cc.Port)
	}
}

func TestBuildConfigInvalid(t *testing.T) {
	t.Parallel()
	_, err := buildConfig(db.Config{Host: "h", SSLMode: "bogus", Password: "pw-123"}, "x")
	if err == nil {
		t.Fatal("expected an error for an invalid sslmode")
	}
	if strings.Contains(err.Error(), "pw-123") {
		t.Errorf("error leaks the password: %v", err)
	}
}

func TestDSNHasNoPassword(t *testing.T) {
	t.Parallel()
	s := dsn(db.Config{Host: "h", User: "u", Password: "pw-123"}, "d")
	if strings.Contains(s, "pw-123") || strings.Contains(s, "password") {
		t.Errorf("dsn carries the password: %s", s)
	}
	if !strings.Contains(s, "host='h'") || !strings.Contains(s, "user='u'") || !strings.Contains(s, "sslmode='prefer'") {
		t.Errorf("dsn = %s", s)
	}
	if s := dsn(db.Config{}, "d"); strings.Contains(s, "user=") || !strings.Contains(s, "host='localhost'") {
		t.Errorf("defaults: %s", s)
	}
}

func TestQuoteValue(t *testing.T) {
	t.Parallel()
	if got := quoteValue(`a'b\c`); got != `'a\'b\\c'` {
		t.Errorf("quoteValue = %s", got)
	}
}

func TestWrapErr(t *testing.T) {
	t.Parallel()
	if wrapErr(nil, true) != nil {
		t.Error("nil must stay nil")
	}
	for _, code := range []string{"28P01", "28000"} {
		err := wrapErr(&pgconn.PgError{Code: code, Message: "no way"}, false)
		if !errors.Is(err, db.ErrAuth) || !strings.Contains(err.Error(), "no way") {
			t.Errorf("code %s: %v", code, err)
		}
	}
	if err := wrapErr(&pgconn.PgError{Code: "42P01", Message: "missing"}, false); errors.Is(err, db.ErrAuth) {
		t.Errorf("42P01 must not be an auth error: %v", err)
	}
	other := fmt.Errorf("a password is required")
	if !errors.Is(wrapErr(other, true), db.ErrAuth) {
		t.Error("missing password failure must be an auth error")
	}
	if errors.Is(wrapErr(other, false), db.ErrAuth) {
		t.Error("with a password set it is not an auth error")
	}
	if errors.Is(wrapErr(fmt.Errorf("connection refused"), true), db.ErrAuth) {
		t.Error("connection refused is not an auth error")
	}
}

func TestActionAndKindMaps(t *testing.T) {
	t.Parallel()
	if actionWords["c"] != "CASCADE" || actionWords["n"] != "SET NULL" || actionWords["a"] != "NO ACTION" ||
		actionWords["r"] != "RESTRICT" || actionWords["d"] != "SET DEFAULT" {
		t.Errorf("actionWords = %v", actionWords)
	}
	if constraintKinds["p"] != db.ConstraintPrimaryKey || constraintKinds["f"] != db.ConstraintForeignKey ||
		constraintKinds["u"] != db.ConstraintUnique || constraintKinds["c"] != db.ConstraintCheck {
		t.Errorf("constraintKinds = %v", constraintKinds)
	}
}
