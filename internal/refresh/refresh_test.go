package refresh

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/store"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// isolateEnv pins the engine to sqlite and clears the ambient Postgres config,
// so no ambient store configuration leaks into the run. The embedding provider
// is not read from the environment at all: each test passes its Start.
func isolateEnv(t *testing.T) {
	t.Helper()
	t.Setenv("LEANKG_DB_ENGINE", "")
	t.Setenv("LEANKG_PG_URL", "")
}

// detStart is the embed start the refresh tests use: the in-process
// deterministic provider, named explicitly rather than read from the environment.
func detStart(ctx context.Context) (embed.Provider, func(), error) {
	return embed.Start(ctx, embed.Config{Provider: "deterministic"})
}

// badStart is the embed start of a configuration naming an unknown provider.
func badStart(ctx context.Context) (embed.Provider, func(), error) {
	return embed.Start(ctx, embed.Config{Provider: "bogus"})
}

func newProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// go.mod is the Go repo marker: lazy language activation keys off it, so a
	// marker-less temp tree activates languages only through the extension census.
	mustWrite(t, filepath.Join(dir, "go.mod"), "module example\n\ngo 1.25\n")
	mustWrite(t, filepath.Join(dir, "src", "main.go"),
		"package main\n\nfunc hello() int {\n\treturn 1\n}\n\nfunc world() int {\n\treturn 2\n}\n")
	mustWrite(t, filepath.Join(dir, "docs", "guide.md"),
		"# Guide\n\nintro\n\n## Setup\n\nsteps\n\n## Usage\n\nmore steps\n")
	return dir
}

func TestRunIndexesCodeDocsAndEmbeds(t *testing.T) {
	isolateEnv(t)
	dir := newProject(t)

	res, err := Run(context.Background(), Options{Start: detStart, Project: dir, Path: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Path != dir {
		t.Fatalf("Path = %q, want %q", res.Path, dir)
	}
	if res.Code.Files == 0 {
		t.Fatalf("code stage indexed no files: %+v", res.Code)
	}
	if !res.DocsIndexed || res.DocsDir != filepath.Join(dir, "docs") {
		t.Fatalf("docs stage = indexed:%v dir:%q", res.DocsIndexed, res.DocsDir)
	}
	// The code stage already indexes docs/guide.md under its project-relative
	// key; the docs stage must see the same key (skip), not re-key it as
	// guide.md and index a duplicate (RS-02/RS-08).
	if res.DocsResult.Files+res.DocsResult.Skipped == 0 {
		t.Fatalf("docs stage processed nothing: %+v", res.DocsResult)
	}
	if res.Embed.Mode != "incremental" {
		t.Fatalf("embed mode = %q, want incremental", res.Embed.Mode)
	}
	if res.Embed.Embedded == 0 {
		t.Fatalf("embed stage wrote no vectors: %+v", res.Embed)
	}

	// The composed stages share one store: code + doc elements persisted and
	// the embedding pipeline covered every one of them.
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: dir, DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RO})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	elements, err := st.ElementCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if elements < 3 { // 2 functions + 3 doc headings
		t.Fatalf("element count = %d, want >= 3", elements)
	}
	// The code stage must have produced real function elements, not just the
	// docs stage's headings.
	els, err := st.Elements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, e := range els {
		if e.ElementType == "doc" && !strings.HasPrefix(e.FilePath, "docs/") {
			t.Fatalf("doc element keyed outside docs/: %q (%s)", e.QualifiedName, e.FilePath)
		}
		if e.ElementType == "function" {
			found[e.Name] = true
		}
	}
	if !found["hello"] || !found["world"] {
		t.Fatalf("indexed functions = %v, want hello and world", found)
	}
	vectors, err := st.VectorCount(context.Background(), "deterministic-384")
	if err != nil {
		t.Fatal(err)
	}
	// A Go package element carries no vector (embed.readElements skips it).
	byType, err := st.ElementsByType(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := elements - byType["package"]; vectors != want {
		t.Fatalf("vectors = %d, want one per embeddable element (%d)", vectors, want)
	}

	out := Render(res)
	for _, want := range []string{
		"Indexing code from " + dir + "...\n",
		fmt.Sprintf("Indexed %d code files\n", res.Code.Files),
		"Indexing docs from " + filepath.Join(dir, "docs") + "...\n",
		fmt.Sprintf("Indexed %d documents and %d sections\n", res.DocsResult.Files, res.DocsResult.Elements),
		"Running embed...\n",
		"[watch] Running incremental embed...\n",
		"Refresh complete.\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("Render missing %q in:\n%s", want, out)
		}
	}
}

