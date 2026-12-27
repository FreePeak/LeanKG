// The git webhook's wiring into serve (the HTTP side is internal/webhook): the
// update takes the index lock and fast-forwards the checkout, then a child
// `leankg index` writes the graph.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/sources"
)

const (
	// webhookIndexTimeout bounds one child index; git has its own deadline
	// (LEANKG_GIT_TIMEOUT).
	webhookIndexTimeout = time.Hour
	// webhookStopDelay is how long an interrupted child index has to stop.
	webhookStopDelay = 10 * time.Second
)

// registeredProject resolves a bare name to the one registered project with
// that directory name. A path, an unknown or a shared name resolves to nothing.
func registeredProject(router *projects.Router) func(string) (string, bool) {
	return func(name string) (string, bool) {
		var dirs []string
		for _, d := range router.List() {
			if filepath.Base(d) == name {
				dirs = append(dirs, d)
			}
		}
		if len(dirs) != 1 {
			return "", false
		}
		return dirs[0], true
	}
}

// updateAndIndex is one webhook run. The index runs in a child process of exe,
// not in serve: it is the same command an operator or a worker runs, under the
// same lock, so a hosted server's routed stores stay read-only in the serving
// process.
func updateAndIndex(exe string, env func(dir string) []string) func(context.Context, string) (string, error) {
	return func(ctx context.Context, dir string) (string, error) {
		commit, err := fastForwardLocked(ctx, dir)
		if err != nil {
			return commit, err
		}
		ictx, cancel := context.WithTimeout(ctx, webhookIndexTimeout)
		defer cancel()
		cmd := exec.CommandContext(ictx, exe, "index", dir)
		cmd.Dir = dir
		cmd.Env = env(dir)
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = webhookStopDelay
		out, err := cmd.CombinedOutput()
		if err != nil {
			lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
			return commit, fmt.Errorf("index: %w: %s", err, lines[len(lines)-1])
		}
		return commit, nil
	}
}

// fastForwardLocked moves the checkout under the index lock, so no index run
// sees it move. The child takes the lock again itself.
func fastForwardLocked(ctx context.Context, dir string) (string, error) {
	lockPath, err := indexLockPath(dir)
	if err != nil {
		return "", err
	}
	unlock, err := flock.LockContext(ctx, lockPath)
	if err != nil {
		return "", fmt.Errorf("index lock: %w", err)
	}
	defer unlock()
	return sources.FastForward(ctx, dir)
}
