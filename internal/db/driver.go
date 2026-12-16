// Package db defines the driver-neutral database API and the driver registry.
package db

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// ErrUnknownDriver is returned by Open when no driver has the requested name.
var ErrUnknownDriver = errors.New("unknown driver")

// ErrAuth is wrapped by drivers (with %w) when authentication fails.
var ErrAuth = errors.New("authentication failed")

// ErrObjectNotFound is wrapped by drivers (with %w) when a reference names no table or view.
var ErrObjectNotFound = errors.New("object not found")

// Driver opens connections to one kind of database.
type Driver interface {
	// Name is "postgres", "mysql" or "sqlite".
	Name() string
	// Open connects using cfg.
	Open(ctx context.Context, cfg Config) (Conn, error)
	// Dialect returns the SQL dialect of the database.
	Dialect() dialect.Dialect
}

// Conn is an open connection.
type Conn interface {
	// Query runs a statement and streams its rows.
	Query(ctx context.Context, sql string, args ...any) (Rows, error)
	// Exec runs a statement that returns no rows.
	Exec(ctx context.Context, sql string, args ...any) (ExecResult, error)
	// BeginTx starts a transaction.
	BeginTx(ctx context.Context, readOnly bool) (Tx, error)
	// Introspector returns the catalog reader.
	Introspector() Introspector
	// ServerInfo describes the server.
	ServerInfo() ServerInfo
	// Close closes the connection.
	Close() error
}

// MultiDatabaseConn is implemented by connections that reach other databases of the server
// through separate sessions (PostgreSQL). BeginTxIn starts a transaction on database; ""
// means the connected database.
type MultiDatabaseConn interface {
	BeginTxIn(ctx context.Context, database string, readOnly bool) (Tx, error)
}

// Tx is a transaction.
type Tx interface {
	// Query runs a statement in the transaction and streams its rows.
	Query(ctx context.Context, sql string, args ...any) (Rows, error)
	// Exec runs a statement that returns no rows in the transaction.
	Exec(ctx context.Context, sql string, args ...any) (ExecResult, error)
	// Commit commits the transaction.
	Commit() error
	// Rollback aborts the transaction.
	Rollback() error
}

// Rows is a streaming result set.
type Rows interface {
	// Columns describes the result columns.
	Columns() []Column
	// Next returns up to n rows, and io.EOF when no rows are left.
	Next(ctx context.Context, n int) ([][]Value, error)
	// Close releases the result set.
	Close() error
}

// Introspector reads the database catalog.
type Introspector interface {
	// Databases lists the databases.
	Databases(ctx context.Context) ([]string, error)
	// Schemas lists the schemas of a database.
	Schemas(ctx context.Context, database string) ([]string, error)
	// Objects lists the objects of a schema.
	Objects(ctx context.Context, database, schema string) ([]Object, error)
	// Columns lists the columns of an object.
	Columns(ctx context.Context, ref ObjectRef) ([]ColumnInfo, error)
	// PrimaryKey lists the primary key columns.
	PrimaryKey(ctx context.Context, ref ObjectRef) ([]string, error)
	// ForeignKeys lists the foreign keys.
	ForeignKeys(ctx context.Context, ref ObjectRef) ([]ForeignKey, error)
	// Indexes lists the indexes.
	Indexes(ctx context.Context, ref ObjectRef) ([]Index, error)
	// Constraints lists the constraints.
	Constraints(ctx context.Context, ref ObjectRef) ([]Constraint, error)
	// EstimatedRowCount returns the planner's estimate; known is false when unavailable.
	EstimatedRowCount(ctx context.Context, ref ObjectRef) (count int64, known bool, err error)
	// DDL returns the statements that recreate the table or view (and its indexes).
	DDL(ctx context.Context, ref ObjectRef) (string, error)
}

var (
	mu       sync.RWMutex
	registry = map[string]Driver{}
)

// Register adds a driver; it panics on a nil driver or a duplicate name.
func Register(name string, d Driver) {
	if d == nil {
		panic("db: Register of nil driver " + name)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[name]; dup {
		panic("db: Register called twice for driver " + name)
	}
	registry[name] = d
}

// Lookup returns the driver registered under name.
func Lookup(name string) (Driver, bool) {
	mu.RLock()
	defer mu.RUnlock()
	d, ok := registry[name]
	return d, ok
}

// Drivers returns the registered driver names, sorted.
func Drivers() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Open opens a connection with the driver named by cfg.Driver.
func Open(ctx context.Context, cfg Config) (Conn, error) {
	d, ok := Lookup(cfg.Driver)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownDriver, cfg.Driver)
	}
	return d.Open(ctx, cfg)
}
