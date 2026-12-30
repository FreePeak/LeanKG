package index

import (
	"slices"
	"testing"
)

const tsHelpers = "export function helper() {}\nexport function wrap(f) { return f }\n"

// A module constant that a call or an object builds is a symbol when it is
// exported or used; what is written inside the building call is its own code.
func TestScriptBuiltConstants(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"h.ts": tsHelpers,
		"c.ts": "import { helper, wrap } from './h'\n" +
			"export const load = wrap(function* () { helper() })\n" +
			"export const api = createApi({ list: () => helper(), deep: { get: function () { helper() } } })\n" +
			"export const db = new Database()\n" +
			"export const Box = styled.div`color: red`\n" +
			"export const Card = styled(Base)<Props>`width: ${(p) => p.w}px`\n" +
			"export const options = { level: 'info' } as const\n" +
			"export const { useList, useSave } = createHooks(load)\n" +
			"export const session = await open()\n" +
			"const cache = new LRU()\n" +
			"const hidden = build()\n" +
			"const quiet = wrap(function () { helper() })\n" +
			"const bare = 10\n" +
			"export const limit = 10, names = ['a'], label = `x-${limit}`, port = Number.MAX_VALUE\n" +
			"export let current = wrap(helper)\ncurrent = null\n" +
			"export const Status = Object.freeze({ on: 1 })\n" +
			"const { join } = require('path')\n" +
			"export function read() { const local = wrap(helper); return cache.get(join(local)) }\n",
		"use.ts": "import { load, db, api } from './c'\nimport * as c from './c'\n" +
			"export function run() { load(); db.query(); api.list(); c.load() }\n",
	})
	indexTree(t, st, dir)
	for _, name := range []string{"load", "api", "db", "Box", "Card", "options", "useList", "useSave", "session", "cache", "Status", "limit", "names"} {
		if el := mustFind(t, st, "c.ts::"+name); el.ElementType != "constant" {
			t.Errorf("%s is a %s", name, el.ElementType)
		}
	}
	for _, name := range []string{"hidden", "quiet", "bare", "label", "port", "current", "join", "local"} {
		if els, err := st.FindExact(t.Context(), "c.ts::"+name); err != nil || len(els) != 0 {
			t.Errorf("%s: %d elements, %v", name, len(els), err)
		}
	}
	for _, e := range []struct{ from, rel, to string }{
		{"c.ts::load", "calls", "h.ts::helper"},
		{"c.ts::load", "calls", "h.ts::wrap"},
		{"c.ts::api", "calls", "h.ts::helper"},
		{"c.ts::useList", "references", "c.ts::load"},
		{"c.ts::read", "references", "c.ts::cache"},
		{"use.ts::run", "calls", "c.ts::load"},
		{"use.ts::run", "references", "c.ts::db"},
		{"use.ts::run", "references", "c.ts::api"},
		{"c.ts::(module)", "calls", "h.ts::wrap"}, // "quiet" is no symbol: its code is the module's
	} {
		if got := targetsFrom(t, st, e.from, e.rel); !slices.Contains(got, e.to) {
			t.Errorf("%s %s: %v, want %s", e.from, e.rel, got, e.to)
		}
	}
}