func TestRunIncrementalSkipsAlreadyEmbedded(t *testing.T) {
	isolateEnv(t)
	dir := newProject(t)
	if _, err := Run(context.Background(), Options{Start: detStart, Project: dir, Path: dir}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	res, err := Run(context.Background(), Options{Start: detStart, Project: dir, Path: dir})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if res.Embed.Embedded != 0 || res.Embed.Skipped == 0 {
		t.Fatalf("second run embedded=%d skipped=%d, want 0 / >0", res.Embed.Embedded, res.Embed.Skipped)
	}
}

func TestRunWithoutDocsDirectory(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "main.go"), "package main\n\nfunc only() {}\n")
	res, err := Run(context.Background(), Options{Start: detStart, Project: dir, Path: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.DocsIndexed {
		t.Fatalf("docs stage ran without a docs dir: %+v", res)
	}
	if out := Render(res); strings.Contains(out, "Indexing docs from") {
		t.Fatalf("Render mentions docs for a docless project:\n%s", out)
	}
}

func TestRunDefaultPathIsDot(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "main.go"), "package main\n\nfunc only() {}\n")
	t.Chdir(dir)
	res, err := Run(context.Background(), Options{Start: detStart, Project: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Path != "." {
		t.Fatalf("Path = %q, want the Rust default %q", res.Path, ".")
	}
	if res.Code.Files == 0 {
		t.Fatalf("code stage indexed nothing from the default path: %+v", res.Code)
	}
}

func TestRunLocalSourceOverridesPath(t *testing.T) {
	isolateEnv(t)
	dir := newProject(t)
	tree := filepath.Join(dir, "code")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "main.go"), []byte("package code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), Options{Start: detStart, Project: dir, Source: tree})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want, werr := filepath.EvalSymlinks(tree)
	if werr != nil {
		t.Fatal(werr)
	}
	if res.Path != want {
		t.Fatalf("Path = %q, want the source tree %q", res.Path, want)
	}
	if res.Code.Files == 0 {
		t.Fatalf("code stage indexed nothing from the source tree: %+v", res.Code)
	}
}

// TestRunSkipsEmbedOnBadProvider pins the Rust parity (main.rs
// maybe_run_embed): an unusable embedder is a REPORTED SKIP, not a refresh
// failure — code and docs are already indexed when stage 3 starts, and the
// reason must name the fix. (It previously failed the whole run, which is not
// what the Rust verb did.)
func TestRunSkipsEmbedOnBadProvider(t *testing.T) {
	isolateEnv(t)
	dir := newProject(t)
	res, err := Run(context.Background(), Options{Start: badStart, Project: dir, Path: dir})
	if err != nil {
		t.Fatalf("Run = %v, want success with a recorded embed skip", err)
	}
	if res.EmbedSkipped == "" || !strings.Contains(res.EmbedSkipped, "unknown provider") {
		t.Fatalf("EmbedSkipped = %q, want the provider error text", res.EmbedSkipped)
	}
	if !strings.Contains(Render(res), "Embedding skipped:") {
		t.Fatalf("Render = %q, want an explicit skip line", Render(res))
	}
	// Stages before the embed still landed (fail-fast is at stage 3).
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: dir, DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RO})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	if n, err := st.ElementCount(context.Background()); err != nil || n == 0 {
		t.Fatalf("code stage did not persist before the embed failure: n=%d err=%v", n, err)
	}
}

// TestEmbedStageSkipsWhenEmbedLockHeld: another embed run holding
// <store>/.leankg/embed.lock turns this run into a skip, not an error, and it
// writes no vectors. The store is indexed first with the embed failing on a
// bogus provider, so the elements exist but have no vectors yet.
func TestEmbedStageSkipsWhenEmbedLockHeld(t *testing.T) {
	isolateEnv(t)
	dir := newProject(t)
	if _, err := Run(context.Background(), Options{Start: badStart, Project: dir, Path: dir}); err != nil {
		t.Fatalf("seed Run: %v", err)
	}

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: dir, Engine: "", PGURL: "", DBPath: "", Mode: store.RW})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	p, release, err := detStart(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()

	unlock, err := flock.TryLock(filepath.Join(dir, ".leankg", "embed.lock"))
	if err != nil {
		t.Fatalf("hold embed.lock: %v", err)
	}
	defer unlock()

	rep, skip, err := EmbedStage(context.Background(), st, dir, detStart, "incremental", EmbedPolicy{})
	if err != nil {
		t.Fatalf("EmbedStage = %v, want a skip", err)
	}
	if skip == "" || !strings.Contains(skip, "embed.lock") {
		t.Fatalf("skip = %q, want the held embed.lock named", skip)
	}
	if rep.Embedded != 0 {
		t.Fatalf("report embedded = %d, want 0", rep.Embedded)
	}
	if n, err := st.VectorCount(context.Background(), p.Identity().Model); err != nil || n != 0 {
		t.Fatalf("vectors = %d (err %v), want 0", n, err)
	}
}
