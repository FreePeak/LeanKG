package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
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
					// A half line says it is cut.
					half, marked := strings.CutSuffix(SourceLine(one, n), "…")
					if got := SourceLine(one, n); got != "" && got != cutSource(disk[n-1]) && !(marked && strings.HasPrefix(cutSource(disk[n-1]), half)) {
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

// A clipped snippet is numbered from the top its element had.
func TestNumbersOfAClippedSnippet(t *testing.T) {
	long := strings.Repeat("x := 1234567890\n", clippedContent/8)
	snippet := func(el store.Element) store.Element {
		_, first := storedLines(el)
		el.Metadata = map[string]any{index.TextLineKey: first}
		el.Content = store.ClipUTF8(el.Content, hitSnippetBytes) + "…"
		return el
	}
	el := snippet(store.Element{Name: "f", Language: "go", LineStart: 10, LineEnd: 500, Content: "// doc\nfunc f() {\n" + long})
	for n, want := range map[int]string{9: "// doc", 10: "func f() {", 11: "x := 1234567890"} {
		if got := SourceLine(el, n); got != want {
			t.Errorf("line %d = %q, want %q", n, got, want)
		}
	}
	half := store.Element{Name: "maxSize", Language: "go", LineStart: 40, LineEnd: 40,
		Content: strings.Repeat("// words of the comment\n", hitSnippetBytes/8) + "const maxS…"}
	if got := SourceLine(half, 40); got != "const maxS…" {
		t.Errorf("a half line that says it is cut = %q", got)
	}
	doc := strings.Repeat("// words of the comment\n", hitSnippetBytes/8)
	member := store.Element{Name: "m", Language: "ts", LineStart: 900, LineEnd: 901, Content: doc + "m() {",
		Metadata: map[string]any{index.TextLineKey: float64(875)}}
	if got := SourceLine(snippet(member), 875); got != "// words of the comment" {
		t.Errorf("a top the index says = %q", got)
	}
}

// A section on line 1 is not the document: past its first title it places no
// line, however long it is.
func TestNumbersOfAClippedSectionOnLineOne(t *testing.T) {
	body := strings.Repeat("words words words\n", clippedContent/16)
	section := store.Element{ElementType: "doc", Language: "md", LineStart: 1, LineEnd: 2000,
		Content: store.ClipUTF8("## A\n### Sub\n### Other\n"+strings.Repeat("### t\n", 2000), 8000)}
	if got := SourceLine(section, 2); got != "### Sub" {
		t.Errorf("first title = %q", got)
	}
	if got := SourceLine(section, 3); got != "" {
		t.Errorf("a title below a skipped body = %q", got)
	}
	halved := section
	halved.Content = store.ClipUTF8("## A\n### Sub\n### Other\n"+strings.Repeat("### t\n", 2000), 7999) + "\n##"
	if got := SourceLine(halved, 3); got != "" {
		t.Errorf("below a skipped body, half title last = %q", got)
	}
	document := section
	document.Content = store.ClipUTF8("## A\n### Sub\n"+body, 8000)
	if got := SourceLine(document, 3); got != "words words words" {
		t.Errorf("the document's line = %q", got)
	}
}
