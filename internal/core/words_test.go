package core

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

func TestKeywordAnswerDropsTheWeakTail(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	els := []store.Element{{QualifiedName: "a.go::best", ElementType: "function", Name: "best", FilePath: "a.go", Content: "socket deadline retry backoff"}}
	for i := range 30 {
		body := "nothing relevant"
		if i < 8 {
			body = "socket one two three four five six seven eight nine ten eleven twelve"
		}
		name := "other" + strconv.Itoa(i)
		els = append(els, store.Element{QualifiedName: "a.go::" + name, ElementType: "function", Name: name, FilePath: "a.go", Content: body})
	}
	if err := e.st.UpsertElements(ctx, els); err != nil {
		t.Fatal(err)
	}
	out, err := e.Query(ctx, QueryRequest{Query: "socket deadline retry backoff"})
	if err != nil {
		t.Fatal(err)
	}
	if hits := hitsOf(out); len(hits) != minRankedHits || hits[0]["name"] != "best" {
		t.Fatalf("hits = %v, want best plus the minimum of %d", qnsOf(hits), minRankedHits)
	}
}

func TestKeywordAnswerNamesTheWordsThatAreNotIndexed(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	if err := e.st.UpsertElements(ctx, []store.Element{
		{QualifiedName: "a.go::TryFileLock", ElementType: "function", Name: "TryFileLock", FilePath: "a.go", Language: "go", Content: "take it without waiting"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"", "fuzzy"} {
		out, err := e.Query(ctx, QueryRequest{Action: action, Query: "waiting acquireFileLock"})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"not_found": []string{"acquireFileLock"}, "similar": []string{"TryFileLock"}}
		if !reflect.DeepEqual(out["words"], want) {
			t.Fatalf("action %q: words = %#v, want %#v", action, out["words"], want)
		}
		out, err = e.Query(ctx, QueryRequest{Action: action, Query: "waiting without"})
		if err != nil {
			t.Fatal(err)
		}
		if w, ok := out["words"]; ok {
			t.Fatalf("action %q: every word exists, got words = %#v", action, w)
		}
	}
}
