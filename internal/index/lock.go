package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// The index lock of one project store: at most one process writes a project's
// graph at a time. Two concurrent runs lose relationships for good, because the
// orphan sweep of one run removes edges into a file the other has deleted and
// not yet rewritten. Every writer (index, refresh, import, watch, start-up
// auto-index, the maintenance reconcile and sweep, a received push) takes it.
//
// It is one lock per project directory, also in the shared store: every row an
// index writes or sweeps is scoped to its project.

// LockWait is how long a caller that reports back (MCP import, gc, vacuum)
// waits for another writer before it gives up.
const LockWait = 2 * time.Minute

// leanKGWrites are what an index writes at .leankg: the directory itself ("")
// and the files in it.
var leanKGWrites = []string{"", "index.lock", "config.json", "embed.lock", "leankg.db", "leankg.db-wal", "leankg.db-shm", "leankg.db-journal", "summarize"}

// LockPath is the lock file of the project at projectDir.
func LockPath(projectDir string) string {
	return filepath.Join(projectDir, ".leankg", "index.lock")
}

// TryLock takes the lock without waiting. It returns flock.ErrHeld when another
// writer has it. The returned func releases the lock.
func TryLock(projectDir string) (func(), error) {
	return acquire(projectDir, flock.TryLock)
}

// TryStartLock is held by a server while its automatic run of a project is in a
// child, so that no other server starts one. It lives under the LeanKG home:
// nothing is written into the project for it.
func TryStartLock(projectDir string) (func(), error) {
	path, err := homeLockPath(projectDir)
	if err != nil {
		return nil, err
	}
	return flock.TryLock(path + ".start")
}

// Lock waits for the lock until ctx is done.
func Lock(ctx context.Context, projectDir string) (func(), error) {
	return acquire(projectDir, func(path string) (func(), error) { return flock.LockContext(ctx, path) })
}

// LockToUpdate is Lock for whoever moves the checkout itself. A pushed link that
// Lock refuses must not stop the push that removes it, so the project's lock
// file is then left alone and the one under the LeanKG home guards alone.
// Nothing may be indexed under it: an index takes Lock and is refused.
func LockToUpdate(ctx context.Context, projectDir string) (func(), error) {
	unlock, err := Lock(ctx, projectDir)
	var link refusedLink
	if !errors.As(err, &link) {
		return unlock, err
	}
	path, err := homeLockPath(projectDir)
	if err != nil {
		return nil, err
	}
	return flock.LockContext(ctx, path)
}

// refusedLink is the refusal of a lock that would write through a link.
type refusedLink struct{ error }

// acquire takes the two files of the lock, always in this order:
//
//  1. <LeanKG home>/locks/<hash of the resolved project path>.lock, which every
//     process can create, whether or not it can write the project;
//  2. LockPath, when this process can open it for writing.
//
// So processes with one LeanKG home, and therefore one shared store, always
// exclude each other, also when only some of them can write the project (a
// sandbox, a read-only mount). Processes with different homes (another user)
// exclude each other only when both can write LockPath; one that cannot writes
// its own home's store, so only a PostgreSQL store is then unguarded.
func acquire(projectDir string, take func(string) (func(), error)) (func(), error) {
	releaseHome := func() {}
	path, homeErr := homeLockPath(projectDir)
	if homeErr == nil {
		var release func()
		if release, homeErr = take(path); homeErr == nil {
			releaseHome = release
		} else if errors.Is(homeErr, flock.ErrHeld) {
			return nil, homeErr
		}
	}
	releaseProject, err := takeProject(projectDir, take)
	switch {
	case err == nil:
		return func() { releaseProject(); releaseHome() }, nil
	case homeErr == nil && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)):
		return releaseHome, nil
	}
	releaseHome()
	return nil, err
}

func takeProject(projectDir string, take func(string) (func(), error)) (func(), error) {
	// Every writer takes this lock first, so none of them writes through a
	// pushed link.
	for _, name := range leanKGWrites {
		if err := setupcfg.ConfineRepoFile(projectDir, filepath.Join(projectDir, ".leankg", name)); err != nil {
			return nil, refusedLink{err}
		}
	}
	path := LockPath(projectDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create .leankg: %w", err)
	}
	return take(path)
}

// homeLockPath is the project's lock file under the LeanKG home.
func homeLockPath(projectDir string) (string, error) {
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	sum := sha256.Sum256([]byte(abs))
	dir := filepath.Join(leankghome.Dir(), "locks")
	if err := os.MkdirAll(dir, leankghome.DirMode); err != nil {
		return "", fmt.Errorf("create lock directory: %w", err)
	}
	return filepath.Join(dir, hex.EncodeToString(sum[:8])+".lock"), nil
}
