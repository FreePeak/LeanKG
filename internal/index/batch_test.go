package index

import (
	"context"
	"errors"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// batchStops is a store that takes whole files and ends the run at its n'th
// transaction of them.
type batchStops struct {
	store.Backend
	n, seen int
	stop    func() error // what the n'th transaction does; an error fails it
}

func (b *batchStops) ReplaceFiles(ctx context.Context, files []store.FileWrite) error {
	b.seen++
	if b.seen == b.n {
		if err := b.stop(); err != nil {
			return err
		}
	}
	return b.Backend.(store.FileReplacer).ReplaceFiles(ctx, files)
}

// A first index stores many files to a transaction. However such a run ends,
// what it stored is whole and a rerun ends where an uninterrupted run ends.
func TestFirstIndexInBatchesConverges(t *testing.T) {
	defer func(n int64) { batchBytes = n }(batchBytes)
	dir := t.TempDir()
	writeThreeDirectories(t, dir)
	// One file at a time, through a store that takes no batches.
	reference := openIndexStore(t)
	if _, err := IndexDir(context.Background(), struct{ store.Backend }{reference}, dir); err != nil {
		t.Fatal(err)
	}
	want := shapeOf(t, reference)

	failed := errors.New("disk full")
	for _, size := range []int64{1, 40, 1 << 20} {
		for n := 1; n <= 3; n++ {
			for _, how := range []string{"cancel", "budget", "fail"} {
				batchBytes = size
				st := openIndexStore(t)
				spent := make(chan struct{})
				ctx, cancel := context.WithCancel(WithBudget(context.Background(), spent))
				stop := map[string]func() error{
					"cancel": func() error { cancel(); return nil },
					"budget": func() error { close(spent); return nil },
					"fail":   func() error { return failed },
				}[how]
				_, err := IndexDir(ctx, &batchStops{Backend: st, n: n, stop: stop}, dir)
				cancel()
				if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrBudget) && !errors.Is(err, failed) {
					t.Fatalf("size %d, %s at %d: %v", size, how, n, err)
				}
				assertRecordsHaveElements(t, st)
				if _, err := IndexDir(context.Background(), st, dir); err != nil {
					t.Fatalf("size %d, %s at %d, rerun: %v", size, how, n, err)
				}
				if got := shapeOf(t, st); got != want {
					t.Fatalf("size %d, %s at %d: rerun shape = %+v, want %+v", size, how, n, got, want)
				}
			}
		}
	}
}
