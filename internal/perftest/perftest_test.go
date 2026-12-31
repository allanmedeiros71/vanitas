package perftest

import (
	"slices"
	"testing"
	"time"
)

func TestASlowOpRunsEveryBatchAndStillFails(t *testing.T) {
	t.Parallel()
	best, all := Fastest(100*time.Microsecond, Batches, 2, func() func(int) {
		return func(int) { time.Sleep(time.Millisecond) }
	})
	if len(all) != Batches {
		t.Fatalf("ran %d batches, want %d", len(all), Batches)
	}
	if best < 100*time.Microsecond {
		t.Fatalf("best = %v, want at least the budget", best)
	}
	if got := slices.Min(all); got != best {
		t.Fatalf("best = %v, min of all = %v", best, got)
	}
}

func TestAFastOpStopsAfterTheFirstBatch(t *testing.T) {
	t.Parallel()
	best, all := Fastest(time.Second, Batches, 10, func() func(int) { return func(int) {} })
	if len(all) != 1 || best != all[0] || best >= time.Second {
		t.Fatalf("best %v, all %v", best, all)
	}
}

func TestSetupRunsOncePerBatchAndTheOpGetsEachIndex(t *testing.T) {
	t.Parallel()
	setups := 0
	var seen [][]int
	_, all := Fastest(time.Nanosecond, 3, 4, func() func(int) {
		setups++
		seen = append(seen, nil)
		batch := len(seen) - 1
		return func(i int) { seen[batch] = append(seen[batch], i) }
	})
	if setups != 3 || len(all) != 3 {
		t.Fatalf("setups %d, batches %d", setups, len(all))
	}
	for b, got := range seen {
		if !slices.Equal(got, []int{0, 1, 2, 3}) {
			t.Errorf("batch %d got %v", b, got)
		}
	}
}

func TestTheLaterBatchCanBeTheFastest(t *testing.T) {
	t.Parallel()
	batch := 0
	best, all := Fastest(500*time.Microsecond, Batches, 1, func() func(int) {
		batch++
		slow := batch == 1
		return func(int) {
			if slow {
				time.Sleep(5 * time.Millisecond)
			}
		}
	})
	if len(all) != 2 || best != all[1] || all[1] >= all[0] {
		t.Fatalf("best %v, all %v", best, all)
	}
}
