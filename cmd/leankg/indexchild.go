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
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"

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
		cmd := exec.CommandContext(ctx, exe, "index", "--worker", "--project", spec.ProjectDir, dir)
		cmd.Env = append(os.Environ(), workerEnv(spec, dir)...)
		out, err := runStoppable(cmd)
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if err != nil {
			return res, err
		}
		lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
		if err := json.Unmarshal(lines[len(lines)-1], &res); err != nil {
			return res, fmt.Errorf("read the result of the index run: %w", err)
		}
		return res, nil
	}
}

// envRunner is childRunner for the store that openStore gives dir.
func envRunner(dir string) index.Runner {
	return childRunner(store.OpenOptions{ProjectDir: dir, Mode: store.RW})
}

// workerEnv makes the child write the store its parent reads, and keeps the
// parent's distrust of the repository, which the child cannot work out: it does
// not know who reaches the server or what else it serves.
func workerEnv(spec store.OpenOptions, dir string) []string {
	var env []string
	set := func(name, value string) {
		if value != "" {
			env = append(env, name+"="+value)
		}
	}
	db, url := spec.DBPath, spec.PGURL
	if db == "" {
		db = projectcfg.StandaloneDBPath(spec.ProjectDir)
	}
	if url == "" {
		url = projectcfg.PGURL(spec.ProjectDir)
	}
	set("LEANKG_DB_ENGINE", spec.Engine)
	set(store.StandalonePathEnv, db)
	set("LEANKG_PG_URL", url)
	if setupcfg.Distrust(dir) != "" || setupcfg.Distrust(spec.ProjectDir) != "" {
		set(setupcfg.NoRepoExecEnv, "1")
	}
	return env
}

// runStoppable runs an index child that stops when its input closes, which also
// happens when this process dies, and returns the end of its output. The error
// is the last line the child wrote to standard error.
func runStoppable(cmd *exec.Cmd) ([]byte, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl-C reaches it as a stop
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	cmd.Cancel = func() error {
		_ = stdin.Close()
		return os.ErrProcessDone // Wait reports how the child ended
	}
	cmd.WaitDelay = stopGrace
	var out, errOut tailBuffer
	cmd.Stdout, cmd.Stderr = &out, io.MultiWriter(os.Stderr, &errOut)
	if err := cmd.Run(); err != nil {
		if line := errOut.lastLine(); line != "" {
			return nil, errors.New(line)
		}
		return nil, err
	}
	return out.b, nil
}

// indexWorker is `index --worker`: the extraction a server asks for and nothing
// else of `index`. Its last line is the result.
func indexWorker(ctx context.Context, storeDir, dir string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	signal.Ignore(syscall.SIGPIPE)
	in := os.Stdin
	go func() {
		_, _ = io.Copy(io.Discard, in)
		cancel()
	}()
	unlock, err := index.Lock(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()
	if os.Getenv("GOGC") == "" {
		defer debug.SetGCPercent(debug.SetGCPercent(indexGCPercent))
	}
	defer guardIndexRun()()
	st, err := openStore(ctx, storeDir, "", store.RW)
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
