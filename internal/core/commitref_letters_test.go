package core

import (
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// lettersOnlyCommit puts HEAD on a new commit whose 7-character id holds no
// digit, found by trying commit messages, and returns its full id.
func lettersOnlyCommit(t *testing.T, dir string) string {
	t.Helper()
	head := fmt.Sprintf("tree %s\nparent %s\nauthor t <t@example.com> 1700000000 +0000\ncommitter t <t@example.com> 1700000000 +0000\n\nletters ",
		gittest.Git(t, dir, "rev-parse", "HEAD^{tree}"), gittest.Git(t, dir, "rev-parse", "HEAD"))
	for i := range 1_000_000 {
		body := fmt.Sprintf("%s%d\n", head, i)
		id := fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "commit %d\x00%s", len(body), body)))
		if strings.ContainsAny(id[:7], "0123456789") {
			continue
		}
		file := filepath.Join(t.TempDir(), "commit")
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := gittest.Git(t, dir, "hash-object", "-t", "commit", "-w", file); got != id {
			t.Fatalf("git stored %s; want %s", got, id)
		}
		gittest.Git(t, dir, "update-ref", "HEAD", id)
		return id
	}
	t.Fatal("no letters-only commit id found")
	return ""
}

func TestLettersOnlyShortSHAFindsTheCommit(t *testing.T) {
	e, dir := gitHistoryEngine(t)
	ctx := context.Background()
	full := lettersOnlyCommit(t, dir)
	if _, err := e.Import(ctx, ImportRequest{Action: "git"}); err != nil {
		t.Fatalf("import git: %v", err)
	}
	for _, q := range []string{full[:7], strings.ToUpper(full[:7])} {
		out, err := e.Query(ctx, QueryRequest{Query: q})
		if err != nil {
			t.Fatalf("query %s: %v", q, err)
		}
		if qns := qnsOf(hitsOf(out)); !hasQN(qns, "git:commit:"+full) {
			t.Errorf("query %s must return the commit, got %v", q, qns)
		}
	}
	// A word of hex letters that no commit starts with stays a word, and so
	// does a branch of that name.
	gittest.Git(t, dir, "branch", "defaced")
	if sha, ok := e.queryCommitRef(ctx, "defaced"); ok {
		t.Errorf("queryCommitRef(defaced) = %q, want no commit", sha)
	}
}
