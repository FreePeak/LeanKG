// The git webhook's wiring into serve (the HTTP side is internal/webhook): the
// update takes the index lock and fast-forwards the checkout, then a child
// `leankg index` writes the graph.
package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/sources"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/summarize"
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
		// The fetch runs without the index lock: a remote that hangs must
		// not stop every other writer of this store.
		if commit, err := sources.Fetch(ctx, dir); err != nil {
			return commit, err
		}
		commit, err := fastForwardLocked(ctx, dir)
		if err != nil {
			return commit, err
		}
		reportUnusedConfig(dir)
		ictx, cancel := context.WithTimeout(ctx, webhookIndexTimeout)
		defer cancel()
		cmd := exec.CommandContext(ictx, exe, "index", dir)
		cmd.Dir = dir
		cmd.Env = webhookChildEnv(env(dir))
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

// reportUnusedConfig says in the serving process's log what of the pushed
// configuration of dir is not used: the child's output is kept only when it
// fails.
func reportUnusedConfig(dir string) {
	// Resolving a store setting logs the one that is ignored.
	_ = store.StandaloneDBPath(dir)
	_ = projectcfg.PGURL(dir)
	for _, path := range []string{projectcfg.ConfigPath(dir), projectcfg.ConfigPath(filepath.Join(dir, ".leankg"))} {
		if err := setupcfg.ConfineRepoFile(dir, path); err != nil {
			log.Printf("config: not read or rewritten: %v", err)
		}
	}
}

// webhookChildVars are the variables a child index gets besides LEANKG_*: what
// a process and git need to run, and how the embed provider is reached.
var webhookChildVars = []string{
	"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "TEMP", "TMP", "LANG", "TZ", "SYSTEMROOT",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
	"http_proxy", "https_proxy", "no_proxy", "all_proxy",
	"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM",
	"GOMAXPROCS", "GOMEMLIMIT", "GOGC", "LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH",
}

// webhookChildEnv reduces the server's environment to what indexing needs: the
// content it indexes was pushed by someone else, so it gets no webhook secret,
// token or key it has no use for, and it may run nothing that content names.
func webhookChildEnv(server []string) []string {
	set := map[string]string{}
	for _, kv := range server {
		name, value, _ := strings.Cut(kv, "=")
		set[name] = value
	}
	postgres := set["LEANKG_DB_ENGINE"] == store.EnginePostgres
	needed := func(name string) bool {
		switch {
		case name == setupcfg.WebhookSecretEnv, name == setupcfg.ServeSetupEnv, name == setupcfg.NoRepoExecEnv,
			strings.HasPrefix(name, "LEANKG_TOKEN_"), strings.HasPrefix(name, "LEANKG_ADMIN_"):
			return false
		case strings.HasPrefix(name, "LEANKG_LLM_"):
			return set[summarize.AfterIndexEnv] != ""
		case name == "LEANKG_PG_URL", strings.HasPrefix(name, "PG"):
			return postgres
		}
		return strings.HasPrefix(name, "LEANKG_") || strings.HasPrefix(name, "LC_") ||
			strings.HasPrefix(name, "XDG_") || slices.Contains(webhookChildVars, name)
	}
	var out []string
	for _, kv := range server {
		if name, _, _ := strings.Cut(kv, "="); needed(name) {
			out = append(out, kv)
		}
	}
	return append(out, setupcfg.NoRepoExecEnv+"=1")
}

// fastForwardLocked moves the checkout under the index lock, so no index run
// sees it move. The child takes the lock again itself, and refuses there when
// the checkout holds a link out of it.
func fastForwardLocked(ctx context.Context, dir string) (string, error) {
	unlock, err := index.LockToUpdate(ctx, dir)
	if err != nil {
		return "", fmt.Errorf("index lock: %w", err)
	}
	defer unlock()
	return sources.FastForward(ctx, dir)
}
