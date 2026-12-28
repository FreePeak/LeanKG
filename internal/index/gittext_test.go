package index

// The store keeps no copy of the text git holds: it reads it from the working
// file when that is the indexed blob, else from git. A plain folder holding the
// same files keeps its text, so its index says what every read must give.

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

var textFiles = map[string]string{
	"pkg/a.go": "package pkg\n\n// Shared is the type every file names.\ntype Shared struct {\n\tName string\n}\n\n// Greet says hello.\n// It says it twice.\nfunc (s *Shared) Greet() string {\n\treturn s.Name\n}\n\nfunc Use() { new(Shared).Greet() }\n",
	"pkg/b.go": "package pkg\n\nfunc Other() {\n\tUse()\n}\n",
	"web/c.ts": "export class Box {\n  // open opens it\n  open() {\n    return this.close()\n  }\n  close() {\n    return 1\n  }\n}\n",
	"doc.md":   "# Title\n\nintro words\n\n## First\n\nfirst words\n\n### Deeper\n\ndeeper words\n\n## Second\n\nsecond words\n",
	"long.go":  "package main\n\nfunc Long() {\n" + strings.Repeat("\t_ = \"é is two bytes, this line repeats past the bound\"\n", 300) + "}\n",
}

// textFixture writes textFiles to a new folder and, with git, commits them.
func textFixture(t *testing.T, initArgs ...string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	for name, body := range textFiles {
		gittest.WriteFile(t, root, name, body)
	}
	if initArgs != nil {
		gittest.SkipWithoutGit(t)
		gittest.Git(t, root, initArgs...)
		gittest.Git(t, root, "add", "-A")
		gittest.Git(t, root, "commit", "-qm", "files")
	}
	return root
}

func contents(t *testing.T, st store.Backend) map[string]string {
	t.Helper()
	els, err := st.Elements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range els {
		out[e.QualifiedName] = e.Content
	}
	return out
}

// sameContent reads every element by every road and compares with want.
func sameContent(t *testing.T, st store.Backend, want map[string]string, what string) {
	t.Helper()
	ctx := context.Background()
	got := contents(t, st)
	if len(got) != len(want) {
		t.Fatalf("%s: %d elements, want %d", what, len(got), len(want))
	}
	for qn, w := range want {
		if got[qn] != w {
			t.Fatalf("%s: %s reads %q, want %q", what, qn, got[qn], w)
		}
		found, err := st.FindExact(ctx, qn)
		if err != nil || len(found) == 0 || found[0].Content != w {
			t.Fatalf("%s: FindExact %s: %v %+v", what, qn, err, found)
		}
	}
	for file := range textFiles {
		els, err := st.ElementsInFile(ctx, file)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range els {
			if e.Content != want[e.QualifiedName] {
				t.Fatalf("%s: ElementsInFile %s reads %q", what, e.QualifiedName, e.Content)
			}
		}
	}
	types, err := st.(interface {
		GoTypeSources(context.Context) ([]store.Element, error)
	}).GoTypeSources(ctx)
	if err != nil || len(types) != 1 || types[0].Content != want["pkg/a.go::Shared"] {
		t.Fatalf("%s: GoTypeSources %v %+v", what, err, types)
	}
	hits, _, err := st.FindFuzzy(ctx, "deeper words", 5)
	if err != nil || len(hits) == 0 || hits[0].Element.Content != want[hits[0].Element.QualifiedName] {
		t.Fatalf("%s: FindFuzzy %v %v", what, err, hits)
	}
}

