// Updating a checkout a server already has: fetch, then a fast-forward of the
// current branch and nothing else.

package sources

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// FastForward brings the checkout at dir up to its current branch's upstream
// without merging or rewriting anything. A dirty tree (untracked files aside), a
// detached HEAD or a branch that cannot fast-forward is an error that leaves the
// checkout as it was. It returns the commit HEAD names afterwards, on failure
// the unchanged one. Credentials are the server's own git configuration; git
// never prompts.
func FastForward(ctx context.Context, dir string) (string, error) {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	git := func(args ...string) (string, error) {
		out, stderr, err := runGitEnv(ctx, dir, env, args...)
		if err != nil {
			return "", gitError("git "+args[0], stderr, err, "")
		}
		return strings.TrimSpace(out), nil
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	dirty, err := git("status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return head, err
	}
	if dirty != "" {
		first, _, _ := strings.Cut(dirty, "\n")
		return head, fmt.Errorf("working tree has uncommitted changes (%s); commit or discard them on the server", first)
	}
	if _, err := git("fetch", "--quiet"); err != nil {
		return head, err
	}
	if _, err := git("merge", "--ff-only", "--quiet", "@{upstream}"); err != nil {
		return head, err
	}
	return git("rev-parse", "HEAD")
}
