package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The name of a possible row takes room, and it is found by line numbers, so a
// file that changed after the index has none.
func TestPossibleNameIsCountedAndDroppedForAChangedFile(t *testing.T) {
	const use = "export function useTp(x: any) {\n  x.run()\n}\nexport function other() {\n  return 1\n}\n"
	e := scanEngine(t, map[string]string{"engine.ts": "export class Engine { run() {} }\n", "use.ts": use})
	ctx := context.Background()
	named := func() (Relations, int) {
		res, err := e.Relations(ctx, "callers", "engine.ts::Engine.run", 0, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		before := res.possibleBytes
		if err := e.nameRows(ctx, "callers", &res); err != nil {
			t.Fatal(err)
		}
		return res, res.possibleBytes - before
	}
	if res, more := named(); len(res.possibleIn) != 1 || more != len(" useTp") {
		t.Fatalf("names %v, %d bytes more", res.possibleIn, more)
	}
	if err := os.WriteFile(filepath.Join(e.projectDir, "use.ts"), []byte("\n\n\n"+use), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _ := named(); len(res.Possible) == 0 || len(res.possibleIn) != 0 {
		t.Errorf("sites %v, names %v", res.Possible, res.possibleIn)
	}
}