// textRows counts the files whose text the store keeps and those it reads from
// git.
func textRows(t *testing.T, st store.Backend) (kept, fromGit int) {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT COUNT(*) - COUNT(git), COUNT(git) FROM source_text`).Scan(&kept, &fromGit); err != nil {
		t.Fatal(err)
	}
	return kept, fromGit
}

// missing is the elements of file that say their text is not available.
func missing(t *testing.T, st store.Backend, file string) (n int, reason string) {
	t.Helper()
	ctx, misses := store.CollectMisses(context.Background())
	els, err := st.ElementsInFile(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range els {
		if e.Content == "" {
			t.Fatalf("%s reads as empty", e.QualifiedName)
		}
		if store.SourceMissing(e.Content) {
			n++
			if !strings.Contains(e.Content, "leankg index") {
				t.Fatalf("no advice in %q", e.Content)
			}
		}
	}
	return n, misses.Reason()
}

func plainContents(t *testing.T) map[string]string {
	t.Helper()
	st := gitIndexStore(t)
	gitIndexRun(t, st, textFixture(t))
	if kept, fromGit := textRows(t, st); kept != len(textFiles) || fromGit != 0 {
		t.Fatalf("plain folder: %d kept, %d from git", kept, fromGit)
	}
	return contents(t, st)
}

func TestGitFilesKeepNoCopyOfTheirText(t *testing.T) {
	want := plainContents(t)
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			gittest.SkipWithoutGit(t)
			root := textFixture(t, "init", "-q", "--object-format="+format)
			st := gitIndexStore(t)
			gitIndexRun(t, st, root)
			if kept, fromGit := textRows(t, st); kept != 0 || fromGit != len(textFiles) {
				t.Fatalf("%d kept, %d from git", kept, fromGit)
			}
			sameContent(t, st, want, "clean tree")

			write := func(name, body string) { gittest.WriteFile(t, root, name, body) }
			write("pkg/a.go", "package pkg\n\n// changed, not committed\n")
			sameContent(t, st, want, "file changed on disk")
			write("pkg/a.go", strings.ReplaceAll(textFiles["pkg/a.go"], "\n", "\r\n"))
			sameContent(t, st, want, "CRLF conversion")
			if err := os.Remove(filepath.Join(root, "pkg/a.go")); err != nil {
				t.Fatal(err)
			}
			sameContent(t, st, want, "file deleted on disk")
			gittest.Git(t, root, "commit", "-qam", "drop")
			sameContent(t, st, want, "committed, not indexed")

			// The commit that held it is gone and the object is pruned.
			oid := gittest.Git(t, root, "rev-parse", "HEAD~1:pkg/a.go")
			if err := os.Remove(filepath.Join(root, ".git", "objects", oid[:2], oid[2:])); err != nil {
				t.Fatal(err)
			}
			st2 := reopen(t, st)
			if n, reason := missing(t, st2, "pkg/a.go"); n != 3 || !strings.Contains(reason, "no longer has") {
				t.Fatalf("pruned object: %d missing, %q", n, reason)
			}
			if n, _ := missing(t, st2, "pkg/b.go"); n != 0 {
				t.Fatalf("pruned object: %d of b.go missing", n)
			}
		})
	}
}

// reopen forgets what a handle has read.
func reopen(t *testing.T, st store.Backend) store.Backend {
	t.Helper()
	again, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: st.Path(), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	return again
}

func TestGitTextWithoutGitOrRepository(t *testing.T) {
	want := plainContents(t)
	gittest.SkipWithoutGit(t)
	root := textFixture(t, "init", "-q")
	st := gitIndexStore(t)
	gitIndexRun(t, st, root)
	// A directory on the way is a link out of the root, to the same bytes.
	outside := t.TempDir()
	gittest.WriteFile(t, outside, "c.ts", textFiles["web/c.ts"])
	if err := os.RemoveAll(filepath.Join(root, "web")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "web")); err != nil {
		t.Fatal(err)
	}
	// A file is a link to another file of the tree.
	if err := os.Remove(filepath.Join(root, "pkg/b.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.go", filepath.Join(root, "pkg/b.go")); err != nil {
		t.Fatal(err)
	}
	sameContent(t, st, want, "symlinks")

	path := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	noGit := reopen(t, st)
	if n, _ := missing(t, noGit, "pkg/a.go"); n != 0 {
		t.Fatalf("no git, clean file: %d missing", n)
	}
	for _, file := range []string{"web/c.ts", "pkg/b.go"} {
		if n, reason := missing(t, noGit, file); n == 0 || !strings.Contains(reason, "git is not available") {
			t.Fatalf("no git, %s: %d missing, %q", file, n, reason)
		}
	}
	t.Setenv("PATH", path)

	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	moved := reopen(t, st)
	if n, reason := missing(t, moved, "pkg/a.go"); n != 3 || !strings.Contains(reason, "directory is gone") {
		t.Fatalf("moved: %d missing, %q", n, reason)
	}
}

// A second producer writes elements of a file whose text git holds, without
// saying where in the blob they lie.
func TestRewritingPartOfAGitFileKeepsTheRest(t *testing.T) {
	want := plainContents(t)
	gittest.SkipWithoutGit(t)
	root := textFixture(t, "init", "-q")
	st := gitIndexStore(t)
	gitIndexRun(t, st, root)
	ctx := context.Background()
	els, err := st.ElementsInFile(ctx, "pkg/a.go")
	if err != nil {
		t.Fatal(err)
	}
	extra := store.Element{QualifiedName: "pkg/a.go::extra", ElementType: "function", Name: "extra",
		FilePath: "pkg/a.go", Language: "go", LineStart: 1, LineEnd: 1, Content: "nowhere in the blob"}
	// The element read without its text must not overwrite it with the notice.
	gone := els[0]
	gone.Content = "[source not available: x; run `leankg index` again]"
	if err := st.UpsertElements(ctx, []store.Element{els[1], extra, gone}); err != nil {
		t.Fatal(err)
	}
	want[extra.QualifiedName] = extra.Content
	if got := contents(t, st); len(got) != len(want) {
		t.Fatalf("%d elements, want %d", len(got), len(want))
	} else {
		for qn, w := range want {
			if got[qn] != w {
				t.Fatalf("%s reads %q, want %q", qn, got[qn], w)
			}
		}
	}
	if kept, fromGit := textRows(t, st); kept != 0 || fromGit != len(textFiles) {
		t.Fatalf("%d kept, %d from git", kept, fromGit)
	}
}
