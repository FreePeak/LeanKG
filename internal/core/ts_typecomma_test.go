package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A comma between type arguments ends no declarator: the name after it is a
// type, and declaring it as a variable of the module hid the import of that name
// from the whole file, under a "complete" answer.
func TestScriptTypeArgumentCommas(t *testing.T) {
	lib := "export type Http = { a: number }\nexport type Fail = { b: number }\nexport function send() {}\n"
	for name, decl := range map[string]string{
		"arrow return":         "export const c = (x: number): Box<string, Http> => send()\n",
		"arrow return, block":  "const c = async <T,>(x: T): Promise<Map<T, Http, Fail>> => { return send() }\n",
		"arrow in a union":     "export const c = (x: number): Box<string, Http> | undefined => send()\n",
		"as":                   "export const c = send() as Record<string, Http>\n",
		"satisfies":            "export const c = { d: send } satisfies Record<string, Http>\n",
		"object member":        "export const c = { d: {} as Record<string, Http>, e: send }\n",
		"arrow in an object":   "export const c = { d: (x: number): Box<string, Http> => send() }\n",
		"two arrows in a call": "export const c = wrap((x: number): Box<string, Http> => send(), 1)\n",
		"parameter":            "export const c = (x: Box<string, Http>) => send()\n",
		"class field arrow":    "export class c { d = (x: number): Box<string, Http> => send() }\n",
		"class field as":       "export class c { d = send() as Box<string, Http>; e = send }\n",
		"default parameter":    "export function c(d = {} as Box<string, Http>, e = send) {}\n",
		"default export as":    "export default send() as Record<string, Http>\n",
		"enum member":          "export enum c { d = ({} as Record<string, Http>).e, f = send() }\n",
		"return as":            "export function c() { const d = 1, e = send() as Box<string, Http>; return e }\n",
		"conditional arrow":    "export const c = send ? (x: number): Box<string, Http> => x : send\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"lib.ts": lib,
				"use.ts": "import { Http, Fail, send } from './lib'\n" + decl + "export function after(h: Http) { send() }\n",
			})
			for _, symbol := range []string{"lib.ts::Http", "lib.ts::send"} {
				text := compactText(t, e, core.QueryRequest{Action: "callers", Query: symbol})
				for _, want := range []string{"use.ts:2", "use.ts:3 after"} {
					if !strings.Contains(strings.ReplaceAll(text, "use.ts:2,3 ", "use.ts:2 use.ts:3 after "), want) {
						t.Errorf("%s: no %q in\n%s", symbol, want, text)
					}
				}
			}
		})
	}
}
