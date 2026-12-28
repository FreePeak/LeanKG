package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A module constant that a helper built is a symbol: a call of it is a call, and
// what the helper was given runs as its own code. A default export or a variable
// that is set later is none: the callees answer lists the call of it and is not
// complete. A value built of packages and globals alone stays outside the
// project.
func TestCallOfABuiltValueIsListed(t *testing.T) {
	e := indexed(t, map[string]string{
		"web/lib.ts": `export function persist() {}
export function wrap(f: any) { return f }
export const load = wrap(function* () { persist() })
export default wrap(() => persist())
export const [head, tail] = wrap(persist)
`,
		"web/anon.ts":   "import { persist } from './lib'\nexport default async () => { persist() }\n",
		"web/cjs.js":    "const { persist, wrap } = require('./lib')\nexports.stop = wrap(() => persist())\n",
		"package.json":  `{"name":"app","dependencies":{"lodash":"1","debug":"1"}}`,
		"web/barrel.ts": "export * from './lib'\nexport { once as first } from 'lodash'\n",
		"web/opts.ts":   "export const options = { level: 'info' }\n",
		"web/use.ts": `import { load } from './lib'
import other from './lib'
import * as lib from './lib'
import { load as again, first } from './barrel'
import { once } from 'lodash'
import debug from 'debug'
import { promisify } from 'node:util'
import { execFile } from 'node:child_process'
import { persist, wrap, head } from './lib'
import anon from './anon'
import { stop } from './cjs'
const save = once(() => persist())
const svc = wrap((s: any) => s.flush())
const { a: picked } = wrap(persist)
let late: () => void
export function setLate(f: () => void) { late = f }
const NS = 'app'
const log = debug(NS)
const exec = promisify(execFile)
const clock = Date.now
const print = console.log.bind(console)
declare const gtag: (e: string) => void
export function runSave() { save() }
export function runLoad() { load() }
export function runOther() { other() }
export function runSpace() { lib.load() }
export function runBarrel() { again() }
export function runSvc() { svc(1) }
export function runPicked() { picked() }
export function runLate() { late() }
export function runNested() { persist(save()) }
export function runHead() { head() }
export function runAnon() { anon() }
export function runCommon() { stop() }
export function packages() { log('x'); exec('ls'); clock(); print(); first(() => 1); once(() => 1); gtag('e'); new Map(); JSON.parse('1') }
export function values(cb: () => void) { const c = cb; c(); cb() }
`,
	})
	for symbol, want := range map[string][]string{
		"runSave":   {"save calls"},
		"runLoad":   {"web/lib.ts:3 load calls"},
		"runSpace":  {"web/lib.ts:3 load calls"},
		"runBarrel": {"web/lib.ts:3 load calls"},
		"runSvc":    {"svc calls"},
		"runPicked": {"picked calls"},
		"runNested": {"save calls", "persist calls"},
		"runHead":   {"web/lib.ts:5 head calls"},
		"load":      {"persist calls"},
		"save":      {"persist calls"},
		"packages":  nil,
		"values":    nil,
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callees", Query: symbol})
		if strings.Contains(text, "possible") || !strings.Contains(text, "complete") {
			t.Errorf("%s: want a complete answer:\n%s", symbol, text)
		}
		for _, row := range want {
			if !strings.Contains(text, row) {
				t.Errorf("%s: no %q:\n%s", symbol, row, text)
			}
		}
	}
	for _, symbol := range []string{"runOther", "runLate", "runAnon", "runCommon"} {
		text := compactText(t, e, core.QueryRequest{Action: "callees", Query: symbol})
		if strings.Contains(text, "complete") || !strings.Contains(text, "possible=1") ||
			!strings.Contains(text, "possible | export function "+symbol) {
			t.Errorf("%s: want one possible site:\n%s", symbol, text)
		}
	}
	// Who calls such a constant is listed with it.
	for name, callers := range map[string][]string{
		"load":   {"runLoad", "runSpace", "runBarrel"},
		"save":   {"runSave", "runNested"},
		"picked": {"runPicked"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: name})
		for _, caller := range callers {
			if !strings.Contains(text, caller+" calls") {
				t.Errorf("callers %s: no %s:\n%s", name, caller, text)
			}
		}
	}
	// What is set later is no symbol, and never a complete zero.
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "late"}); strings.Contains(text, "complete") || !strings.Contains(text, "not found") {
		t.Errorf("callers late:\n%s", text)
	}
}
