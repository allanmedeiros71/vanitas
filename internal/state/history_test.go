package state

import (
	"context"
	"testing"
	"time"
)

func texts(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Text)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAddHistoryLimit(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	for _, q := range []string{"one", "two", "three"} {
		if err := s.AddHistory(ctx, "c", Entry{Text: q, OK: true}, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddHistory(ctx, "d", Entry{Text: "d1"}, 2); err != nil {
		t.Fatal(err)
	}
	got, err := s.History(ctx, "c")
	if err != nil || !equal(texts(got), []string{"three", "two"}) {
		t.Fatalf("History = %v, %v", texts(got), err)
	}
	if d, _ := s.History(ctx, "d"); len(d) != 1 {
		t.Errorf("limit of c must not touch d: %v", d)
	}
	// limit 0: nothing stored, older entries of that connection deleted.
	if err := s.AddHistory(ctx, "c", Entry{Text: "four"}, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.History(ctx, "c"); len(got) != 0 {
		t.Errorf("after limit 0: %v", texts(got))
	}
	if d, _ := s.History(ctx, "d"); len(d) != 1 {
		t.Errorf("limit 0 on c must not touch d: %v", d)
	}
}

func TestHistoryFields(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	at := time.UnixMilli(1700000123456)
	if err := s.AddHistory(ctx, "c", Entry{Text: "ok", StartedAt: at, Duration: 1500 * time.Millisecond, OK: true}, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.AddHistory(ctx, "c", Entry{Text: "bad", StartedAt: at, Duration: 2 * time.Millisecond}, 5); err != nil {
		t.Fatal(err)
	}
	got, _ := s.History(ctx, "c")
	if len(got) != 2 {
		t.Fatalf("got %d entries", len(got))
	}
	bad, ok := got[0], got[1]
	if bad.Text != "bad" || bad.OK || bad.Duration != 2*time.Millisecond || !bad.StartedAt.Equal(at) {
		t.Errorf("bad = %+v", bad)
	}
	if !ok.OK || ok.Duration != 1500*time.Millisecond || !ok.StartedAt.Equal(at) || ok.ID == 0 || ok.ID >= bad.ID {
		t.Errorf("ok = %+v", ok)
	}
}

func TestDeleteHistory(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	for _, c := range []string{"c", "d"} {
		for _, q := range []string{"one", "two"} {
			if err := s.AddHistory(ctx, c, Entry{Text: q}, 10); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := s.History(ctx, "c")
	if err := s.DeleteHistory(ctx, "c", got[0].ID); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.History(ctx, "c"); !equal(texts(after), []string{"one"}) {
		t.Errorf("after DeleteHistory = %v", texts(after))
	}
	// An id of another connection is not deleted.
	dh, _ := s.History(ctx, "d")
	if err := s.DeleteHistory(ctx, "c", dh[0].ID); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.History(ctx, "d"); len(after) != 2 {
		t.Errorf("d lost entries: %v", texts(after))
	}
	if err := s.DeleteHistoryOf(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.History(ctx, "c"); len(after) != 0 {
		t.Errorf("c = %v", texts(after))
	}
	if after, _ := s.History(ctx, "d"); len(after) != 2 {
		t.Errorf("d = %v", texts(after))
	}
}

func TestHistoryTextVerbatim(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	const q = "'); DROP TABLE history; --"
	if err := s.AddHistory(ctx, "c'; --", Entry{Text: q}, 5); err != nil {
		t.Fatal(err)
	}
	got, err := s.History(ctx, "c'; --")
	if err != nil || len(got) != 1 || got[0].Text != q {
		t.Fatalf("History = %+v, %v", got, err)
	}
}
