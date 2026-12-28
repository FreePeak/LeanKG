package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/maintain"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/watch"
)

// cmdWriter is the W2 writer role: one index pass, then watch loop. Pairs
// with `leankg serve --read-only` (WAL readers never block the writer).
func cmdWriter(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("writer", flag.ContinueOnError)
	project := fs.String("project", "", "project directory (default cwd)")
	if _, err := parseInterspersed("writer", fs, args, 0); err != nil {
		return err
	}
	dir := *project
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("resolve cwd: %v", err)
		}
	}

	st, dir, err := openWriterStore(ctx, dir)
	if err != nil {
		return fmt.Errorf("open store: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %v", err)
	}
	langReg := langs.DefaultRegistry()
	if _, aerr := langReg.Activate(ctx, dir); aerr != nil {
		return fmt.Errorf("language detection: %v", aerr)
	}
	unlock, err := index.Lock(ctx, dir)
	if err != nil {
		return fmt.Errorf("initial index: %w", err)
	}
	res, err := index.IndexDirWith(ctx, st, dir, langReg)
	unlock()
	if err != nil {
		return fmt.Errorf("initial index: %v", err)
	}
	log.Printf("writer: initial index %s: files=%d elements=%d relationships=%d skipped=%d failed=%d %s",
		dir, res.Files, res.Elements, res.Relationships, res.Skipped, res.Failed, res.NotPresentNote())

	w, err := watch.Start(ctx, st, dir, watch.Options{
		Registry: langReg,
		OnEvent: func(path, kind string) {
			log.Printf("writer: %s %s", kind, path)
		},
	})
	if err != nil {
		return fmt.Errorf("watch: %v", err)
	}

	// Same maintenance pass `serve` runs, over the writer's own handle: the
	// writer is the process that actually produces the garbage (DeleteByFile
	// on every re-index), so it is the one that should hand the space back.
	//
	// The writer also passes the keep set for the stale-collection sweep,
	// which it used to omit entirely: with no keep list the sweep skipped
	// that step, so an abandoned embedding collection was never pruned —
	// the machinery existed and its trigger never fired. The live
	// collection is derived per pass from the store's own embed-run
	// history (the newest run names the collection the project is
	// embedded under), because the live collection changes when the
	// project is re-embedded under a new model: a keep set frozen at
	// start-up would delete the CURRENT collection.
	interval := maintain.IntervalFromEnv(os.Getenv)
	if interval > 0 {
		log.Printf("writer: maintenance every %s (0 disables)", interval)
	}
	fleet := maintain.RunFleet(ctx, func() []maintain.Target {
		return []maintain.Target{{Store: st, Dir: dir}}
	}, maintain.Options{
		Logf: log.Printf,
		KeepModelIDsFunc: func(ctx context.Context, b maintain.Store) []string {
			id, err := store.CurrentModelID(ctx, b)
			if err != nil || id == "" {
				return nil
			}
			return []string{id}
		},
	}, interval, maintain.FirstIdle)
	log.Printf("writer: watching %s (Ctrl-C to stop)", dir)
	<-ctx.Done()
	w.Stop()
	joinFleet(fleet, shutdownTimeout)
	return nil
}

// openWriterStore opens the writer's read-write store for dir. It anchors dir
// the way serve does and then goes through the same factory, so the writer
// and serve open one store. It returns the anchored directory, which the
// writer indexes and watches.
func openWriterStore(ctx context.Context, dir string) (store.Backend, string, error) {
	dir = anchorProjectDir(dir)
	st, err := openStore(ctx, dir, "", store.RW)
	return st, dir, err
}

