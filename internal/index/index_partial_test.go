package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A blobless clone holds no blob: indexing fetches none, and does not claim to
// mirror the commit until the files are there.
func TestIndexAPartialClone(t *testing.T) {
	ctx := context.Background()
	origin := gitIndexFixture(t)
	gittest.WriteFile(t, origin, "big.js", "// "+strings.Repeat("x", maxIndexFileBytes)+"\n")
	gittest.Git(t, origin, "add", "big.js")
	gittest.Git(t, origin, "commit", "-qm", "big")
	clone := gittest.PartialClone(t, origin)
	mark := filepath.Join(t.TempDir(), "fetched")
	gittest.Git(t, clone, "config", "remote.origin.uploadpack", "touch '"+mark+"'; git-upload-pack")
	st := gitIndexStore(t)
	for range 2 {
		res := gitIndexRun(t, st, clone)
		if res.Files != 0 || res.Failed != 3 || res.DeletedFiles != 0 ||
			res.NotPresentNote() != "3 files are not present in this partial clone" {
			t.Fatalf("result %+v", res)
		}
		if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || !incomplete {
			t.Fatalf("IndexIncomplete = %v, %v; want true", incomplete, err)
		}
		if head, _, err := store.Head(ctx, st); err != nil || head != "" {
			t.Fatalf("Head = %q, %v; want none", head, err)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("indexing fetched from the remote")
	}

	gittest.Git(t, clone, "checkout", "-q", "main") // the owner fetches the files
	res := gitIndexRun(t, st, clone)
	if !gitIndexHas(t, st, "a.go::Committed") || res.SkippedLarge != 1 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || incomplete {
		t.Fatalf("IndexIncomplete = %v, %v; want false", incomplete, err)
	}
}

// A configuration file the indexer wants and a partial clone does not hold
// leaves the index incomplete: its relations would be missing without a word.
func TestIndexAPartialCloneWithoutAConfigFile(t *testing.T) {
	pad := strings.Repeat("x", 400)
	for _, tc := range []struct {
		config, target string
		files          map[string]string
	}{
		{"tsconfig.json", "lib/x.ts::f", map[string]string{
			"tsconfig.json": "// " + pad + "\n{\"compilerOptions\":{\"paths\":{\"@lib/*\":[\"./lib/*\"]}}}\n",
			"src/a.ts":      "import { f } from \"@lib/x\";\nexport function g() { f(); }\n",
			"lib/x.ts":      "export function f() {}\n",
		}},
		{"go.mod", "pkg/p/p.go::F", map[string]string{
			"go.mod":     "// " + pad + "\nmodule example.com/m\n",
			"main.go":    "package main\n\nimport \"example.com/m/pkg/p\"\n\nfunc main() { p.F() }\n",
			"pkg/p/p.go": "package p\n\nfunc F() {}\n",
		}},
	} {
		t.Run(tc.config, func(t *testing.T) {
			ctx := context.Background()
			gittest.SkipWithoutGit(t)
			origin := t.TempDir()
			gittest.Git(t, origin, "init", "-q")
			for name, body := range tc.files {
				gittest.WriteFile(t, origin, name, body)
			}
			gittest.Git(t, origin, "add", "-A")
			gittest.Git(t, origin, "commit", "-qm", "one")
			gittest.Git(t, origin, "config", "uploadpack.allowFilter", "true")
			clone := filepath.Join(t.TempDir(), "partial")
			gittest.Git(t, origin, "clone", "-q", "--filter=blob:limit=300", "--no-checkout", "file://"+filepath.ToSlash(origin), clone)
			gittest.Git(t, clone, "sparse-checkout", "set", "--no-cone", "/*", "!/"+tc.config)
			gittest.Git(t, clone, "checkout", "-q", "main")

			full := gitIndexStore(t)
			gitIndexRun(t, full, origin)
			want := len(gitIndexIncoming(t, full, tc.target))

			st := gitIndexStore(t)
			for range 2 {
				res := gitIndexRun(t, st, clone)
				if res.Failed != 1 || res.NotPresent != 1 {
					t.Fatalf("result %+v", res)
				}
				if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || !incomplete {
					t.Fatalf("IndexIncomplete = %v, %v; want true", incomplete, err)
				}
				if head, _, err := store.Head(ctx, st); err != nil || head != "" {
					t.Fatalf("Head = %q, %v; want none", head, err)
				}
			}

			gittest.Git(t, clone, "sparse-checkout", "disable") // the owner fetches the file
			res := gitIndexRun(t, st, clone)
			if got := len(gitIndexIncoming(t, st, tc.target)); res.Failed != 0 || got != want {
				t.Fatalf("relations of %s: %d, want %d; result %+v", tc.target, got, want, res)
			}
		})
	}
}
