// Package postgres implements db.Driver for PostgreSQL 12+ with pgx/v5 (native pgxpool).
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

func init() { db.Register("postgres", Driver{}) }

const (
	defaultPort    = 5432
	defaultSSLMode = "prefer"
	defaultDB      = "postgres"
	connectTimeout = 10 * time.Second
	readOnlyParam  = "default_transaction_read_only"
)

// errClosed is returned when a closed connection is used.
var errClosed = errors.New("postgres: connection closed")

// Driver opens PostgreSQL connections.
type Driver struct{}

// Name returns "postgres".
func (Driver) Name() string { return "postgres" }

// Dialect returns the PostgreSQL dialect.
func (Driver) Dialect() dialect.Dialect { return dialect.Postgres() }

// quoteValue quotes a libpq keyword/value connection string value.
func quoteValue(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `'`, `\'`)
	return "'" + v + "'"
}

// dsn builds the keyword/value connection string for database. It never contains the password:
// that is set on the parsed config, so no string built here can leak it (S-02-03).
func dsn(cfg db.Config, database string) string {
	host := cfg.Host
	if host == "" {
		host = "localhost"
	}
	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	ssl := cfg.SSLMode
	if ssl == "" {
		ssl = defaultSSLMode
	}
	parts := []string{
		"host=" + quoteValue(host),
		"port=" + strconv.Itoa(port),
		"dbname=" + quoteValue(database),
		"sslmode=" + quoteValue(ssl),
		"connect_timeout=" + strconv.Itoa(int(connectTimeout/time.Second)),
	}
	if cfg.User != "" {
		parts = append(parts, "user="+quoteValue(cfg.User))
	}
	return strings.Join(parts, " ")
}

// buildConfig builds the pool configuration for one database from fields, never from a URL.
func buildConfig(cfg db.Config, database string) (*pgxpool.Config, error) {
	pc, err := pgxpool.ParseConfig(dsn(cfg, database))
	if err != nil {
		// pgx errors quote the connection string, which has no password.
		return nil, fmt.Errorf("postgres: invalid connection settings: %w", err)
	}
	if cfg.Password != "" {
		pc.ConnConfig.Password = cfg.Password
	}
	if pc.ConnConfig.RuntimeParams == nil {
		pc.ConnConfig.RuntimeParams = map[string]string{}
	}
	for k, v := range cfg.Params {
		pc.ConnConfig.RuntimeParams[k] = v
	}
	if cfg.ReadOnly {
		pc.ConnConfig.RuntimeParams[readOnlyParam] = "on"
	}
	return pc, nil
}

// isAuthError reports whether err is a server authentication failure.
func isAuthError(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "28P01" || pe.Code == "28000")
}

// wrapErr prefixes err with the driver name. Authentication failures also wrap db.ErrAuth and
// keep the server message and code; so does a client-side failure caused by a missing password.
func wrapErr(err error, missingPassword bool) error {
	if err == nil {
		return nil
	}
	if isAuthError(err) || (missingPassword && strings.Contains(strings.ToLower(err.Error()), "password")) {
		return fmt.Errorf("postgres: %w: %w", db.ErrAuth, err)
	}
	return fmt.Errorf("postgres: %w", err)
}

// Open connects to the server and pings it. An empty database connects to "postgres" and
// leaves ServerInfo.Database empty.
func (Driver) Open(ctx context.Context, cfg db.Config) (db.Conn, error) {
	initial := cfg.Database
	if initial == "" {
		initial = defaultDB
	}
	pc, err := buildConfig(cfg, initial)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, wrapErr(err, cfg.Password == "")
	}
	c := &Conn{cfg: cfg, initial: initial, pools: map[string]*pgxpool.Pool{initial: pool}}
	if err := c.init(ctx, pool); err != nil {
		pool.Close()
		return nil, wrapErr(err, cfg.Password == "")
	}
	return c, nil
}

// stripVersion drops a distribution suffix: "16.4 (Debian 16.4-1)" becomes "16.4".
func stripVersion(v string) string {
	v, _, _ = strings.Cut(strings.TrimSpace(v), " ")
	return v
}

