package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// Rows streams a result set in batches.
type Rows struct {
	rows *sql.Rows
	cols []db.Column
}

func newRows(r *sql.Rows) (db.Rows, error) {
	types, err := r.ColumnTypes()
	if err != nil {
		_ = r.Close()
		return nil, wrapErr(err)
	}
	cols := make([]db.Column, len(types))
	for i, ct := range types {
		name := strings.ToLower(ct.DatabaseTypeName())
		nullable, ok := ct.Nullable()
		cols[i] = db.Column{Name: ct.Name(), DBType: name, Kind: kindOf(name), Nullable: nullable || !ok}
	}
	return &Rows{rows: r, cols: cols}, nil
}

// Columns describes the result columns.
func (r *Rows) Columns() []db.Column { return r.cols }

// Next returns up to n rows, io.EOF when none are left, and ctx's error when it is cancelled
// between rows.
func (r *Rows) Next(ctx context.Context, n int) ([][]db.Value, error) {
	if n <= 0 {
		return nil, fmt.Errorf("mysql: batch size must be positive, got %d", n)
	}
	var out [][]db.Value
	for len(out) < n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !r.rows.Next() {
			break
		}
		row, err := r.row()
		if err != nil {
			return nil, wrapErr(err)
		}
		out = append(out, row)
	}
	if err := r.rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}

func (r *Rows) row() ([]db.Value, error) {
	raw := make([]any, len(r.cols))
	ptrs := make([]any, len(raw))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	if err := r.rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	row := make([]db.Value, len(raw))
	for i, v := range raw {
		row[i] = toValue(v, r.cols[i].Kind == db.KindBinary)
	}
	return row, nil
}

// Close releases the result set.
func (r *Rows) Close() error { return r.rows.Close() }

// toValue converts a scanned value. The text protocol delivers []byte; the binary protocol
// (statements with arguments) delivers typed values, written the way the server writes them.
// Binary bytes are never nil, so an empty blob stays apart from NULL.
func toValue(v any, binary bool) db.Value {
	switch x := v.(type) {
	case nil:
		return db.Value{Null: true}
	case []byte:
		if binary {
			return db.Value{Bytes: append([]byte{}, x...)}
		}
		return db.Value{Text: string(x)}
	case string:
		return db.Value{Text: x}
	case time.Time:
		return db.Value{Text: x.Format("2006-01-02 15:04:05.999999")}
	default:
		return db.Value{Text: fmt.Sprint(x)}
	}
}

// kindOf maps a lowercase MySQL type name to a generic kind.
func kindOf(typeName string) db.Kind {
	switch strings.TrimPrefix(typeName, "unsigned ") {
	case "tinyint", "smallint", "mediumint", "int", "bigint", "year":
		return db.KindInteger
	case "decimal":
		return db.KindDecimal
	case "float", "double":
		return db.KindFloat
	case "date":
		return db.KindDate
	case "datetime", "timestamp":
		return db.KindTimestamp
	case "time":
		return db.KindTime
	case "json":
		return db.KindJSON
	case "blob", "tinyblob", "mediumblob", "longblob", "binary", "varbinary":
		return db.KindBinary
	case "bit":
		return db.KindOther
	default:
		return db.KindText
	}
}
