package sqlite

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestKindOf(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		declared string
		want     db.Kind
	}{
		{"INTEGER", db.KindInteger},
		{"bigint", db.KindInteger},
		{"TINYINT", db.KindInteger},
		{"VARCHAR(120)", db.KindText},
		{"nchar(5)", db.KindText},
		{"CLOB", db.KindText},
		{"TEXT", db.KindText},
		{"BLOB", db.KindBinary},
		{"REAL", db.KindFloat},
		{"FLOAT", db.KindFloat},
		{"DOUBLE PRECISION", db.KindFloat},
		{"DECIMAL(12,2)", db.KindDecimal},
		{"NUMERIC", db.KindDecimal},
		{"BOOLEAN", db.KindBool},
		{"bool", db.KindBool},
		{"DATE", db.KindDate},
		{"TIMESTAMP", db.KindTimestamp},
		{"DATETIME", db.KindTimestamp},
		{"datetime", db.KindTimestamp},
		{"JSON", db.KindJSON},
		{"jsonb", db.KindJSON},
		{"", db.KindOther},
		{"MONEY", db.KindOther},
	} {
		if got := kindOf(tc.declared); got != tc.want {
			t.Errorf("kindOf(%q) = %v, want %v", tc.declared, got, tc.want)
		}
	}
}

func TestToValue(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 1, 2, 3, 4, 5, 600, time.UTC)
	for _, tc := range []struct {
		name string
		in   any
		want db.Value
	}{
		{"nil", nil, db.Value{Null: true}},
		{"int", int64(-42), db.Value{Text: "-42"}},
		{"float", 12.5, db.Value{Text: "12.5"}},
		{"whole float", 3.0, db.Value{Text: "3"}},
		{"small float", 0.000001, db.Value{Text: "0.000001"}},
		{"string", "", db.Value{Text: ""}},
		{"text", "a b", db.Value{Text: "a b"}},
		{"time", ts, db.Value{Text: "2026-01-02 03:04:05"}},
		{"bool", true, db.Value{Text: "true"}},
	} {
		got := toValue(tc.in)
		if got.Null != tc.want.Null || got.Text != tc.want.Text || got.Bytes != nil {
			t.Errorf("%s: toValue(%v) = %+v, want %+v", tc.name, tc.in, got, tc.want)
		}
	}
	for _, b := range [][]byte{nil, {}, {0xab, 0x00}} {
		got := toValue(b)
		if got.Null || got.Text != "" || got.Bytes == nil || !bytes.Equal(got.Bytes, b) {
			t.Errorf("toValue(%#v) = %+v, want non-nil Bytes equal to the input", b, got)
		}
	}
}

