package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

const tsInstanceEngine = "export class Base { stop() {} }\nexport class Engine extends Base { run() {} }\n"

// A constant that "new C()" sets has the type C in every module that takes it.
func TestScriptCallersOnExportedInstance(t *testing.T) {
	e := indexed(t, map[string]string{
		"engine.ts": tsInstanceEngine,
		"app.ts": "import { Engine } from './engine'\nexport const engine = new Engine()\n" +
			"const other = new Engine()\nexport { other as spare }\n",
		"def.ts":    "import { Engine } from './engine'\nexport default new Engine()\n",
		"named.ts":  "import { Engine } from './engine'\nconst held = new Engine()\nexport default held\n",
		"barrel.ts": "export { engine as again } from './app'\nexport { default as first } from './def'\n",
		"star.ts":   "export * from './app'\n",
		"use.ts": "import { engine, spare } from './app'\nimport { engine as renamed } from './app'\n" +
			"import unnamed from './def'\nimport held from './named'\nimport { again, first } from './barrel'\n" +
			"import { engine as starred } from './star'\nimport * as ns from './app'\n" +
			"export function a() { engine.run() }\nexport function b() { spare.run() }\n" +
			"export function c() { renamed.run() }\nexport function d() { unnamed.run() }\n" +
			"export function e() { held.run() }\nexport function f() { again.run() }\n" +
			"export function g() { first.run() }\nexport function h() { starred.run() }\n" +
			"export function i() { ns.engine.run() }\nexport function j() { engine.stop() }\n",
	})
	run := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
	for _, want := range []string{":8 a calls", ":9 b calls", ":10 c calls", ":11 d calls", ":12 e calls", ":13 f calls", ":14 g calls", ":15 h calls", ":16 i calls"} {
		if !strings.Contains(run, want) {
			t.Errorf("no %q in\n%s", want, run)
		}
	}
	if !strings.Contains(run, "9, complete") {
		t.Errorf("want 9 complete callers:\n%s", run)
	}
	if stop := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Base.stop"}); !strings.Contains(stop, ":17 j calls") {
		t.Errorf("inherited method:\n%s", stop)
	}
}

// What the compiler would not type as the class is no certain caller of it.
func TestScriptCallersOnUnsureInstance(t *testing.T) {
	for name, app := range map[string]string{
		"reassigned let":   "import { Engine } from './engine'\nimport { Other } from './other'\nexport let engine: any = new Engine()\nengine = new Other()\n",
		"let":              "import { Engine } from './engine'\nimport { Other } from './other'\nexport let engine = new Engine()\nexport function swap() { engine = new Other() as any }\n",
		"other annotation": "import { Engine, Base } from './engine'\nexport const engine: Base = new Engine()\n",
		"union":            "import { Engine } from './engine'\nimport { Other } from './other'\nexport const engine: Other | Engine = new Engine()\n",
		"array":            "import { Engine } from './engine'\nexport const engine: Engine[] = []\n",
		"cast":             "import { Engine } from './engine'\nexport const engine = new Engine() as any\n",
		"chained":          "import { Engine } from './engine'\nexport const engine = new Engine().wrap()\n",
		"fallback":         "import { Engine } from './engine'\nimport { Other } from './other'\nexport const engine = new Engine() && new Other()\n",
		"unknown class":    "export const engine = new Missing()\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"engine.ts": tsInstanceEngine,
				"other.ts":  "export class Other { run() {} }\n",
				"app.ts":    app,
				"use.ts":    "import { engine } from './app'\nexport function a() { engine.run() }\n",
			})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
			if strings.Contains(text, " a calls") {
				t.Errorf("certain caller:\n%s", text)
			}
		})
	}
}
