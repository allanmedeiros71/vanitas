// Package mysql implements db.Driver for MySQL 8+ and MariaDB 10.6+ with go-sql-driver/mysql.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

func init() { db.Register("mysql", Driver{}) }

const (
	defaultPort    = 3306
	defaultTLS     = "preferred"
	connectTimeout = 10 * time.Second
	readOnlyParam  = "transaction_read_only"
	tlsParam       = "tls"

	errAccessDeniedDB = 1044
	errAccessDenied   = 1045
)

// Driver opens MySQL and MariaDB connections.
type Driver struct{}

// Name returns "mysql".
func (Driver) Name() string { return "mysql" }

// Dialect returns the MySQL dialect.
func (Driver) Dialect() dialect.Dialect { return dialect.MySQL() }

// buildConfig fills the driver configuration field by field, never from a DSN string, so no
// string built here can hold the password (S-02-03).
func buildConfig(cfg db.Config) *mysql.Config {
	mc := mysql.NewConfig()
	host := cfg.Host
	if host == "" {
		host = "localhost"
	}
	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	mc.User = cfg.User
	mc.Passwd = cfg.Password
	mc.DBName = cfg.Database
	mc.ParseTime = false // keep the server's text
	mc.Timeout = connectTimeout
	mc.TLSConfig = defaultTLS // TLS when the server offers it (D-34)
	for k, v := range cfg.Params {
		if k == tlsParam { // an explicit mode wins
			mc.TLSConfig = v
			continue
		}
		if mc.Params == nil {
			mc.Params = map[string]string{}
		}
		mc.Params[k] = v
	}
	if cfg.ReadOnly {
		// The driver runs SET on every new connection, so every pooled one is read only (D-21).
		if mc.Params == nil {
			mc.Params = map[string]string{}
		}
		mc.Params[readOnlyParam] = "1"
	}
	return mc
}

// wrapErr prefixes err with the driver name; access denied errors also wrap db.ErrAuth and keep
// the server's code and message.
func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) && (me.Number == errAccessDenied || me.Number == errAccessDeniedDB) {
		return fmt.Errorf("mysql: %w: %w", db.ErrAuth, err)
	}
	return fmt.Errorf("mysql: %w", err)
}

// Open connects to the server and pings it.
func (Driver) Open(ctx context.Context, cfg db.Config) (db.Conn, error) {
	connector, err := mysql.NewConnector(buildConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("mysql: invalid connection settings: %w", err)
	}
	pool := sql.OpenDB(connector)
	c := &Conn{cfg: cfg, pool: pool}
	if err := c.init(ctx); err != nil {
		_ = pool.Close()
		return nil, wrapErr(err)
	}
	return c, nil
}

// parseVersion splits VERSION() into product and version: "11.4.3-MariaDB-ubu2404" is MariaDB
// 11.4.3, anything else is MySQL as reported.
func parseVersion(v string) (product, version string) {
	v = strings.TrimSpace(v)
	if !strings.Contains(v, "MariaDB") {
		return "MySQL", v
	}
	// Old replication-compatible banners prefix the real version with 5.5.5-.
	v = strings.TrimPrefix(v, "5.5.5-")
	version, _, _ = strings.Cut(v, "-MariaDB")
	return "MariaDB", version
}

func (c *Conn) init(ctx context.Context) error {
	if err := c.pool.PingContext(ctx); err != nil {
		return err
	}
	var version string
	var database sql.NullString
	if err := c.pool.QueryRowContext(ctx, "SELECT VERSION(), DATABASE()").Scan(&version, &database); err != nil {
		return err
	}
	product, ver := parseVersion(version)
	c.info = db.ServerInfo{
		Product:  product,
		Version:  ver,
		Database: database.String,
		User:     c.cfg.User,
		ReadOnly: c.cfg.ReadOnly,
	}
	return nil
}

// Conn is an open MySQL or MariaDB server, backed by one pool.
type Conn struct {
	cfg  db.Config
	pool *sql.DB
	info db.ServerInfo
}

// querier is what a pool and a transaction share.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func query(ctx context.Context, q querier, stmt string, args []any) (db.Rows, error) {
	rows, err := q.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	return newRows(rows)
}

func exec(ctx context.Context, q querier, stmt string, args []any) (db.ExecResult, error) {
	res, err := q.ExecContext(ctx, stmt, args...)
	if err != nil {
		return db.ExecResult{}, wrapErr(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return db.ExecResult{}, wrapErr(err)
	}
	return db.ExecResult{RowsAffected: n}, nil
}

// Query runs a statement and streams its rows.
func (c *Conn) Query(ctx context.Context, stmt string, args ...any) (db.Rows, error) {
	return query(ctx, c.pool, stmt, args)
}

// Exec runs a statement that returns no rows.
func (c *Conn) Exec(ctx context.Context, stmt string, args ...any) (db.ExecResult, error) {
	return exec(ctx, c.pool, stmt, args)
}

// BeginTx starts a transaction, read only when asked.
func (c *Conn) BeginTx(ctx context.Context, readOnly bool) (db.Tx, error) {
	tx, err := c.pool.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return nil, wrapErr(err)
	}
	return &Tx{tx: tx}, nil
}

// Introspector returns the catalog reader.
func (c *Conn) Introspector() db.Introspector { return introspector{c: c} }

// ServerInfo describes the server.
func (c *Conn) ServerInfo() db.ServerInfo { return c.info }

// Close closes the pool.
func (c *Conn) Close() error { return c.pool.Close() }

// Tx is a MySQL transaction.
type Tx struct {
	tx *sql.Tx
}

// Query runs a statement in the transaction and streams its rows.
func (t *Tx) Query(ctx context.Context, stmt string, args ...any) (db.Rows, error) {
	return query(ctx, t.tx, stmt, args)
}

// Exec runs a statement in the transaction.
func (t *Tx) Exec(ctx context.Context, stmt string, args ...any) (db.ExecResult, error) {
	return exec(ctx, t.tx, stmt, args)
}

// Commit commits the transaction.
func (t *Tx) Commit() error { return wrapErr(t.tx.Commit()) }

// Rollback aborts the transaction.
func (t *Tx) Rollback() error { return wrapErr(t.tx.Rollback()) }
