package index

import (
	"math"
	"testing"
	"time"
)

// assertLinear fails when the work prepare(4n) returns takes over 10 times the
// time of prepare(n): linear work takes about 4 times, quadratic about 16. The
// best of several runs is taken, so a loaded machine does not decide.
func assertLinear(t *testing.T, n int, prepare func(n int) func()) {
	t.Helper()
	if testing.Short() {
		t.Skip("times the code")
	}
	best := func(n int) time.Duration {
		least := time.Duration(math.MaxInt64)
		for range 5 {
			run := prepare(n)
			start := time.Now()
			run()
			least = min(least, time.Since(start))
		}
		return least
	}
	small, large := best(n), best(4*n)
	if large > 10*small {
		t.Errorf("n=%d took %v, n=%d took %v: more than linear", n, small, 4*n, large)
	}
}
