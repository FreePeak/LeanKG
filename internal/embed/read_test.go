package embed

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// elementsStore serves a fixed element list; the rest of Store stays unset.
type elementsStore struct {
	Store
	els []store.Element
}

func (s elementsStore) Elements(context.Context) ([]store.Element, error) { return s.els, nil }

// TestReadElementsSkipsPackageElements: a Go package element (file_path is a
// directory) carries no embeddable text, so no embedding writer or backlog count
// reads it, and the file elements are read as before.
func TestReadElementsSkipsPackageElements(t *testing.T) {
	st := elementsStore{els: []store.Element{
		{QualifiedName: "a.go::Handle", ElementType: "function", Name: "Handle", FilePath: "a.go", Content: "func Handle() {}"},
		{QualifiedName: "a", ElementType: "package", Name: "a", FilePath: "a"},
	}}
	got, _, err := readElements(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].QN != "a.go::Handle" {
		t.Fatalf("readElements = %+v, want only a.go::Handle", got)
	}
}

// lostFile serves the store's elements with the notice in place of the text of
// every element of lost.go, as a store does for a blob it cannot read.
type lostFile struct{ store.Backend }

func (s lostFile) Elements(ctx context.Context) ([]store.Element, error) {
	els, err := s.Backend.Elements(ctx)
	for i := range els {
		if els[i].FilePath == "lost.go" {
			els[i].Content = "[source not available: git no longer has the indexed version; index behind, run `leankg index`]"
		}
	}
	return els, err
}

// A file whose text cannot be read is left out and counted: its notice is never
// embedded or exported, and the other files are.
func TestAFileThatCannotBeReadIsSkippedAndReported(t *testing.T) {
	st := testStore(t)
	lost := func(qn string) store.Element { e := el(qn, "func "+qn+"() {}"); e.FilePath = "lost.go"; return e }
	seed(t, st, el("kept", "func kept() {}"), lost("gone"), lost("also"))

	rep := mustRun(t, lostFile{st}, Deterministic(8), "full")
	if rep.Embedded != 1 || rep.Failed != 0 || rep.UnreadableFiles != 1 {
		t.Fatalf("report %+v; want 1 embedded and 1 unreadable file", rep)
	}
	if len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], "1 file") {
		t.Fatalf("notes %q", rep.Notes)
	}
	var out bytes.Buffer
	if err := ExportNDJSON(context.Background(), lostFile{st}, Config{Provider: ProviderDeterministic, Dims: 8}, "deterministic-8", &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Count(got, "\n") != 1 || strings.Contains(got, "source not available") {
		t.Fatalf("export %q", got)
	}
}
