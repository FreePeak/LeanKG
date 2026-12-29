package core_test

import (
	"strings"
	"testing"
)

// A name declared as a type and as a value in one scope is one symbol: its
// answer holds the uses of both, and a bare name needs no choice.
func TestCallersOfATypeAndValueName(t *testing.T) {
	const make = "export function make(): any {\n  return {}\n}\n"
	for name, c := range map[string]struct {
		lib, user, query string
		want             []string
	}{
		"built constant": {
			"import { make } from './make'\nexport const Box = make()\nexport type Box = typeof Box.Type\n",
			"import { Box } from './lib'\nexport function run() {\n  return Box.parse()\n}\nexport function typed(b: Box) {}\n",
			"Box", []string{"app/user.ts:3", "app/user.ts:5"},
		},
		"literal constant": {
			"export const Mode = 'a'\nexport type Mode = typeof Mode\n",
			"import { Mode } from './lib'\nexport function run(f: any) {\n  return f(Mode)\n}\nexport function typed(m: Mode) {}\n",
			"app/lib.ts::Mode", []string{"app/user.ts:3", "app/user.ts:5"},
		},
		"interface and constant": {
			"import { make } from './make'\nexport interface Box {}\nexport const Box = make()\n",
			"import { Box } from './lib'\nexport function run() {\n  return Box.of()\n}\nexport function typed(b: Box) {}\n",
			"Box", []string{"app/user.ts:3", "app/user.ts:5"},
		},
		"interface and class": {
			"export interface Box {}\nexport class Box {}\n",
			"import { Box } from './lib'\nexport function run() {\n  return new Box()\n}\nexport function typed(b: Box) {}\n",
			"app/lib.ts::Box", []string{"app/user.ts:3", "app/user.ts:5"},
		},
		"namespace member": {
			"import { make } from './make'\nexport namespace Tool {\n  export const Called = make()\n  export type Called = typeof Called\n}\n",
			"import { Tool } from './lib'\nexport function run() {\n  return Tool.Called.type\n}\nexport function typed(c: Tool.Called) {}\n",
			"app/lib.ts::Called", []string{"app/user.ts:3", "app/user.ts:5"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"app/make.ts": make, "app/lib.ts": c.lib, "app/user.ts": c.user})
			got := askCallers(t, e, c.query, "")
			for _, want := range c.want {
				// A row names the line, or ":n" under the file of the row before.
				_, line, _ := strings.Cut(want, ":")
				if !strings.Contains(got, want) && !strings.Contains(got, "\n:"+line+" ") {
					t.Errorf("want %s in:\n%s", want, got)
				}
			}
			if strings.Contains(got, "symbols match") || strings.Contains(got, "(2)") {
				t.Errorf("want one symbol:\n%s", got)
			}
		})
	}
}
