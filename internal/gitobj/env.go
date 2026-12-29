package gitobj

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// locationVars point git at a repository, object store, index, config file or
// attributes other than those of the directory it is started for. A git hook
// runs with some set; GIT_CONFIG would hide the repository's config from the
// probe of WithoutOwnFilters. What names the user's own configuration and
// programs (GIT_CONFIG_GLOBAL, GIT_CONFIG_SYSTEM, GIT_CONFIG_PARAMETERS,
// GIT_CONFIG_COUNT, GIT_EXEC_PATH, GIT_TRACE*) stays.
var locationVars = []string{
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_CONFIG", "GIT_ATTR_SOURCE",
}

// Env is the environment of a git process started for a project: env, or this
// process's when env is nil, without the location variables.
func Env(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(locationVars, name)
	})
}

// gitEnv is Env plus GIT_OPTIONAL_LOCKS=0, so a read never refreshes or locks
// the index.
func gitEnv() []string {
	return append(Env(nil), "GIT_OPTIONAL_LOCKS=0")
}

// localEnv is gitEnv for a read of what the repository already holds: nothing
// is fetched and no protocol is allowed, so no command that the repository
// configures for a transport runs.
func localEnv() []string {
	return append(gitEnv(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
}

// fixedSettings keep a read from running the repository's fsmonitor program or,
// for a log, its gpg program, and show a submodule by its commit ids alone,
// since a diff inside it would read the submodule's own config. They go as -c,
// which every git reads.
var fixedSettings = []string{
	"-c", "core.fsmonitor=false", "-c", "log.showSignature=false", "-c", "diff.submodule=short",
}

// Command is a git process in dir that reads what the repository already holds,
// fetching nothing.
func Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", slices.Concat(fixedSettings, []string{"-C", dir}, args)...)
	cmd.Env = localEnv()
	return cmd
}

// withConfig adds settings that win over every config file, after those env
// already carries. Unlike -c, a key may hold "=".
func withConfig(env []string, settings [][2]string) []string {
	n := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(v)
		}
	}
	for _, s := range settings {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, s[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, s[1]))
		n++
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n))
}

// ownCommands matches the config keys that name a program git or git-lfs runs
// on a file's content or to move it.
const ownCommands = `^(filter\..*\.(clean|smudge|process)|lfs\.(extension\..*\.(clean|smudge)|customtransfer\..*\.path))$`

// standardLFS holds the filter commands Git LFS installs. Set by a repository
// (`git lfs install --local`), one starts the user's own git-lfs and no more.
var standardLFS = map[string][]string{
	"clean":   {"git-lfs clean -- %f"},
	"smudge":  {"git-lfs smudge -- %f", "git-lfs smudge --skip -- %f"},
	"process": {"git-lfs filter-process", "git-lfs filter-process --skip"},
}

// probeKey is added to the probe's own environment: git lists it only when it
// reads GIT_CONFIG_COUNT (2.31 and later), which the overrides need.
const probeKey = "filter.leankg-probe.clean"

// WithoutOwnFilters is env with the programs that the repository's own config
// (included files too) names for file contents turned off: filter drivers,
// which .gitattributes picks files for, and Git LFS extensions and transfer
// agents. What the user configures outside the repository, such as Git LFS,
// keeps their command. A git too old to be told this is an error.
func WithoutOwnFilters(ctx context.Context, dir string, env []string) ([]string, error) {
	env = Env(env)
	cmd := Command(ctx, dir, "config", "--show-scope", "-z", "--get-regexp", ownCommands)
	cmd.Env = withConfig(env, [][2]string{{probeKey, ""}})
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return env, nil // nothing is configured
	}
	if err != nil {
		return nil, fmt.Errorf("gitobj: git config: %w", err)
	}
	outer, own := map[string]string{}, map[string]string{} // key to command
	overrides := false
	// The records are "scope NUL key LF value NUL".
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		key, value, _ := strings.Cut(fields[i+1], "\n")
		switch scope := fields[i]; {
		case key == probeKey:
			overrides = true
		case scope == "local" || scope == "worktree":
			own[key] = value
		default:
			outer[key] = value
		}
	}
	var settings [][2]string
	for _, key := range slices.Sorted(maps.Keys(own)) {
		driver, name := key[:strings.LastIndex(key, ".")], key[strings.LastIndex(key, ".")+1:]
		filter := strings.HasPrefix(key, "filter.")
		if filter && slices.Contains(standardLFS[name], own[key]) {
			continue
		}
		value, ok := outer[key]
		if !ok && strings.HasPrefix(key, "lfs.extension.") {
			value = "cat" // git-lfs cannot run an empty one
		}
		settings = append(settings, [2]string{key, value})
		if !ok && filter {
			settings = append(settings, [2]string{driver + ".required", "false"})
		}
	}
	if len(settings) > 0 && !overrides {
		return nil, errors.New("gitobj: the repository configures its own filter, which git before 2.31 cannot turn off: upgrade git")
	}
	return withConfig(env, settings), nil
}
