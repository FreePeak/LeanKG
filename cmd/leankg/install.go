// `leankg install --target <client>` (FR-ZCP-04): one-shot client setup —
// write the client's MCP config and optionally register the CWD hook.
// The stdio entry contract matches `leankg connect` projectless: command is
// the current executable + ["serve", "--stdio"] with no --project flag (the
// server resolves the project from its process cwd); opts.Project is the
// escape hatch and the only way a --project flag is emitted.
package main

import (
	"errors"
	"os"

	"github.com/FreePeak/LeanKG/internal/cliexit"
)

// errHookOnlyScope refuses --hook-only with a flag it cannot honour: it writes
// only the memory or search hooks, so --register-cwd, --http, --url and
// --project have nothing to write. cmdInstall and Install share this message.
var errHookOnlyScope = errors.New("--hook-only needs --register-memory or --register-search and no --register-cwd, --http, --url or --project")

// checkHookOnlyScope returns the usage refusal (exit 2) when opts sets HookOnly
// with a flag outside its scope, and nil otherwise.
func checkHookOnlyScope(opts InstallOptions) error {
	if opts.HookOnly && (!opts.RegisterMemory && !opts.RegisterSearch || opts.RegisterCWD || opts.HTTP || opts.URL != "" || opts.Project != "") {
		return cliexit.Usage(errHookOnlyScope)
	}
	return nil
}

// errUnregisterScope refuses an --unregister flag with a flag it cannot combine:
// unregistering only removes hooks and writes nothing else.
var errUnregisterScope = errors.New("--unregister-memory and --unregister-search cannot be combined with --register-memory, --register-search, --register-cwd, --hook-only, --http, --url or --project")

// checkUnregisterScope returns the usage refusal (exit 2) when opts sets
// an unregister flag with another install flag, and nil otherwise.
func checkUnregisterScope(opts InstallOptions) error {
	if (opts.UnregisterMemory || opts.UnregisterSearch) && (opts.RegisterSearch || opts.RegisterMemory || opts.RegisterCWD || opts.HookOnly || opts.HTTP || opts.URL != "" || opts.Project != "") {
		return cliexit.Usage(errUnregisterScope)
	}
	return nil
}

// InstallOptions tunes Install.
type InstallOptions struct {
	HTTP             bool   // advertise a remote HTTP transport instead of stdio
	URL              string // remote MCP endpoint URL (required when HTTP)
	Project          string // optional --project escape hatch (stdio only)
	RegisterCWD      bool   // also register the SessionStart index hook (claude-code only)
	RegisterMemory   bool   // also register the memory hooks (claude-code only)
	HookOnly         bool   // with RegisterMemory or RegisterSearch: register only those hooks and write no MCP entry
	UnregisterMemory bool   // remove the memory hooks only (claude-code only)
	RegisterSearch   bool   // also register the search hook (claude-code only)
	UnregisterSearch bool   // remove the search hook only (claude-code only)
}

// CurrentCommand returns the stdio command path: the current executable when
// resolvable, else bare "leankg" (relying on PATH).
func CurrentCommand() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "leankg"
}

// Install writes the leankg MCP entry for target (one of Clients()) under
// homeDir and, when opts.RegisterCWD or opts.RegisterMemory is set, registers
// the matching Claude Code SessionStart hook; opts.RegisterSearch registers the
// search hook. With opts.HookOnly it writes only the memory and search hooks. Unknown targets are rejected with the valid set named.
func Install(homeDir, target string, opts InstallOptions) error {
	if err := checkHookOnlyScope(opts); err != nil {
		return err
	}
	if err := checkUnregisterScope(opts); err != nil {
		return err
	}
	if opts.UnregisterMemory || opts.UnregisterSearch {
		if opts.UnregisterMemory {
			if err := UnregisterMemory(homeDir, target, CurrentCommand()); err != nil {
				return err
			}
		}
		if opts.UnregisterSearch {
			return UnregisterSearch(homeDir, target, CurrentCommand())
		}
		return nil
	}
	if opts.HookOnly {
		return registerOptionalHooks(homeDir, target, CurrentCommand(), opts)
	}
	cfg := Config{Mode: "stdio", Exe: CurrentCommand(), Project: opts.Project}
	if opts.HTTP {
		cfg.Mode, cfg.Exe, cfg.URL = "http", "", opts.URL
	}
	if err := WriteClient(homeDir, target, cfg); err != nil {
		return err
	}
	if opts.RegisterCWD {
		if err := RegisterCWD(homeDir, target, cfg.Exe); err != nil {
			return err
		}
	}
	return registerOptionalHooks(homeDir, target, cfg.Exe, opts)
}

// registerOptionalHooks registers the memory and search hooks opts asks for.
func registerOptionalHooks(homeDir, target, exe string, opts InstallOptions) error {
	if opts.RegisterMemory {
		if err := RegisterMemory(homeDir, target, exe); err != nil {
			return err
		}
	}
	if opts.RegisterSearch {
		return RegisterSearch(homeDir, target, exe)
	}
	return nil
}
