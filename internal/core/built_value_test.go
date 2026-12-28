package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A call of a module constant that a helper built runs code no symbol holds: the
// callees answer lists it and is not complete. A value built of packages and
// globals alone stays outside the project.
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
	for _, c := range []struct {
		symbol string
		lines  []string // the source of each possible site
	}{
		{"runSave", []string{"runSave"}},
		{"runLoad", []string{"runLoad"}},
		{"runOther", []string{"runOther"}},
		{"runSpace", []string{"runSpace"}},
		{"runBarrel", []string{"runBarrel"}},
		{"runSvc", []string{"runSvc"}},
		{"runPicked", []string{"runPicked"}},
		{"runLate", []string{"runLate"}},
		{"runNested", []string{"runNested"}},
		{"runHead", []string{"runHead"}},
		{"runAnon", []string{"runAnon"}},
		{"runCommon", []string{"runCommon"}},
		{"packages", nil},
		{"values", nil},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callees", Query: c.symbol})
		if c.lines == nil {
			if strings.Contains(text, "possible") || !strings.Contains(text, "complete") {
				t.Errorf("%s: want a complete answer:\n%s", c.symbol, text)
			}
			continue
		}
		if strings.Contains(text, "complete") || !strings.Contains(text, "possible=1") {
			t.Errorf("%s: want one possible site:\n%s", c.symbol, text)
		}
		for _, src := range c.lines {
			if !strings.Contains(text, "possible | export function "+src) {
				t.Errorf("%s: the site is not listed:\n%s", c.symbol, text)
			}
		}
	}
	// The callers of such a constant are never a complete zero.
	for _, name := range []string{"load", "save", "web/lib.ts::load", "picked", "late"} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: name})
		if strings.Contains(text, "complete") || !strings.Contains(text, "not found") {
			t.Errorf("callers %s:\n%s", name, text)
		}
	}
}
