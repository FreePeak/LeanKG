// Updating a checkout a server already has: fetch, then a fast-forward of the
// current branch and nothing else.

package sources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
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
	dirty, err := git("status", "--porcelain", "--untracked-files=no")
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
	noFilters, err := withoutOwnFilters(ctx, dir, env)
	if err != nil {
		return nil, err
	}
	return func(args ...string) (string, error) {
		out, stderr, err := runGitEnv(ctx, dir, env, append(slices.Clone(noFilters), args...)...)
		if err != nil {
			return "", gitError("git "+args[0], stderr, err, "")
		}
		return strings.TrimSpace(out), nil
	}, nil
}

// withoutOwnFilters returns the options that turn off the filter drivers the
// checkout's own configuration (included files too) defines: the pushed
// .gitattributes picks the files they run on, and a driver may be a script in
// the tree. The server's global drivers and its ssh command stay: they are the
// operator's, and the latter is how a deploy key is configured.
func withoutOwnFilters(ctx context.Context, dir string, env []string) ([]string, error) {
	out, stderr, err := runGitEnv(ctx, dir, env, "config", "--show-scope", "--name-only", "--get-regexp",
		`^filter\..*\.(clean|smudge|process)$`)
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // no filter is configured
	}
	if err != nil {
		return nil, gitError("git config", stderr, err, "")
	}
	var opts []string
	for line := range strings.Lines(out) {
		scope, key, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if scope == "local" || scope == "worktree" {
			driver := key[:strings.LastIndex(key, ".")]
			opts = append(opts, "-c", key+"=", "-c", driver+".required=false")
		}
	}
	return opts, nil
}
