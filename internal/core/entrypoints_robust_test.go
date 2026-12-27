package core_test

// Entry points of input that once stopped the index, and the state of a list
// that no finished index stands behind.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The router function itself is no router: its call makes one.
func TestEntryPointsRouterNotCalled(t *testing.T) {
	e := engineOver(t, readMarked(`
-- a.ts --
import { Router } from "express"
function h() {}
Router.get("/x", h)
Router.route("/y").get(h)
export const r = Router()
r.get("/z", h)
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{"http GET /z a.ts:6 h"})
}

// A long chain costs no elements, and one past the bound is reported.
func TestEntryPointsLongChain(t *testing.T) {
	chain := func(n int) string {
		return "export function h() {}\nbuilder" + strings.Repeat("\n  .add('x')", n) + "\n"
	}
	e := engineOver(t, map[string]string{"a.ts": chain(600)})
	got, err := e.Query(context.Background(), core.QueryRequest{Action: "explain", Query: "a.ts::h"})
	if err != nil || got["element"] == nil {
		t.Fatalf("a chain of 600 calls lost the elements of its file: %v %v", got, err)
	}
	_, state := entryLines(t, e, "", nil)
	if want := "-- complete for known forms; index fresh"; state != want {
		t.Errorf("state %q, want %q", state, want)
	}
	long := engineOver(t, map[string]string{"a.ts": "import express from 'express'\nconst app = express()\napp" + strings.Repeat("\n  .get('/a', () => {})", 6000) + "\n"})
	if _, state := entryLines(t, long, "", nil); !strings.Contains(state, "not verified: 1 file not read whole for entry points") {
		t.Errorf("a chain past the bound: state %q", state)
	}
}

// Nothing is complete when nothing is indexed, as after a first index that
// failed.
func TestEntryPointsNothingIndexed(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.SetIndexIncomplete(ctx, st, true); err != nil {
		t.Fatal(err)
	}
	e := core.New(st, core.Options{ProjectDir: t.TempDir()})
	t.Cleanup(e.Close)
	_, state := entryLines(t, e, "", nil)
	if !strings.HasPrefix(state, "-- not verified: nothing is indexed") || strings.Contains(state, "index fresh") {
		t.Errorf("state %q", state)
	}
}
