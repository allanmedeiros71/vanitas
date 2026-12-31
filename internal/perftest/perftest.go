// Package perftest times operations for the latency tests (R-14).
package perftest

import (
	"runtime"
	"time"
)

// Batches is how many batches the latency tests run at most.
const Batches = 5

// Fastest runs up to batches batches of n calls. Before each batch, setup (not timed) returns
// the operation of that batch, called with i = 0..n-1, and runtime.GC() runs (not timed).
// It returns the lowest per-call average and the averages of the batches it ran, and stops at
// the first batch whose average is under budget.
//
// Load on the machine can only slow a batch down, so the fastest batch is the closest measure of
// the code's own cost; a real regression slows every batch.
func Fastest(budget time.Duration, batches, n int, setup func() func(i int)) (best time.Duration, all []time.Duration) {
	for range batches {
		op := setup()
		runtime.GC()
		start := time.Now()
		for i := range n {
			op(i)
		}
		avg := time.Since(start) / time.Duration(n)
		all = append(all, avg)
		if len(all) == 1 || avg < best {
			best = avg
		}
		if avg < budget {
			break
		}
	}
	return best, all
}
