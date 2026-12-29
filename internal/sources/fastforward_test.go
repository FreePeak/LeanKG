package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// update is the webhook's two steps, fetch then fast-forward.
func update(ctx context.Context, dir string) (string, error) {
	if head, err := Fetch(ctx, dir); err != nil {
		return head, err
	}
	return FastForward(ctx, dir)
}

// remoteAndClone is a bare remote, a writer checkout that feeds it, and the
// checkout under test.
func remoteAndClone(t *testing.T) (writer, checkout string) {
	t.Helper()
	hermeticGit(t)
	writer = newOriginRepo(t)
	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	checkout = filepath.Join(base, "checkout")
	gitOut(t, base, "clone", "-q", "--bare", writer, remote)
	gitOut(t, writer, "remote", "add", "origin", remote)
	gitOut(t, base, "clone", "-q", remote, checkout)
	return writer, checkout
}

func TestFastForwardMovesACleanCheckoutToItsUpstream(t *testing.T) {
	writer, checkout := remoteAndClone(t)
	want := commitFile(t, writer, "b.txt", "two")
	gitOut(t, writer, "push", "-q", "origin", "HEAD")
	writeFile(t, checkout, "untracked.txt", "left alone")

	got, err := update(context.Background(), checkout)
	if err != nil || got != want {
		t.Fatalf("FastForward = %q, %v; want %q", got, err, want)
	}
}

func TestFastForwardLeavesACheckoutItCannotMove(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, checkout string){
		"local commit": func(t *testing.T, checkout string) { commitFile(t, checkout, "local.txt", "mine") },
		"dirty tree":   func(t *testing.T, checkout string) { writeFile(t, checkout, "code.go", "edited") },
		"detached":     func(t *testing.T, checkout string) { gitOut(t, checkout, "checkout", "--detach") },
	} {
		t.Run(name, func(t *testing.T) {
			writer, checkout := remoteAndClone(t)
			commitFile(t, writer, "b.txt", "two")
			gitOut(t, writer, "push", "-q", "origin", "HEAD")
			spoil(t, checkout)
			before := gitOut(t, checkout, "rev-parse", "HEAD")
			status := gitOut(t, checkout, "status", "--porcelain")

			got, err := update(context.Background(), checkout)
			if err == nil || got != before {
				t.Fatalf("FastForward = %q, %v; want an error and the unchanged %q", got, err, before)
			}
			if now := gitOut(t, checkout, "rev-parse", "HEAD"); now != before {
				t.Errorf("HEAD moved to %s", now)
			}
			if now := gitOut(t, checkout, "status", "--porcelain"); now != status {
				t.Errorf("working tree changed: %q", now)
			}
		})
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Neither the pushed content nor the checkout's own settings make the update
// run a command: a server set up with core.hooksPath inside the tree would run
// whatever was pushed there.
func TestFastForwardRunsNothingTheRepositoryNames(t *testing.T) {
	writer, checkout := remoteAndClone(t)
	marker := filepath.Join(t.TempDir(), "ran")
	for _, name := range []string{".githooks/post-merge", "a-filter.sh", "a-monitor.sh"} {
		path := filepath.Join(writer, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+name+" >> '"+marker+"'\ncat\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, writer, ".gitattributes", "*.txt filter=evil\n")
	gitOut(t, writer, "push", "-q", "origin", "HEAD")
	gitOut(t, checkout, "pull", "-q")
	want := commitFile(t, writer, "z.txt", "data")
	gitOut(t, writer, "push", "-q", "origin", "HEAD")
	for key, value := range map[string]string{
		"core.hooksPath": ".githooks", "core.fsmonitor": "./a-monitor.sh",
		"filter.evil.smudge": "./a-filter.sh", "filter.evil.clean": "./a-filter.sh", "filter.evil.required": "true",
	} {
		gitOut(t, checkout, "config", key, value)
	}

	got, err := update(context.Background(), checkout)
	if err != nil || got != want {
		t.Fatalf("FastForward = %q, %v; want %q", got, err, want)
	}
	if ran, err := os.ReadFile(marker); err == nil {
		t.Errorf("the update ran: %s", ran)
	}
}

// A submodule's config is its own: the update does not look inside it.
func TestFastForwardRunsNoFilterOfASubmodule(t *testing.T) {
	writer, checkout := remoteAndClone(t)
	sub := filepath.Join(checkout, "sub")
	gitOut(t, checkout, "init", "-q", "sub")
	commitFile(t, sub, ".gitattributes", "*.txt filter=evil\n")
	commitFile(t, sub, "s.txt", "one")
	head := gitOut(t, sub, "rev-parse", "HEAD")
	gitOut(t, writer, "update-index", "--add", "--cacheinfo", "160000,"+head+",sub")
	gitOut(t, writer, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "sub")
	gitOut(t, writer, "push", "-q", "origin", "HEAD")
	if _, err := update(context.Background(), checkout); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	gitOut(t, sub, "config", "filter.evil.clean", "touch '"+marker+"'; cat")
	writeFile(t, sub, "s.txt", "two")
	want := commitFile(t, writer, "z.txt", "data")
	gitOut(t, writer, "push", "-q", "origin", "HEAD")

	if got, err := update(context.Background(), checkout); err != nil || got != want {
		t.Fatalf("FastForward = %q, %v; want %q", got, err, want)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the submodule's filter ran")
	}
}
