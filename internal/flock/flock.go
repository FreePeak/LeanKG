// Package flock takes exclusive advisory locks on lock files: the single-flight
// guard for commands that must not run twice against one store. The lock is an
// flock(2) on an open file, so the kernel releases it when the holder exits,
// however it exits. Like the watch and embed locks it uses syscall.Flock, which
// builds on the linux and darwin release targets only.
package flock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// ErrHeld is returned by TryLock when another holder has the lock.
var ErrHeld = errors.New("flock: lock is held")

// TryLock takes an exclusive lock on path without waiting, creating the file if
// it is missing. It returns ErrHeld when another holder has the lock. The
// returned func releases the lock.
func TryLock(path string) (func(), error) {
	return lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
}

// Lock takes an exclusive lock on path, waiting for any holder to release it.
// The returned func releases the lock.
func Lock(path string) (func(), error) {
	return lock(path, syscall.LOCK_EX)
}

// Acquire takes the lock on path. With wait it blocks like Lock; without, a held
// lock returns busy, the caller's own name for that condition.
func Acquire(path string, wait bool, busy error) (func(), error) {
	if wait {
		return Lock(path)
	}
	release, err := TryLock(path)
	if errors.Is(err, ErrHeld) {
		return nil, busy
	}
	return release, err
}

// pollInterval is how often LockContext retries a held lock.
const pollInterval = 100 * time.Millisecond

// LockContext is Lock that gives up when ctx is done. flock(2) cannot be
// interrupted, so it retries TryLock. Its error then matches both ErrHeld and
// ctx.Err().
func LockContext(ctx context.Context, path string) (func(), error) {
	for {
		unlock, err := TryLock(path)
		if !errors.Is(err, ErrHeld) {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %s: %w", ErrHeld, path, ctx.Err())
		case <-time.After(pollInterval):
		}
	}
}

// LockFileContext is LockContext on a file the caller opened, for one that must
// be opened through an os.Root. It owns f: release closes it, and so does a
// failure.
func LockFileContext(ctx context.Context, f *os.File) (func(), error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return releaser(f), nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("flock: %w", err)
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("%w: %w", ErrHeld, ctx.Err())
		case <-time.After(pollInterval):
		}
	}
}

func releaser(f *os.File) func() {
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}

func lock(path string, how int) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("flock: open %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		if how&syscall.LOCK_NB != 0 && errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, fmt.Errorf("flock: %s: %w", path, err)
	}
	return releaser(f), nil
}
