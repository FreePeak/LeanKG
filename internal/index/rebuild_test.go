package index_test

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/docindex"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

func rebuildRepo(t *testing.T) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	gittest.WriteFile(t, dir, "main.go", "package main\n\nimport \"example.com/shop/orders\"\n\nfunc main() { orders.Create() }\n")
	gittest.WriteFile(t, dir, "orders/orders.go", "package orders\n\n// Create makes an order.\nfunc Create() { save() }\n\nfunc save() {}\n")
	gittest.WriteFile(t, dir, "web/api.ts", "export function load() { return 1 }\n")
	gittest.WriteFile(t, dir, "web/app.ts", "import { load } from './api'\nexport function start() { load() }\n")
	gittest.WriteFile(t, dir, "docs/orders.md", "# Orders\n\nHow `Create` works.\n")
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-qm", "orders")
	return dir
}

func openRebuildStore(t *testing.T) store.Backend {
	t.Helper()
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func facts(t *testing.T, st store.Backend) ([]store.Element, []store.Relationship) {
	t.Helper()
	els, err := st.Elements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rels, err := st.RelationshipsAll(context.Background(), 10000)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(rels, func(a, b store.Relationship) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target), cmp.Compare(a.RelType, b.RelType))
	})
	return els, rels
}

func names(els []store.Element) (out []string) {
	for _, e := range els {
		out = append(out, e.QualifiedName+" "+e.ElementType)
	}
	return out
}

func edges(rels []store.Relationship) (out []string) {
	for _, r := range rels {
		out = append(out, r.Source+" "+r.RelType+" "+r.Target)
	}
	return out
}

// seedKept adds what a rebuild must keep: a document and a memory note.
func seedKept(t *testing.T, st store.Backend, dir string) {
	t.Helper()
	ctx := context.Background()
	if _, err := docindex.IndexDocsUnder(ctx, st, dir, filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	// Git history, conversations and requirements name no code file of their own.
	if err := st.UpsertElements(ctx, []store.Element{{QualifiedName: "commit::abc", ElementType: "commit", Name: "abc", FilePath: "git://abc"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.KnowledgeEntryUpsert(ctx, store.KnowledgeEntry{ID: "m1", KnowledgeType: "memory", Title: "orders", Content: "orders are saved once"}); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildKeepsWhatAnIndexRunDoesNotWrite(t *testing.T) {
	ctx := context.Background()
	dir := rebuildRepo(t)
	st := openRebuildStore(t)
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	seedKept(t, st, dir)
	// A wrong code fact that only a rebuild takes out: its file did not change.
	if err := st.UpsertElements(ctx, []store.Element{{QualifiedName: "main.go::ghost", ElementType: "function", Name: "ghost", FilePath: "main.go"}}); err != nil {
		t.Fatal(err)
	}

	res, err := index.Rebuild(ctx, st, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files == 0 {
		t.Fatal("a rebuild of an unchanged tree read no file")
	}

	fresh := openRebuildStore(t)
	if _, err := index.IndexDir(ctx, fresh, dir); err != nil {
		t.Fatal(err)
	}
	seedKept(t, fresh, dir)
	gotEls, gotRels := facts(t, st)
	wantEls, wantRels := facts(t, fresh)
	if !slices.Equal(names(gotEls), names(wantEls)) {
		t.Errorf("elements after a rebuild\n got %q\nwant %q", names(gotEls), names(wantEls))
	}
	if !slices.Equal(edges(gotRels), edges(wantRels)) {
		t.Errorf("edges after a rebuild\n got %q\nwant %q", edges(gotRels), edges(wantRels))
	}
	if e, ok, err := st.KnowledgeEntryByID(ctx, "m1"); err != nil || !ok || e.Content != "orders are saved once" {
		t.Errorf("memory after a rebuild: %+v %v %v", e, ok, err)
	}
	if !slices.ContainsFunc(gotEls, func(e store.Element) bool { return e.FilePath == "docs/orders.md" }) {
		t.Errorf("the document is gone: %q", names(gotEls))
	}
	if yes, err := store.IndexIncomplete(ctx, st); err != nil || yes {
		t.Errorf("a finished rebuild reads incomplete: %v %v", yes, err)
	}
}

func TestStoppedRebuildSaysItIsIncomplete(t *testing.T) {
	spent := make(chan struct{})
	close(spent)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, run := range map[string]context.Context{
		"stopped between directories": index.WithBudget(context.Background(), spent),
		"cancelled":                   cancelled,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir := rebuildRepo(t)
			st := openRebuildStore(t)
			if _, err := index.IndexDir(ctx, st, dir); err != nil {
				t.Fatal(err)
			}
			_, err := index.Rebuild(run, st, dir, nil)
			if !errors.Is(err, index.ErrBudget) && !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
			if name == "cancelled" {
				return // nothing was dropped yet
			}
			if yes, err := store.IndexRebuilding(ctx, st); err != nil || !yes {
				t.Fatalf("a stopped rebuild is not marked: %v %v", yes, err)
			}
			els, err := st.ElementCount(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := store.Freshness(ctx, st, els+1); got != store.FreshnessPossiblyStale {
				t.Errorf("freshness = %s", got)
			}
			// The next ordinary run finishes it.
			if _, err := index.IndexDir(ctx, st, dir); err != nil {
				t.Fatal(err)
			}
			if yes, _ := store.IndexIncomplete(ctx, st); yes {
				t.Error("still incomplete after a full run")
			}
		})
	}
}

func TestRebuildOfAnotherRootDropsNothing(t *testing.T) {
	ctx := context.Background()
	st := openRebuildStore(t)
	if _, err := index.IndexDir(ctx, st, rebuildRepo(t)); err != nil {
		t.Fatal(err)
	}
	before, _ := st.ElementCount(ctx)
	if _, err := index.Rebuild(ctx, st, t.TempDir(), nil); err == nil {
		t.Fatal("rebuilt a store from another root")
	}
	if after, _ := st.ElementCount(ctx); after != before {
		t.Errorf("elements %d -> %d", before, after)
	}
}
