package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

func askCallers(t *testing.T, e *core.Engine, query, mode string) string {
	t.Helper()
	req := core.QueryRequest{Action: "callers", Query: query}
	if mode != "" {
		req.Args = map[string]any{"mode": mode}
	}
	return compactText(t, e, req)
}

// Past the bound the files nearest the symbol are read, the others are only
// counted, and the answer never passes as complete.
func TestCallersReadTheNearFilesOfACommonName(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib/pot.ts":  "export class Pot {\n  pour() {}\n}\n",
		"lib/side.ts": "export function side(x: any) {\n  x.pour()\n}\n",
		"app/user.ts": "import { Pot } from '../lib/pot'\nexport function user(p: Pot, x: any) {\n  p.pour()\n  x.pour()\n}\n",
		"far/a.ts":    "export function a(x: any) {\n  x.pour()\n}\n",
		"far/b.ts":    "export function b(x: any) {\n  x.pour()\n}\n",
		"far/c.ts":    "export function c(x: any) {\n  x.pour()\n}\n",
		"far/d.ts":    "export function d(x: any) {\n  x.pour()\n}\n",
	})
	whole := askCallers(t, e, "lib/pot.ts::Pot.pour", "")
	if !strings.Contains(whole, "possible=6; index fresh") || strings.Contains(whole, "not read") {
		t.Fatalf("few files are all read:\n%s", whole)
	}
	core.NearFiles(e, 3)
	got := askCallers(t, e, "lib/pot.ts::Pot.pour", "")
	for _, want := range []string{"lib/side.ts:2 side possible", "app/user.ts:4 user possible",
		"possible=2 near, pour also in up to 4 other files, not read (mode=full reads them); index fresh"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "far/a.ts:2") || strings.Contains(got, "complete") {
		t.Errorf("a far file was read, or the answer passes as complete:\n%s", got)
	}
	if again := askCallers(t, e, "lib/pot.ts::Pot.pour", ""); again != got {
		t.Errorf("the second answer differs:\n%s", again)
	}
	if full := askCallers(t, e, "lib/pot.ts::Pot.pour", "full"); full != whole {
		t.Errorf("mode=full:\n%s\nwant:\n%s", full, whole)
	}
	resp, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: "lib/pot.ts::Pot.pour"})
	if note, _ := resp["not_searched"].(string); err != nil || !strings.Contains(note, "up to 4 other files, not read") {
		t.Errorf("JSON: not_searched %q, err %v", note, err)
	}
	if _, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: "pour", Args: map[string]any{"mode": "all"}}); err == nil {
		t.Error("args.mode=all was taken")
	}
}

// The one real caller is far and nothing is found near: the files to look in
// are named.
func TestUnreadFilesAreNamedWhenNothingIsFoundNear(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib/pot.ts":  "export function brew() {}\nexport default brew\n",
		"far/too.ts":  "export function too(x: any) {\n  x.brew()\n}\n",
		"far/only.ts": "export function run(x: any) {\n  x.brew()\n}\n",
	})
	core.NearFiles(e, 1)
	got := askCallers(t, e, "lib/pot.ts::brew", "")
	for _, want := range []string{"not read, nearest first: far/only.ts, far/too.ts\n",
		": 0, not verified, brew and 1 more name also in up to 2 other files, not read (mode=full reads them); index fresh"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}

// A name that is a word of the state line does not read as one.
func TestUnreadNameThatIsAStateWordIsQuoted(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib/pot.ts":  "export function complete() {}\nexport const api = { complete }\n",
		"far/too.ts":  "export function too(x: any) {\n  x.complete()\n}\n",
		"far/only.ts": "export function run(x: any) {\n  x.complete()\n}\n",
	})
	core.NearFiles(e, 1)
	got := askCallers(t, e, "lib/pot.ts::complete", "")
	if !strings.Contains(got, `, "complete" also in up to 2 other files, not read`) {
		t.Errorf("want the name quoted in:\n%s", got)
	}
}
