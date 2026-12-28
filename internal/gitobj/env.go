package gitobj

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// locationVars point git at a repository, object store or index other than
// those of the directory it is started for. A git hook runs with some set.
var locationVars = []string{
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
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

// LocalEnv is gitEnv for a read of what the repository already holds: nothing
// is fetched and no protocol is allowed, so no command that the repository
// configures for a transport runs. Nor does its fsmonitor program or, for a
// log, its gpg program. A submodule is shown by its commit ids alone, since a
// diff inside it would read the submodule's own config.
func LocalEnv() []string {
	env := append(gitEnv(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
	return withConfig(env, [][2]string{
		{"core.fsmonitor", "false"}, {"log.showSignature", "false"}, {"diff.submodule", "short"},
	})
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

// WithoutOwnFilters is env with the filter drivers that the repository's own
// config (included files too) defines turned off: .gitattributes picks the
// files they run on, and a driver may be any command. A driver the user
// configures outside the repository, such as Git LFS, keeps their command.
func WithoutOwnFilters(ctx context.Context, dir string, env []string) ([]string, error) {
	env = Env(env)
	cmd := gitCommand(ctx, dir, "config", "--show-scope", "-z", "--get-regexp", `^filter\..*\.(clean|smudge|process)$`)
	cmd.Env = env
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return env, nil // no filter is configured
	}
	if err != nil {
		return nil, fmt.Errorf("gitobj: git config: %w", err)
	}
	outer := map[string]string{} // key to the user's command
	var own []string
	// The records are "scope NUL key LF value NUL".
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		key, value, _ := strings.Cut(fields[i+1], "\n")
		if scope := fields[i]; scope == "local" || scope == "worktree" {
			own = append(own, key)
		} else {
			outer[key] = value
		}
	}
	var settings [][2]string
	for _, key := range own {
		value, ok := outer[key]
		settings = append(settings, [2]string{key, value})
		if !ok {
			settings = append(settings, [2]string{key[:strings.LastIndex(key, ".")] + ".required", "false"})
		}
	}
	return withConfig(env, settings), nil
}
