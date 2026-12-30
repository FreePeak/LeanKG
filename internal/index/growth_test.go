package index

import (
	"math"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

// assertLinear fails when one run of the work prepare(8n) returns takes over 4
// times what 8 runs of prepare(n) take together. Both do 8n of linear work, so
// linear code is near 1 (up to 3.3 measured, on a busy machine with an input
// that no longer fits a cache) and quadratic code near 8.
//
// The two timed spans are about as long as each other on purpose: on a busy
// machine a short span can run unpreempted while one 8 times longer never
// does, which made linear code look quadratic. Each counts with its best of 7,
// in turn, and no collection starts inside a timed span.
func assertLinear(t *testing.T, n int, prepare func(n int) func()) {
	t.Helper()
	if testing.Short() {
		t.Skip("times the code")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	timed := func(count, n int) time.Duration {
		runs := make([]func(), count)
		for i := range runs {
			runs[i] = prepare(n)
		}
		runtime.GC()
		start := time.Now()
		for _, run := range runs {
			run()
		}
		return time.Since(start)
	}
	small, large := time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
	for range 7 {
		small, large = min(small, timed(8, n)), min(large, timed(1, 8*n))
	}
	t.Logf("ratio %.1f: 8 runs of n=%d took %v, one of n=%d took %v", float64(large)/float64(small), n, small, 8*n, large)
	if large > 4*small {
		t.Errorf("8 runs of n=%d took %v, one of n=%d took %v: more than linear", n, small, 8*n, large)
	}
}
