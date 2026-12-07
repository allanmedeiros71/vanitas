package postgres

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

const (
	oidBool  = 16
	oidBytea = 17
)

// resultFormats asks for the server's text form of every column except bytea (binary), so a
// cell shows exactly what the server writes (pgx defaults unlisted OIDs to text).
var resultFormats = pgx.QueryResultFormatsByOID{oidBytea: pgx.BinaryFormatCode}

// Rows streams a result set in batches.
type Rows struct {
	rows pgx.Rows
	cols []db.Column
	oids []uint32
}

func newRows(r pgx.Rows, err error) (db.Rows, error) {
	if err != nil {
		return nil, wrapErr(err, false)
	}
	tm := r.TypeMap()
	if tm == nil {
		tm = pgtype.NewMap()
	}
	fds := r.FieldDescriptions()
	cols := make([]db.Column, len(fds))
	oids := make([]uint32, len(fds))
	for i, fd := range fds {
		name := typeName(tm, fd.DataTypeOID)
		cols[i] = db.Column{Name: fd.Name, DBType: name, Kind: kindOf(name), Nullable: true}
		oids[i] = fd.DataTypeOID
	}
	return &Rows{rows: r, cols: cols, oids: oids}, nil
}

// typeName is the type's name, or "oid <n>" for a type the map does not know.
func typeName(tm *pgtype.Map, oid uint32) string {
	if t, ok := tm.TypeForOID(oid); ok {
		return t.Name
	}
	return fmt.Sprintf("oid %d", oid)
}

// Columns describes the result columns.
func (r *Rows) Columns() []db.Column { return r.cols }

// Next returns up to n rows, io.EOF when none are left, and ctx's error when it is cancelled
// between rows.
func (r *Rows) Next(ctx context.Context, n int) ([][]db.Value, error) {
	if n <= 0 {
		return nil, fmt.Errorf("postgres: batch size must be positive, got %d", n)
	}
	var out [][]db.Value
	for len(out) < n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !r.rows.Next() {
			break
		}
		out = append(out, r.row())
	}
	if err := r.rows.Err(); err != nil {
		return nil, wrapErr(err, false)
	}
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}

func (r *Rows) row() []db.Value {
	raw := r.rows.RawValues()
	row := make([]db.Value, len(raw))
	for i, b := range raw {
		row[i] = toValue(r.oids[i], b)
	}
	return row
}

// Close releases the result set.
func (r *Rows) Close() error {
	r.rows.Close()
	return nil
}

// toValue converts a raw column value: NULL, bytes (never nil, so an empty bytea stays apart
// from NULL) or the server's text, with booleans written true/false.
func toValue(oid uint32, raw []byte) db.Value {
	switch {
	case raw == nil:
		return db.Value{Null: true}
	case oid == oidBytea:
		return db.Value{Bytes: append([]byte{}, raw...)}
	case oid == oidBool:
		if string(raw) == "t" {
			return db.Value{Text: "true"}
		}
		return db.Value{Text: "false"}
	default:
		return db.Value{Text: string(raw)}
	}
}

// kindOf maps a PostgreSQL type name to a generic kind.
func kindOf(typeName string) db.Kind {
	switch typeName {
	case "int2", "int4", "int8", "oid":
		return db.KindInteger
	case "float4", "float8":
		return db.KindFloat
	case "numeric":
		return db.KindDecimal
	case "bool":
		return db.KindBool
	case "date":
		return db.KindDate
	case "time", "timetz":
		return db.KindTime
	case "timestamp", "timestamptz":
		return db.KindTimestamp
	case "json", "jsonb":
		return db.KindJSON
	case "uuid":
		return db.KindUUID
	case "bytea":
		return db.KindBinary
	case "text", "varchar", "bpchar", "name", "char":
		return db.KindText
	default:
		return db.KindOther
	}
}
