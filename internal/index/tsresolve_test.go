package index

import (
	"slices"
	"testing"
)

// The file a specifier names is kept, and it is the one of the importer's own
// directory: one spelling in two directories names two files.
func TestScriptSpecifierPerDirectory(t *testing.T) {
	st, dir := newCrossTree(t)
	files := map[string]string{}
	for _, d := range []string{"a", "b"} {
		files[d+"/x.ts"] = "export function f() {}\nexport type T = string\n"
		files[d+"/use.ts"] = "import { f } from './x'\nimport type { T } from './x'\nexport function run(v: T) { f() }\n"
	}
	putFiles(t, dir, files)
	indexTree(t, st, dir)
	for _, d := range []string{"a", "b"} {
		from := d + "/use.ts::run"
		for rel, to := range map[string]string{"calls": d + "/x.ts::f", "references": d + "/x.ts::T"} {
			if got := targetsFrom(t, st, from, rel); !slices.Equal(got, []string{to}) {
				t.Errorf("%s %s: %v, want %s", from, rel, got, to)
			}
		}
	}
}
