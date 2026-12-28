package embed

import (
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
	got, err := readElements(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].QN != "a.go::Handle" {
		t.Fatalf("readElements = %+v, want only a.go::Handle", got)
	}
}

// The notice of a text that could not be read is not the element's text: a run
// stops instead of embedding it.
func TestReadElementsRefusesTextThatCouldNotBeRead(t *testing.T) {
	st := elementsStore{els: []store.Element{{QualifiedName: "a.go::Handle", ElementType: "function", Name: "Handle",
		FilePath: "a.go", Content: "[source not available: git is not available; index behind, run `leankg index`]"}}}
	if _, err := readElements(context.Background(), st); err == nil || !strings.Contains(err.Error(), "git is not available") {
		t.Fatalf("err = %v", err)
	}
}
