// Package indextest is a stand-in for the child that extracts for a server.
package indextest

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
)

// New answers res and counts the runs. A run fails the test when its caller
// still holds the index lock of the directory, which the child would wait on.
func New(t *testing.T, res index.Result) (index.Runner, *int) {
	calls := new(int)
	return func(_ context.Context, dir string) (index.Result, error) {
		unlock, err := index.TryLock(dir)
		if err != nil {
			t.Errorf("the runner cannot take the index lock of %s: %v", dir, err)
		} else {
			unlock()
		}
		*calls++
		return res, nil
	}, calls
}
