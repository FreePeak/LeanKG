package gitobj

import (
	"os"
	"slices"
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

// localEnv is gitEnv for a read of what the repository already holds: nothing
// is fetched and no protocol is allowed, so no command that the repository
// configures for a transport runs.
func localEnv() []string {
	return append(gitEnv(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
}