func TestRowsColumnsAndValues(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(),
		"SELECT id, team_id, email, balance, avatar, created_at, '' AS empty, NULL AS none, 1.5 AS f FROM users WHERE id IN (?, ?) ORDER BY id", 7, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	wantCols := []struct {
		name, dbType string
		kind         db.Kind
	}{
		{"id", "INTEGER", db.KindInteger},
		{"team_id", "INTEGER", db.KindInteger},
		{"email", "VARCHAR(120)", db.KindText},
		{"balance", "DECIMAL(12,2)", db.KindDecimal},
		{"avatar", "BLOB", db.KindBinary},
		{"created_at", "TIMESTAMP", db.KindTimestamp},
		{"empty", "", db.KindOther},
		{"none", "", db.KindOther},
		{"f", "", db.KindOther},
	}
	cols := r.Columns()
	if len(cols) != len(wantCols) {
		t.Fatalf("got %d columns, want %d", len(cols), len(wantCols))
	}
	for i, w := range wantCols {
		got := cols[i]
		if got.Name != w.name || got.DBType != w.dbType || got.Kind != w.kind {
			t.Errorf("column %d = %+v, want name %s type %q kind %v", i, got, w.name, w.dbType, w.kind)
		}
		if !got.Nullable {
			t.Errorf("column %d Nullable = false, want true (unknown is nullable)", i)
		}
	}
	rows, err := r.Next(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	seven := rows[0]
	if seven[0].Text != "7" || !seven[1].Null || seven[2].Text != "user007@example.test" || seven[3].Text != "8.75" {
		t.Errorf("row 7 = %+v", seven)
	}
	if !seven[4].Null || seven[5].Text != "2026-01-01 00:07:00" {
		t.Errorf("row 7 avatar/created_at = %+v, %+v", seven[4], seven[5])
	}
	ten := rows[1]
	if len(ten[4].Bytes) != 1234 || ten[4].Bytes[0] != 0xab || ten[4].Display() != "<bytes 1.2 KB>" {
		t.Errorf("row 10 avatar = %d bytes, display %q", len(ten[4].Bytes), ten[4].Display())
	}
	if ten[6].Null || ten[6].Bytes != nil || ten[6].Text != "" {
		t.Errorf("empty string cell = %+v", ten[6])
	}
	if !ten[7].Null {
		t.Errorf("NULL cell = %+v", ten[7])
	}
	if ten[8].Text != "1.5" {
		t.Errorf("float cell = %+v", ten[8])
	}
	if _, err := r.Next(context.Background(), 10); !errors.Is(err, io.EOF) {
		t.Errorf("Next after the last row: %v, want io.EOF", err)
	}
}

func TestRowsEmptyBlobIsNotNull(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	rows := queryAll(t, c, "SELECT x'' AS b, zeroblob(0) AS z")
	for i, v := range rows[0] {
		if v.Null || v.Bytes == nil || len(v.Bytes) != 0 {
			t.Errorf("cell %d = %+v, want empty non-nil bytes", i, v)
		}
	}
}

func TestRowsDeclaredTypes(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT id, name FROM teams")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	cols := r.Columns()
	if cols[0].DBType != "INTEGER" || cols[0].Kind != db.KindInteger {
		t.Errorf("id column = %+v", cols[0])
	}
	if cols[1].DBType != "VARCHAR(50)" || cols[1].Kind != db.KindText {
		t.Errorf("name column = %+v", cols[1])
	}
}

func TestNextBatches(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT * FROM events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	var sizes []int
	for {
		batch, err := r.Next(context.Background(), 4000)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(batch[0]) != 3 {
			t.Fatalf("row has %d cells, want 3", len(batch[0]))
		}
		sizes = append(sizes, len(batch))
	}
	if len(sizes) != 3 || sizes[0] != 4000 || sizes[1] != 4000 || sizes[2] != 2000 {
		t.Errorf("batch sizes = %v, want [4000 4000 2000]", sizes)
	}
	if _, err := r.Next(context.Background(), 4000); !errors.Is(err, io.EOF) {
		t.Errorf("Next after EOF: %v, want io.EOF", err)
	}
}

func TestNextExactBatch(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT id FROM teams ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	batch, err := r.Next(context.Background(), 5)
	if err != nil || len(batch) != 5 || batch[4][0].Text != "5" {
		t.Fatalf("Next(5) = %v, %v", batch, err)
	}
	if _, err := r.Next(context.Background(), 5); !errors.Is(err, io.EOF) {
		t.Errorf("Next after the exact batch: %v, want io.EOF", err)
	}
}

func TestNextOneRow(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT id FROM teams ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	batch, err := r.Next(context.Background(), 1)
	if err != nil || len(batch) != 1 || batch[0][0].Text != "1" {
		t.Errorf("Next(1) = %v, %v, want one row with id 1", batch, err)
	}
}

func TestNextCancelled(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT * FROM events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	batch, err := r.Next(ctx, 4000)
	if !errors.Is(err, context.Canceled) || batch != nil {
		t.Errorf("Next with a cancelled context = %d rows, %v; want none and context.Canceled", len(batch), err)
	}
}

func TestNextInvalidSize(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	r, err := c.Query(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	for _, n := range []int{0, -1} {
		if _, err := r.Next(context.Background(), n); err == nil || !strings.Contains(err.Error(), "batch size must be positive") {
			t.Errorf("Next(%d): %v, want a batch size error", n, err)
		}
	}
	batch, err := r.Next(context.Background(), 1)
	if err != nil || len(batch) != 1 || batch[0][0].Text != "1" {
		t.Errorf("Next(1) after rejected sizes = %v, %v", batch, err)
	}
}

func TestQueryErrors(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	if _, err := c.Query(context.Background(), "SELECT FROM nowhere"); err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Errorf("syntax error: %v, want an error prefixed with sqlite:", err)
	}
	r, err := c.Query(context.Background(), "SELECT CASE WHEN id = 3 THEN json_extract('{', '$') ELSE id END FROM teams ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err := r.Next(context.Background(), 10); err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Errorf("runtime error while stepping: %v, want an error prefixed with sqlite:", err)
	}
}
