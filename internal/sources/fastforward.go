// Updating a checkout a server already has: fetch, then a fast-forward of the
// current branch and nothing else.

package sources

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
)

// Fetch brings the remote-tracking refs of the checkout at dir up to date and
// returns the commit HEAD names. HEAD and the working tree stay as they are, so
// it needs no index lock, however long the remote takes. Credentials are the
// server's own git configuration; git never prompts.
func Fetch(ctx context.Context, dir string) (string, error) {
	git, err := checkoutGit(ctx, dir)
	if err != nil {
		return "", err
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	_, err = git("fetch", "--quiet")
	return head, err
}

// FastForward moves the checkout at dir up to its current branch's fetched
// upstream without merging or rewriting anything. A dirty tree (untracked files
// aside), a detached HEAD or a branch that cannot fast-forward is an error that
// leaves the checkout as it was. It returns the commit HEAD names afterwards, on
// failure the unchanged one.
func FastForward(ctx context.Context, dir string) (string, error) {
	git, err := checkoutGit(ctx, dir)
	if err != nil {
		return "", err
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	dirty, err := git("status", "--porcelain", "--untracked-files=no", "--ignore-submodules=dirty")
	if err != nil {
		return head, err
	}
	if dirty != "" {
		first, _, _ := strings.Cut(dirty, "\n")
		return head, fmt.Errorf("working tree has uncommitted changes (%s); commit or discard them on the server", first)
	}
	if _, err := git("merge", "--ff-only", "--quiet", "--no-stat", "@{upstream}"); err != nil {
		return head, err
	}
	return git("rev-parse", "HEAD")
}

// checkoutGit runs git commands in the server's checkout at dir.
func checkoutGit(ctx context.Context, dir string) (func(args ...string) (string, error), error) {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// The server's ssh command stays too: it is how a deploy key is configured.
	env, err := gitobj.WithoutOwnFilters(ctx, dir, env)
	if err != nil {
		return nil, err
	}
	return func(args ...string) (string, error) {
		out, stderr, err := runGitEnv(ctx, dir, env, args...)
		if err != nil {
			return "", gitError("git "+args[0], stderr, err, "")
		}
		return strings.TrimSpace(out), nil
	}, nil
}
