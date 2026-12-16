package db

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
)

// Config is everything a driver needs to open a connection.
type Config struct {
	Name     string
	Driver   string
	Host     string
	Port     int
	User     string
	Password string
	Database string
	SSLMode  string
	Path     string
	Params   map[string]string
	ReadOnly bool
}

const masked = "***"

func maskIfSet(s string) string {
	if s == "" {
		return ""
	}
	return masked
}

// maskedParams hides values of parameters whose key suggests a secret.
func (c Config) maskedParams() string {
	keys := make([]string, 0, len(c.Params))
	for k := range c.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := c.Params[k]
		lk := strings.ToLower(k)
		if strings.Contains(lk, "pass") || strings.Contains(lk, "secret") || strings.Contains(lk, "token") {
			v = maskIfSet(v)
		}
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, ",")
}

// String shows every field with the password replaced by ***.
func (c Config) String() string {
	return fmt.Sprintf("Config{Name:%s Driver:%s Host:%s Port:%d User:%s Password:%s Database:%s SSLMode:%s Path:%s Params:[%s] ReadOnly:%t}",
		c.Name, c.Driver, c.Host, c.Port, c.User, maskIfSet(c.Password), c.Database, c.SSLMode, c.Path, c.maskedParams(), c.ReadOnly)
}

// GoString implements fmt.GoStringer so %#v never prints the password.
func (c Config) GoString() string {
	return c.String()
}

// Format implements fmt.Formatter so every verb and flag prints the masked form.
func (c Config) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprint(f, c.String())
}

// LogValue implements slog.LogValuer so a Config never logs its password.
func (c Config) LogValue() slog.Value {
	return slog.StringValue(c.String())
}

// Kind is the generic type of a column, independent of the database.
type Kind int

// Generic column kinds.
const (
	KindText Kind = iota
	KindInteger
	KindFloat
	KindDecimal
	KindBool
	KindDate
	KindTime
	KindTimestamp
	KindJSON
	KindUUID
	KindBinary
	KindOther
)

// Column describes a result column.
type Column struct {
	Name     string
	DBType   string
	Kind     Kind
	Nullable bool
}

// Value is one cell. Text is the server's text form; Bytes is set only for binary data.
type Value struct {
	Null  bool
	Text  string
	Bytes []byte
}

// ObjectKind is the kind of a schema object.
type ObjectKind string

// Schema object kinds.
const (
	ObjectTable     ObjectKind = "table"
	ObjectView      ObjectKind = "view"
	ObjectFunction  ObjectKind = "function"
	ObjectProcedure ObjectKind = "procedure"
	ObjectSequence  ObjectKind = "sequence"
	ObjectTrigger   ObjectKind = "trigger"
)

// Object is a named schema object.
type Object struct {
	Database string
	Schema   string
	Name     string
	Kind     ObjectKind
}

// ObjectRef identifies an object for introspection.
type ObjectRef struct {
	Database string
	Schema   string
	Name     string
}

// String returns schema.name.
func (r ObjectRef) String() string { return r.Schema + "." + r.Name }

// ColumnInfo describes a table column.
type ColumnInfo struct {
	Name     string
	Position int
	DBType   string
	Nullable bool
	Default  *string
	Comment  string // the column's comment; empty when none
}

// ForeignKey describes a foreign key constraint.
type ForeignKey struct {
	Name       string
	Columns    []string
	RefSchema  string
	RefTable   string
	RefColumns []string
	OnUpdate   string
	OnDelete   string
}

// Index describes a table index.
type Index struct {
	Name    string
	Columns []string
	Unique  bool
	Primary bool
}

// ConstraintKind is the kind of a table constraint.
type ConstraintKind string

// Constraint kinds.
const (
	ConstraintPrimaryKey ConstraintKind = "primary_key"
	ConstraintUnique     ConstraintKind = "unique"
	ConstraintForeignKey ConstraintKind = "foreign_key"
	ConstraintCheck      ConstraintKind = "check"
)

// Constraint describes a table constraint.
type Constraint struct {
	Name       string
	Kind       ConstraintKind
	Columns    []string
	Definition string
}

// ServerInfo describes the connected server.
type ServerInfo struct {
	Product  string
	Version  string
	Database string
	User     string
	ReadOnly bool
}

// ExecResult is the outcome of a statement that returns no rows.
type ExecResult struct {
	RowsAffected int64
}
