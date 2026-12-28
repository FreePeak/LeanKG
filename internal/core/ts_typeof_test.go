package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// An instance has the type of its class: who names "typeof" the constant that
// holds it depends on the class, and on what that type is named by.
func TestScriptImpactThroughTypeofInstance(t *testing.T) {
	e := indexed(t, map[string]string{
		"engine.ts": "export class Engine { run() {} }\n",
		"app.ts":    "import { Engine } from './engine'\nexport const instance = new Engine()\n",
		"use.ts": "import { instance } from './app'\nexport type Kind = typeof instance\n" +
			"export function direct(e: typeof instance) {}\n",
		"far.ts": "import { Kind } from './use'\nexport function named(k: Kind) {}\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "engine.ts::Engine", Args: map[string]any{"depth": 4}})
	for _, want := range []string{"instance", "Kind", "direct", "named"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

// A constant that a call builds has the type the call gives, which the index
// does not know: who names "typeof" it is listed with it.
func TestScriptImpactThroughTypeofBuilt(t *testing.T) {
	for name, built := range map[string]string{
		"factory function": "import { make } from './engine'\nexport const instance = make()\n",
		"static factory":   "import { Engine } from './engine'\nexport const instance = Engine.create()\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"engine.ts": "export class Engine { static create() { return new Engine() } }\n" +
					"export function make() { return new Engine() }\n",
				"app.ts": built,
				"use.ts": "import { instance } from './app'\nexport type Kind = typeof instance\n" +
					"export function direct(e: typeof instance) {}\n",
				"far.ts": "import { Kind } from './use'\nexport function named(k: Kind) {}\n",
			})
			text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "engine.ts::Engine", Args: map[string]any{"depth": 5}})
			for _, want := range []string{"instance", "Kind", "direct", "named"} {
				if !strings.Contains(text, want) {
					t.Errorf("no %q in\n%s", want, text)
				}
			}
		})
	}
}
