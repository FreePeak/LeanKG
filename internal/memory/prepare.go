package memory

import (
	"context"
	"errors"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/leankghome"
)

// ErrIndexPreparing is returned by the calls that need index.db while a server
// is still preparing it (after an upgrade, or while another process rebuilds it).
var ErrIndexPreparing = errors.New("memory: the index is being prepared; try again shortly")

// prepareWait is how long OpenServing, and then each call, waits for a
// preparation before going on without it. A small index is ready within it.
var prepareWait = 500 * time.Millisecond

// OpenServing is Open for a server, which must answer its client at once and
// must not exit because another process is busy with the index: it prepares
// index.db in the background, bound by ctx, until Close.
func OpenServing(ctx context.Context, projectDir string, global bool) (*Memory, error) {
	root, err := treeRoot(projectDir, global)
	if err != nil {
		return nil, err
	}
	return openServing(ctx, root, repositoryOf(projectDir, global))
}

// OpenServingRoot is OpenServing over the memory tree at root itself.
func OpenServingRoot(ctx context.Context, root string) (*Memory, error) {
	return openServing(ctx, root, "")
}

func openServing(ctx context.Context, root, repo string) (*Memory, error) {
	m, err := openTree(ctx, root, repo)
	if err != nil {
		return nil, err
	}
	ctx, m.stopPreparing = context.WithCancel(ctx)
	m.prepared = make(chan struct{})
	go func() {
		defer close(m.prepared)
		for {
			m.prepareErr = m.prepare(ctx)
			if !indexBusy(m.prepareErr) || ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(prepareWait):
			}
		}
	}()
	// Any other failure is reported here, as Open reports it.
	if err := m.ready(ctx); err != nil && !errors.Is(err, ErrIndexPreparing) {
		m.Close()
		return nil, err
	}
	return m, nil
}

// usable is ready once the index is prepared.
func (m *Memory) usable() error {
	if m.prepareErr != nil {
		return m.prepareErr
	}
	return m.checkIndex()
}

// indexBusy reports that another process held the index: worth another try.
func indexBusy(err error) bool {
	return errors.Is(err, flock.ErrHeld) || leankghome.IsBusy(err)
}

// ready waits a short time for the index of a serving handle. Every exported
// method that touches index.db calls it first: the preparation holds the one
// connection, and a half-built index must not answer.
func (m *Memory) ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.prepared == nil {
		return m.checkIndex()
	}
	select {
	case <-m.prepared:
		return m.usable()
	default:
	}
	select {
	case <-m.prepared:
		return m.usable()
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(prepareWait):
		return ErrIndexPreparing
	}
}
