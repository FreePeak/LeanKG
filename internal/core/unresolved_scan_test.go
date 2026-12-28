package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// scanEngine indexes files and answers over them.
func scanEngine(t *testing.T, files map[string]string) *Engine {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	return New(st, Options{ProjectDir: dir})
}

// askForBrew is what a question about the callers of pot.ts::brew looks for.
func askForBrew() *scriptAsk {
	a := newScriptAsk([]string{"pot.ts::brew"})
	a.names, a.wanted = map[string]bool{"brew": true}, map[string]bool{"pot.ts::brew": true}
	a.search = a.names
	return a
}

// A question keeps of the files it parses only the uses that can be a site of
// its answer: what a large project's files use is many times that.
func TestScriptUsesKeepsOnlyUsesThatCanMatter(t *testing.T) {
	e := scanEngine(t, map[string]string{
		"pot.ts": "export function brew() {}\nexport function steep() {}\n",
		"one.ts": "import { brew, steep } from './pot'\nexport function one(x: any) {\n  brew()\n  steep()\n  steep()\n  x.other()\n  x.brew()\n}\n",
		"two.ts": "import { steep } from './pot'\n// brew\nexport function two(x: any) {\n  steep()\n  x.more()\n}\n",
	})
	ctx := context.Background()
	scan, files, err := e.scriptScan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ask := askForBrew()
	if _, err := e.scriptUses(ctx, scan, files, func(string) bool { return true }, []*scriptAsk{ask}); err != nil {
		t.Fatal(err)
	}
	uses := ask.uses
	if len(uses["one.ts"]) != 2 || len(uses["two.ts"]) != 0 || uses["two.ts"] == nil {
		t.Errorf("held %+v of one.ts, %+v of two.ts; want the call of brew and x.brew", uses["one.ts"], uses["two.ts"])
	}
}

// A name under which a target is stored is found after files that call it have
// been read: they are asked again for their uses under it.
func TestNameFoundLaterReachesFilesReadBefore(t *testing.T) {
	e := scanEngine(t, map[string]string{
		"pot.ts":  "export function brew() {}\n",
		"both.ts": "import { brew } from './pot'\nexport function both(x: any) {\n  brew()\n  x.pourIt()\n  x.pourIt = 1\n}\n",
		"menu.ts": "import { brew } from './pot'\nexport const menu = { pourIt: brew }\n",
	})
	got, err := e.Relations(context.Background(), "callers", "pot.ts::brew", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(got.Possible, func(s string) bool { return strings.HasPrefix(s, "both.ts:4 ") }) {
		t.Errorf("possible %q, want x.pourIt() of both.ts", got.Possible)
	}
	if slices.ContainsFunc(got.Possible, func(s string) bool { return strings.HasPrefix(s, "both.ts:5 ") }) {
		t.Errorf("possible %q: an assigned property is no site", got.Possible)
	}
}

// A parsed file's uses are released once they are read, whether the scan parsed
// it for the question or to resolve an import.
func TestScriptUsesLeavesNoFileHeld(t *testing.T) {
	e := scanEngine(t, map[string]string{
		"pot.ts": "export function brew() {}\n",
		"one.ts": "import { brew } from './pot'\nexport function one() { brew() }\n",
		"two.ts": "import { one } from './one'\nimport { brew } from './pot'\nexport function two() { one(); brew() }\n",
	})
	ctx := context.Background()
	scan, files, err := e.scriptScan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ask := askForBrew()
	_, err = e.scriptUses(ctx, scan, files, func(string) bool { return true }, []*scriptAsk{ask})
	if err != nil || len(ask.holds) != 3 {
		t.Fatalf("read %v: %v", ask.holds, err)
	}
	if n := scan.Holding(); n != 0 {
		t.Errorf("%d files are held with their uses", n)
	}
}

// Loads run side by side, so what is loaded and not yet taken is bounded.
func TestInOrderBoundsWhatWaits(t *testing.T) {
	const n, ahead = 200, 4
	var waiting, peak atomic.Int64
	var taken []int
	inOrder(context.Background(), n, ahead, func(i int) int {
		now := waiting.Add(1)
		for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
		}
		return i
	}, func(i, got int) {
		time.Sleep(100 * time.Microsecond) // slower than the loads
		waiting.Add(-1)
		if i != got {
			t.Errorf("result %d taken as %d", got, i)
		}
		taken = append(taken, got)
	})
	if len(taken) != n || !slices.IsSorted(taken) {
		t.Errorf("took %d results in order %v", len(taken), slices.IsSorted(taken))
	}
	if p := peak.Load(); p > ahead+1 {
		t.Errorf("%d results waited, want at most %d", p, ahead+1)
	}
}

// Of a file already read, a name found later takes the lines of its open uses,
// without the file being parsed again. A property that is assigned is none.
func TestLateSitesKeepsTheLinesOfOpenUses(t *testing.T) {
	later := newLateSites()
	later.note("a.ts", []index.TSUse{
		{Line: 1, Name: "pourIt", Open: true, Member: true, Call: true},
		{Line: 2, Name: "pourIt", Open: true, Member: true, Write: true},
		{Line: 3, Name: "pourIt", Target: "b.ts::pourIt"},
		{Line: 4, Name: "brew", Open: true},
		{Line: 5, Name: "other", Open: true},
	}, map[string]bool{"brew": true})
	got := later.sites("a.ts", map[string]bool{"pourIt": true, "brew": true, "unseen": true})
	if len(got) != 1 || got[0].Line != 1 || got[0].Name != "pourIt" || !got[0].Open {
		t.Errorf("sites %+v, want line 1", got)
	}
}
