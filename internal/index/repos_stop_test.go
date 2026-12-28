package index

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// lateContext is done from its n-th question on.
type lateContext struct {
	context.Context
	n *int
}

func (c lateContext) Err() error {
	if *c.n--; *c.n < 0 {
		return context.DeadlineExceeded
	}
	return nil
}

func TestTheRepositorySearchStopsAtItsLimits(t *testing.T) {
	dir := t.TempDir()
	mkdir := func(rel string) {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		mkdir(fmt.Sprintf("a/r%02d/.git", i))
	}
	mkdir("b/1/2/3/4/5/6")
	if got := findRepos(context.Background(), dir, 1); !slices.Equal(got.Limits, []string{countLimit}) {
		t.Errorf("the walk went on after the count limit: %q", got.Limits)
	}
	n := 5
	if got := findRepos(lateContext{context.Background(), &n}, dir, repoLimit); len(got.Paths) > 5 || !slices.Contains(got.Limits, timeLimit) {
		t.Errorf("%d repositories after the time ran out, %q", len(got.Paths), got.Limits)
	}
}