func (c *Conn) init(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pool.Ping(ctx); err != nil {
		return err
	}
	var version string
	if err := pool.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		return err
	}
	c.info = db.ServerInfo{
		Product:  "PostgreSQL",
		Version:  stripVersion(version),
		Database: c.cfg.Database,
		User:     c.cfg.User,
		ReadOnly: c.cfg.ReadOnly,
	}
	return nil
}

// Conn is an open PostgreSQL server: one pool per database, the others opened lazily (D-29).
type Conn struct {
	cfg     db.Config
	initial string
	info    db.ServerInfo

	mu     sync.Mutex
	pools  map[string]*pgxpool.Pool
	closed bool
}

// pool returns the pool of database; empty means the initial one.
func (c *Conn) pool(database string) (*pgxpool.Pool, error) {
	if database == "" {
		database = c.initial
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errClosed
	}
	if p, ok := c.pools[database]; ok {
		return p, nil
	}
	pc, err := buildConfig(c.cfg, database)
	if err != nil {
		return nil, err
	}
	p, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		return nil, wrapErr(err, false)
	}
	c.pools[database] = p
	return p, nil
}

// querier is what a pool and a transaction share.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func query(ctx context.Context, q querier, sql string, args []any) (db.Rows, error) {
	// The format map must be the first argument: text for everything but bytea.
	return newRows(q.Query(ctx, sql, append([]any{resultFormats}, args...)...))
}

func exec(ctx context.Context, q querier, sql string, args []any) (db.ExecResult, error) {
	tag, err := q.Exec(ctx, sql, args...)
	if err != nil {
		return db.ExecResult{}, wrapErr(err, false)
	}
	return db.ExecResult{RowsAffected: tag.RowsAffected()}, nil
}

// Query runs a statement and streams its rows.
func (c *Conn) Query(ctx context.Context, sql string, args ...any) (db.Rows, error) {
	p, err := c.pool("")
	if err != nil {
		return nil, err
	}
	return query(ctx, p, sql, args)
}

// Exec runs a statement that returns no rows.
func (c *Conn) Exec(ctx context.Context, sql string, args ...any) (db.ExecResult, error) {
	p, err := c.pool("")
	if err != nil {
		return db.ExecResult{}, err
	}
	return exec(ctx, p, sql, args)
}

// BeginTx starts a transaction, read only when asked.
func (c *Conn) BeginTx(ctx context.Context, readOnly bool) (db.Tx, error) {
	return c.BeginTxIn(ctx, "", readOnly)
}

// BeginTxIn starts a transaction on database ("" is the connected one), read only when asked.
func (c *Conn) BeginTxIn(ctx context.Context, database string, readOnly bool) (db.Tx, error) {
	p, err := c.pool(database)
	if err != nil {
		return nil, err
	}
	opts := pgx.TxOptions{}
	if readOnly {
		opts.AccessMode = pgx.ReadOnly
	}
	tx, err := p.BeginTx(ctx, opts)
	if err != nil {
		return nil, wrapErr(err, false)
	}
	return &Tx{tx: tx}, nil
}

// Introspector returns the catalog reader.
func (c *Conn) Introspector() db.Introspector { return introspector{c: c} }

// ServerInfo describes the server.
func (c *Conn) ServerInfo() db.ServerInfo { return c.info }

// Close closes every pool.
func (c *Conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for name, p := range c.pools {
		p.Close()
		delete(c.pools, name)
	}
	return nil
}

// Tx is a PostgreSQL transaction.
type Tx struct {
	tx pgx.Tx
}

// Query runs a statement in the transaction and streams its rows.
func (t *Tx) Query(ctx context.Context, sql string, args ...any) (db.Rows, error) {
	return query(ctx, t.tx, sql, args)
}

// Exec runs a statement in the transaction.
func (t *Tx) Exec(ctx context.Context, sql string, args ...any) (db.ExecResult, error) {
	return exec(ctx, t.tx, sql, args)
}

// Commit commits the transaction.
func (t *Tx) Commit() error { return wrapErr(t.tx.Commit(context.Background()), false) }

// Rollback aborts the transaction.
func (t *Tx) Rollback() error { return wrapErr(t.tx.Rollback(context.Background()), false) }