func cmdConnect(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	httpMode := fs.Bool("http", false, "write a remote (HTTP URL) entry instead of stdio")
	url := fs.String("url", "", "remote MCP URL (with --http; default http://localhost:9699/mcp)")
	project := fs.String("project", "", "explicit project path escape hatch (stdio only)")
	tokenEnv := fs.String("token-env", "", "remote entry only: reference this env var (letters, digits, underscore) as the bearer; the token value is never written")
	positional, err := parseInterspersed("connect", fs, args, 1)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("connect requires exactly one client: %s", strings.Join(Clients(), ", "))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home: %v", err)
	}
	cfg := Config{Exe: exePath()}
	if *httpMode {
		cfg.Mode = "http"
		cfg.URL = *url
		if cfg.URL == "" {
			cfg.URL = "http://localhost:9699/mcp"
		}
	} else {
		cfg.Mode = "stdio"
		cfg.Project = *project
	}
	cfg.TokenEnv = *tokenEnv
	if err := WriteClient(home, positional[0], cfg); err != nil {
		return err
	}
	fmt.Printf("connected %s (%s)\n", positional[0], cfg.Mode)
	return nil
}

func cmdInstall(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	target := fs.String("target", "", "client target: "+strings.Join(Clients(), "|"))
	httpMode := fs.Bool("http", false, "remote entry instead of stdio")
	url := fs.String("url", "", "remote MCP URL (with --http)")
	project := fs.String("project", "", "explicit project path (stdio escape hatch)")
	registerCWD := fs.Bool("register-cwd", false, "write a session-start hook running `leankg index --hook <project>` (claude-code)")
	registerMemory := fs.Bool("register-memory", false, "write a session-start hook running `leankg memory hook` (claude-code)")
	hookOnly := fs.Bool("hook-only", false, "with --register-memory or --register-search: write only the hooks, not the MCP entry (claude-code)")
	registerSearch := fs.Bool("register-search", false, "opt in: after a search, `leankg hook search` may add one line of graph facts (claude-code)")
	unregisterSearch := fs.Bool("unregister-search", false, "remove the search hook this tool wrote, leaving other hooks (claude-code)")
	unregisterMemory := fs.Bool("unregister-memory", false, "remove the memory hooks this tool wrote, leaving other hooks (claude-code)")
	if _, err := parseInterspersed("install", fs, args, 0); err != nil {
		return err
	}
	if *target == "" {
		return fmt.Errorf("install requires --target (%s)", strings.Join(Clients(), "|"))
	}
	opts := InstallOptions{HTTP: *httpMode, URL: *url, Project: *project, RegisterCWD: *registerCWD, RegisterMemory: *registerMemory, HookOnly: *hookOnly, UnregisterMemory: *unregisterMemory, RegisterSearch: *registerSearch, UnregisterSearch: *unregisterSearch}
	if err := checkHookOnlyScope(opts); err != nil {
		return err
	}
	if err := checkUnregisterScope(opts); err != nil {
		return err
	}
	if *registerMemory && *target != ClientClaudeCode {
		return fmt.Errorf("register-memory for %s: %w", *target, ErrUnsupportedClient)
	}
	if *registerSearch && *target != ClientClaudeCode {
		return fmt.Errorf("register-search for %s: %w", *target, ErrUnsupportedClient)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home: %v", err)
	}
	cfg := Config{Exe: exePath()}
	if *httpMode {
		cfg.Mode = "http"
		cfg.URL = *url
		if cfg.URL == "" {
			cfg.URL = "http://localhost:9699/mcp"
		}
	} else {
		cfg.Mode = "stdio"
		cfg.Project = *project
	}
	opts.URL = cfg.URL
	if err := Install(home, *target, opts); err != nil {
		return err
	}
	if *unregisterMemory || *unregisterSearch {
		if *unregisterMemory {
			fmt.Printf("unregistered %s session-start memory hooks\n", *target)
		}
		if *unregisterSearch {
			fmt.Printf("unregistered %s search hook\n", *target)
		}
		return nil
	}
	if *registerSearch {
		fmt.Printf("registered %s search hook (undo: leankg install --target %s --unregister-search)\n", *target, *target)
	}
	if *hookOnly {
		if *registerMemory {
			fmt.Printf("registered %s session-start memory hook (MCP config not written)\n", *target)
		}
		return nil
	}
	fmt.Printf("installed %s (%s)%s\n", *target, cfg.Mode, registerHint(*registerCWD))
	return nil
}

func registerHint(on bool) string {
	if on {
		return " + session-start hook"
	}
	return ""
}

func exePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "leankg"
	}
	return exe
}
