package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A shown line is the file's line: of a returned object's member, whose stored
// text is its comment and first line only, and of a markdown section, whose
// stored text skips the bodies under it.
func TestShownLineIsTheFilesLine(t *testing.T) {
	files := map[string]string{
		"route.ts": `function mergeTransport(a: number) { return a }
export function makeRoute() {
  return {
    /** Route overlays. */
    exchange: (model: number) =>
      mergeTransport(model),
    submit(model: number) {
      const x = model
      return mergeTransport(x)
    },
  }
}
`,
		"guide.md": "# Guide\n\n## Setup\n\nrun it\n\n### Flags\n\nnone\n\n### Env\n\nempty\n",
	}
	dir := t.TempDir()
	for name, src := range files {
		gittest.WriteFile(t, dir, name, src)
	}
	e := indexedEngine(t, dir)
	ctx, reads := context.Background(), e.graphReads()
	for name, src := range files {
		disk := strings.Split(src, "\n")
		els, err := e.st.ElementsInFile(ctx, name)
		if err != nil || len(els) == 0 {
			t.Fatal(name, len(els), err)
		}
		// Each line of the file, and each element's own lines.
		for i, want := range disk {
			got, err := reads.lineAt(ctx, name, i+1)
			if err != nil {
				t.Fatal(err)
			}
			if got != cutSource(want) {
				t.Errorf("%s:%d shows %q, the file has %q", name, i+1, got, cutSource(want))
			}
		}
		for _, el := range els {
			hits, err := e.HitElements(ctx, []map[string]any{shapeElement(el)}, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range append(hits, el) {
				for n := el.LineStart; n <= el.LineEnd; n++ {
					if got := SourceLine(one, n); got != "" && got != cutSource(disk[n-1]) {
						t.Errorf("%s shows %q at %d, the file has %q", el.QualifiedName, got, n, disk[n-1])
					}
				}
				// A cut snippet numbers no line.
				if got := SourceLine(one, el.LineStart); one.Content != "" && got != cutSource(disk[el.LineStart-1]) {
					t.Errorf("%s shows %q at its first line %d", el.QualifiedName, got, el.LineStart)
				}
			}
		}
	}
}
