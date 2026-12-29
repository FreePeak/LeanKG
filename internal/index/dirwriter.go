package index

import (
	"context"
	"errors"

	"github.com/FreePeak/LeanKG/internal/store"
)

const (
	// maxBehindBytes is the most source a directory may hold and still be
	// written while the next one is extracted. A larger one is written first,
	// so that two large directories are never in memory together.
	maxBehindBytes = 4 << 20
)

// batchBytes is the source of the files one transaction of a first index
// stores (a variable for the tests).
var batchBytes int64 = 2 << 20

// dirWriter runs the writes of one directory at a time, in the order they are
// given. Behind, they run on their own goroutine while the caller extracts the
// next directory: one writer, never more than one directory ahead of it. Only a
// first index runs behind, where no directory reads what another one wrote.
type dirWriter struct {
	behind bool
	busy   bool
	done   chan error
	// res is what the jobs wrote, until wait hands it over. A failed job rolls
	// its directory back, so its counts are taken out again.
	res   Result
	batch fileBatch
}

// newDirWriter writes into st. A first index of an empty store runs behind, and
// stores its files many to a transaction where the store can.
func newDirWriter(st Store, fresh bool) *dirWriter {
	w := &dirWriter{behind: fresh, done: make(chan error, 1)}
	w.batch.st = st
	if fresh {
		w.batch.into, _ = st.(store.FileReplacer)
	}
	return w
}

// wait lets the running job finish, adds what the jobs wrote to res and returns
// the job's error. Every store write and every return of the caller comes after
// one.
func (w *dirWriter) wait(res *Result) error {
	var err error
	if w.busy {
		w.busy, err = false, <-w.done
	}
	res.Files += w.res.Files
	res.Elements += w.res.Elements
	res.Relationships += w.res.Relationships
	w.res = Result{}
	return err
}

// run starts job once the one before it has succeeded. size is the source the
// job holds.
func (w *dirWriter) run(res *Result, size int64, job func(*Result) error) error {
	if err := w.wait(res); err != nil {
		return err
	}
	w.busy = true
	write := func() {
		before := w.res
		err := job(&w.res)
		if err != nil {
			w.res = before
		}
		w.done <- err
	}
	if w.behind {
		go write()
		if size <= maxBehindBytes {
			return nil
		}
	} else {
		write()
	}
	return w.wait(res)
}

// finish waits for the running job and stores the files still gathered.
func (w *dirWriter) finish(ctx context.Context, res *Result) error {
	if err := w.wait(res); err != nil {
		return err
	}
	err := w.batch.flush(ctx)
	return errors.Join(err, w.wait(res))
}

// close is finish for a caller that is returning err: the directories it has
// written whole are stored however the run ends.
func (w *dirWriter) close(ctx context.Context, res *Result, err error) error {
	werr := w.finish(ctx, res)
	switch {
	case werr == nil:
		return err
	case err == nil || errors.Is(err, ErrBudget):
		return werr
	case errors.Is(werr, context.Canceled):
		return err
	}
	return errors.Join(err, werr)
}

// fileBatch gathers the files of a first index and stores many in one
// transaction, so a page or an index segment they share is written once.
type fileBatch struct {
	st    Store
	into  store.FileReplacer // nil: every file is written as it comes
	files []store.FileWrite
	bytes int64
	after []func() error // what follows the files being stored
}

// write stores f, or gathers it, size bytes of source, for one of the next
// transactions. done is false when the uses of f are left to the caller.
func (b *fileBatch) write(ctx context.Context, f store.FileWrite, size int64) (done bool, err error) {
	if b.into == nil {
		return writeFile(ctx, b.st, f)
	}
	f.New = true
	b.files, b.bytes = append(b.files, f), b.bytes+size
	if b.bytes < batchBytes {
		return true, nil
	}
	return true, b.flush(ctx)
}

// then runs f once every file written so far is stored.
func (b *fileBatch) then(f func() error) error {
	if len(b.files) == 0 {
		return f()
	}
	b.after = append(b.after, f)
	return nil
}

// flush stores the gathered files, then does what waited for them.
func (b *fileBatch) flush(ctx context.Context) error {
	files, after := b.files, b.after
	b.files, b.bytes, b.after = nil, 0, nil
	if len(files) > 0 {
		if err := b.into.ReplaceFiles(ctx, files); err != nil {
			return err
		}
	}
	for _, f := range after {
		if err := f(); err != nil {
			return err
		}
	}
	return nil
}
