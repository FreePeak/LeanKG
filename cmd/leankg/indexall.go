// `leankg index --all` and the input-bound stop of `index --stop-on-eof`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// indexAll runs `index` with args on each registered project that has an
// index, never two at once. One that fails does not stop the rest.
func indexAll(ctx context.Context, args []string) error {
	projects, err := portfolioreg.Projects(ctx, portfolioOptions("", "."))
	if err != nil && !errors.Is(err, portfolioreg.ErrNoRegistry) {
		return fmt.Errorf("index: %w", err)
	}
	var rest []string
	for _, a := range args {
		if a != "--all" && a != "-all" && a != "--all=true" && a != "-all=true" {
			rest = append(rest, a)
		}
	}
	// The shared store file is there for every folder, so ask what it holds.
	probe := store.NewProbe(os.Getenv("LEANKG_DB_ENGINE"))
	defer probe.Close()
	home, _ := userHomeDir() // "": there is none to leave out
	done, failed := 0, 0
	for _, p := range projects {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		why := ""
		switch info, err := os.Stat(p.Dir); {
		case err != nil || !info.IsDir():
			why = "there is no such folder"
		case index.Within(home, p.Dir):
			why = "the home folder, or a folder that holds it, is not indexed as one project"
		default:
			ok, err := probe.Indexed(ctx, anchorProjectDir(p.Dir), projectcfg.PGURL(p.Dir))
			if err != nil {
				fmt.Fprintf(os.Stderr, "index: %s: %v\n", p.Dir, err)
				failed++
				continue
			}
			if !ok {
				why = "no index there"
			}
		}
		if why != "" {
			fmt.Printf("skipped %s: %s\n", p.Dir, why)
			continue
		}
		if err := indexInChild(ctx, append(rest[:len(rest):len(rest)], p.Dir)); err != nil {
			fmt.Fprintf(os.Stderr, "index: %s: %v\n", p.Dir, err)
			failed++
			continue
		}
		done++
	}
	if failed > 0 {
		return fmt.Errorf("index: %d of %d projects failed", failed, done+failed)
	}
	if done == 0 {
		fmt.Println("no registered project has an index; run `leankg index <dir>` first")
	}
	return nil
}

// indexExe is the binary --all runs for each project.
var indexExe = os.Executable

// indexInChild runs `index` in its own process: a run that reaches the memory
// ceiling ends its process, and the list goes on.
func indexInChild(ctx context.Context, args []string) error {
	exe, err := indexExe()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{"index"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = stopGrace
	return cmd.Run()
}

// stopOnClose is ctx with a time budget that is spent when standard input
// closes, which also happens when the process that started this one dies.
func stopOnClose(ctx context.Context) context.Context {
	// A dead reader of the output must not kill the run mid-directory.
	signal.Ignore(syscall.SIGPIPE)
	spent := make(chan struct{})
	in := os.Stdin
	go func() {
		_, _ = io.Copy(io.Discard, in)
		close(spent)
	}()
	return index.WithBudget(ctx, spent)
}

// userHomeDir is where --all finds the home folder it never indexes.
var userHomeDir = os.UserHomeDir
