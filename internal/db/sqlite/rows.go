package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// timeLayout is the text form of DATE/DATETIME/TIMESTAMP values the engine parses to time.Time.
const timeLayout = "2006-01-02 15:04:05"

// Rows streams a result set in batches.
type Rows struct {
	rows *sql.Rows
	cols []db.Column
}

func newRows(r *sql.Rows, err error) (db.Rows, error) {
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	types, err := r.ColumnTypes()
	if err != nil {
		_ = r.Close()
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	cols := make([]db.Column, len(types))
	for i, ct := range types {
		nullable, ok := ct.Nullable()
		cols[i] = db.Column{
			Name:     ct.Name(),
			DBType:   ct.DatabaseTypeName(),
			Kind:     kindOf(ct.DatabaseTypeName()),
			Nullable: !ok || nullable,
		}
	}
	return &Rows{rows: r, cols: cols}, nil
}

// Columns describes the result columns.
func (r *Rows) Columns() []db.Column { return r.cols }

// Next returns up to n rows, io.EOF when none are left, and ctx's error when it is cancelled
// between rows.
func (r *Rows) Next(ctx context.Context, n int) ([][]db.Value, error) {
	if n <= 0 {
		return nil, fmt.Errorf("sqlite: batch size must be positive, got %d", n)
	}
	var out [][]db.Value
	for len(out) < n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !r.rows.Next() {
			break
		}
		row, err := r.scan()
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := r.rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}

func (r *Rows) scan() ([]db.Value, error) {
	raw := make([]any, len(r.cols))
	ptrs := make([]any, len(raw))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	if err := r.rows.Scan(ptrs...); err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	row := make([]db.Value, len(raw))
	for i, v := range raw {
		row[i] = toValue(v)
	}
	return row, nil
}

// Close releases the result set.
func (r *Rows) Close() error { return r.rows.Close() }

// toValue converts a value from the engine to a cell: NULL, bytes (never nil, so an empty blob
// stays apart from NULL) or text.
func toValue(v any) db.Value {
	switch x := v.(type) {
	case nil:
		return db.Value{Null: true}
	case []byte:
		if x == nil {
			x = []byte{}
		}
		return db.Value{Bytes: x}
	case int64:
		return db.Value{Text: strconv.FormatInt(x, 10)}
	case float64:
		return db.Value{Text: strconv.FormatFloat(x, 'f', -1, 64)}
	case string:
		return db.Value{Text: x}
	case time.Time:
		return db.Value{Text: x.Format(timeLayout)}
	default:
		return db.Value{Text: fmt.Sprint(x)}
	}
}

// kindRules map a substring of the declared type to a kind, checked in order: the
// Vanitas-specific names first, then SQLite's affinity rules (INT, text, BLOB, real, numeric).
var kindRules = []struct {
	sub  string
	kind db.Kind
}{
	{"JSON", db.KindJSON},
	{"BOOL", db.KindBool},
	{"TIMESTAMP", db.KindTimestamp},
	{"DATETIME", db.KindTimestamp},
	{"DATE", db.KindDate},
	{"INT", db.KindInteger},
	{"CHAR", db.KindText},
	{"CLOB", db.KindText},
	{"TEXT", db.KindText},
	{"BLOB", db.KindBinary},
	{"REAL", db.KindFloat},
	{"FLOA", db.KindFloat},
	{"DOUBLE", db.KindFloat},
	{"DECIMAL", db.KindDecimal},
	{"NUMERIC", db.KindDecimal},
}

// kindOf maps a declared type to a generic kind. An expression has no declared type and is
// KindOther: its cells still carry bytes or text by value (toValue).
func kindOf(declared string) db.Kind {
	t := strings.ToUpper(declared)
	for _, r := range kindRules {
		if strings.Contains(t, r.sub) {
			return r.kind
		}
	}
	return db.KindOther
}
