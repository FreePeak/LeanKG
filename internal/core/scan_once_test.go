package core_test

import (
	"context"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A name of several symbols reads the sources and asks git once, parses no file
// twice, and answers for each as asking for it alone does.
func TestOneScanForAllSymbolsOfAName(t *testing.T) {
	e := indexed(t, map[string]string{
		"a.ts":   "import { helper } from './z'\nexport function go(x: any) {\n  helper()\n  x.pour()\n}\n",
		"z.ts":   "export function helper() {\n  const y: any = 1\n  y.pour()\n}\n",
		"bar.ts": "export class Bar { pour() {} }\n",
		"jug.ts": "export class Jug { pour() {} }\n",
		"use.ts": "import { Bar } from './bar'\nexport function use(b: Bar) { b.pour() }\n",
	})
	var parses []int
	git := 0
	core.Watch(e, func() { git++ }, func(n int) { parses = append(parses, n) })
	for _, verb := range []string{"callers", "impact"} {
		parses, git = nil, 0
		all, err := e.Relations(context.Background(), verb, "pour", 0, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(all.Groups) != 2 {
			t.Fatalf("%s: %d groups, want 2", verb, len(all.Groups))
		}
		// The five files spell the name or lead to one that does.
		if !slices.Equal(parses, []int{5}) || git != 1 {
			t.Errorf("%s: scans parsed %v and git was asked %d times, want [5] and 1", verb, parses, git)
		}
		for _, g := range all.Groups {
			one, err := e.Relations(context.Background(), verb, g.Seed, 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			want, got := core.RenderRelations(verb, g.Seed, one), core.RenderRelations(verb, g.Seed, g)
			if got != want {
				t.Errorf("%s %s:\n%s\nwant, as asked alone:\n%s", verb, g.Seed, got, want)
			}
		}
	}
}
