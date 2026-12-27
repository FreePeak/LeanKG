package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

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

	got, err := FastForward(context.Background(), checkout)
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

			got, err := FastForward(context.Background(), checkout)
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
