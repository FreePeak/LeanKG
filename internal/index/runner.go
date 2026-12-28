package index

import (
	"context"
	"time"
)

// Runner indexes the tree at dir into one store, as IndexDirWith does. A
// long-living process gets one that works in a child process, because an
// extraction that runs away must end a process that can be spared. The runner
// takes the index lock of dir itself: its caller must not hold it.
type Runner func(ctx context.Context, dir string) (Result, error)

type lockWaitKey struct{}

// WithLockWait tells a Runner how long to wait for another writer before it
// gives up with flock.ErrHeld; without it the run waits as long as ctx lasts.
func WithLockWait(ctx context.Context, wait time.Duration) context.Context {
	return context.WithValue(ctx, lockWaitKey{}, wait)
}

// LockWaitOf is the wait WithLockWait set.
func LockWaitOf(ctx context.Context) (time.Duration, bool) {
	wait, ok := ctx.Value(lockWaitKey{}).(time.Duration)
	return wait, ok
}
