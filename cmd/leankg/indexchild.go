// The index run of a process that serves: `index --worker` in a child, so that
// a run that reaches the memory ceiling ends the child and not the server.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// childRunner indexes into the store that spec opens.
func childRunner(spec store.OpenOptions) index.Runner {
	return func(ctx context.Context, dir string) (res index.Result, err error) {
		if spec.Mode == store.RO {
			return res, errors.New("this server is read-only and indexes nothing")
		}
		exe, err := indexExe()
		if err != nil {
			return res, err
		}
		args := []string{"index", "--worker=" + Version()}
		if wait, ok := index.LockWaitOf(ctx); ok {
			args = append(args, "--lock-wait="+wait.String())
		}
		cmd := exec.CommandContext(ctx, exe, append(args, "--project", spec.ProjectDir, dir)...)
		cmd.Env = append(os.Environ(), workerEnv(spec, dir)...)
		out, err := runStoppable(cmd)
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return res, fmt.Errorf("the leankg binary is gone, restart the server: %w", err)
		case err != nil && strings.Contains(err.Error(), flock.ErrHeld.Error()):
			return res, flock.ErrHeld
		case err != nil:
			return res, err
		}
		lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
		if err := json.Unmarshal(lines[len(lines)-1], &res); err != nil {
			return res, fmt.Errorf("read the result of the index run: %w", err)
		}
		return res, nil
	}
}

// envRunner is childRunner for the store that openStore gives dir now.
func envRunner(dir string) index.Runner {
	return childRunner(store.OpenOptions{ProjectDir: dir, Engine: os.Getenv("LEANKG_DB_ENGINE"),
		PGURL: projectcfg.PGURL(dir), DBPath: projectcfg.StandaloneDBPath(dir), Mode: store.RW})
}

// workerEnv makes the child write the store its parent reads, and keeps the
// parent's distrust of the repository, which the child cannot work out: it does
// not know who reaches the server or what else it serves. Every part of the
// location is set, so the repository's files never choose it.
func workerEnv(spec store.OpenOptions, dir string) []string {
	db := spec.DBPath
	if db == "" {
		db = store.DefaultStorePath(spec.ProjectDir)
	}
	env := []string{"LEANKG_DB_ENGINE=" + spec.Engine, store.StandalonePathEnv + "=" + db, "LEANKG_PG_URL=" + spec.PGURL}
	if setupcfg.Distrust(dir) != "" || setupcfg.Distrust(spec.ProjectDir) != "" {
		env = append(env, setupcfg.NoRepoExecEnv+"=1")
	}
	return env
}

// runStoppable runs an index child that stops when its input closes, which also
// happens when this process dies, and returns the end of its output. The error
// is the last line the child wrote to standard error.
func runStoppable(cmd *exec.Cmd, input ...[]byte) ([]byte, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl-C reaches it as a stop
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	for _, b := range input { // the request, ahead of the close that stops
		go func() { _, _ = stdin.Write(b) }()
	}
	cmd.Cancel = func() error {
		_ = stdin.Close()
		return os.ErrProcessDone // Wait reports how the child ended
	}
	cmd.WaitDelay = stopGrace
	var out, errOut tailBuffer
	if cmd.Stdout == nil {
		cmd.Stdout = &out
	}
	cmd.Stderr = io.MultiWriter(os.Stderr, &errOut)
	if err := cmd.Run(); err != nil {
		line := errOut.lastLine()
		// An older binary put in this one's place knows no worker; it prints its
		// flags after it says so.
		if bytes.Contains(errOut.b, []byte("flag provided but not defined")) {
			return nil, fmt.Errorf("the leankg binary was replaced, restart the server (%w)", err)
		}
		var exit *exec.ExitError
		switch {
		case line == "":
			return nil, err
		case errors.As(err, &exit) && exit.ExitCode() == 1: // it said why
			return nil, errors.New(line)
		}
		return nil, fmt.Errorf("%s (%w)", line, err) // it crashed
	}
	return out.b, nil
}

// endWithParent stops the run when in closes, which is how a parent asks for it
// and what its death does, and ends the process after grace if the run has not.
func endWithParent(in io.Reader, grace time.Duration, cancel context.CancelFunc, exit func(int)) {
	_, _ = io.Copy(io.Discard, in)
	cancel()
	time.AfterFunc(grace, func() { exit(1) })
}

// lockWithin takes the index lock of dir: it waits as long as wait says, "" for
// as long as ctx lasts.
func lockWithin(ctx context.Context, dir, wait string) (func(), error) {
	if wait == "" {
		return index.Lock(ctx, dir)
	}
	d, err := time.ParseDuration(wait)
	if err != nil {
		return nil, err
	}
	if d <= 0 {
		return index.TryLock(dir)
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return index.Lock(ctx, dir)
}

// indexWorker is `index --worker`: the extraction a server of version asks for
// and nothing else of `index`. Its last line is the result.
func indexWorker(ctx context.Context, version, wait, storeDir, dir string) error {
	if version != Version() {
		return fmt.Errorf("the leankg binary is version %s and the server is %s: restart the server", Version(), version)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	signal.Ignore(syscall.SIGPIPE)
	go endWithParent(os.Stdin, stopGrace, cancel, os.Exit)
	unlock, err := lockWithin(ctx, dir, wait)
	if err != nil {
		return err
	}
	defer unlock()
	if os.Getenv("GOGC") == "" {
		defer debug.SetGCPercent(debug.SetGCPercent(indexGCPercent))
	}
	noteStopsAt(parentStore(storeDir))
	defer guardIndexRun()()
	st, err := openStoreOfParent(ctx, storeDir)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	reg := langs.DefaultRegistry()
	if _, err := reg.Activate(ctx, dir); err != nil {
		return fmt.Errorf("language detection: %w", err)
	}
	res, err := index.IndexDirWith(ctx, st, dir, reg)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(res)
}
