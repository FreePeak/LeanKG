// `leankg index --all`, `index --repos` and the input-bound stop of `index --stop-on-eof`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// indexAll runs `index` with args on each registered project that has an
// index, never two at once. One that fails does not stop the rest.
func indexAll(ctx context.Context, args []string) error {
	projects, err := portfolioreg.ProjectsToWrite(ctx, portfolioOptions("", "."))
	if err != nil && !errors.Is(err, portfolioreg.ErrNoRegistry) {
		return fmt.Errorf("index: %w", err)
	}
	rest := childArgs(args, "all", "")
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

// childArgs are args without the flag that named the list, and without dir.
func childArgs(args []string, list, dir string) []string {
	return slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		return a == dir || strings.HasPrefix(a, "-") && (name == list || strings.HasPrefix(name, list+"="))
	})
}

// indexRepos runs `index` with args on each repository below dir, each in its
// own process. One indexed before keeps the folder it is registered with.
func indexRepos(ctx context.Context, dir string, args []string) error {
	root := index.CanonicalRoot(dir)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("index: %s is not a folder", dir)
	}
	if home, _ := userHomeDir(); index.Within(home, root) {
		return errors.New("index: the home folder, or a folder that holds it, is not searched; name a folder inside it")
	}
	known, err := portfolioreg.ProjectsToWrite(ctx, portfolioOptions("", "."))
	if err != nil && !errors.Is(err, portfolioreg.ErrNoRegistry) {
		return fmt.Errorf("index: %w", err)
	}
	found := index.FindRepos(ctx, root)
	for _, limit := range found.Limits {
		fmt.Println(limit)
	}
	if len(found.Paths) == 0 {
		return fmt.Errorf("index: no repository below %s", dir)
	}
	probe := store.NewProbe(os.Getenv("LEANKG_DB_ENGINE"))
	defer probe.Close()
	rest := childArgs(args, "repos", dir)
	added, updated, failed := 0, 0, 0
	for _, rel := range found.Paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sub := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Stat(sub); err == nil {
			for _, p := range known {
				if other, err := os.Stat(p.Dir); err == nil && os.SameFile(info, other) {
					sub = p.Dir
					break
				}
			}
		}
		// A store that cannot be asked is for the run to report.
		had, _ := probe.Indexed(ctx, anchorProjectDir(sub), projectcfg.PGURL(sub))
		if err := indexInChild(ctx, append(rest[:len(rest):len(rest)], sub)); err != nil {
			fmt.Fprintf(os.Stderr, "index: %s: %v\n", rel, err)
			failed++
		} else if had {
			updated++
		} else {
			added++
		}
	}
	fmt.Printf("%d new, %d updated\n", added, updated)
	if failed > 0 {
		return fmt.Errorf("index: %d of %d repositories failed", failed, len(found.Paths))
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
