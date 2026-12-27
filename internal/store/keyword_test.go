package store

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// keywordStore holds one function per (name, body) pair.
func keywordStore(t *testing.T, bodies map[string]string) *Store {
	t.Helper()
	ctx := context.Background()
	s, err := openSQLite(ctx, filepath.Join(t.TempDir(), "kw.db"), RW)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var els []Element
	for name, body := range bodies {
		els = append(els, Element{QualifiedName: "a.go::" + name, ElementType: "function", Name: name, FilePath: "a.go", Content: body})
	}
	if err := s.UpsertElements(ctx, els); err != nil {
		t.Fatal(err)
	}
	return s
}

func found(t *testing.T, s *Store, query string) []string {
	t.Helper()
	matches, _, err := s.FindFuzzy(context.Background(), query, 10)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range matches {
		names = append(names, m.Element.Name)
	}
	return names
}

// filler gives the word weights a corpus to be rare or common in.
func filler(bodies map[string]string) map[string]string {
	for i := range 20 {
		bodies["pad"+strconv.Itoa(i)] = "nothing relevant"
	}
	return bodies
}

func TestKeywordRanksDistinctWordsAboveRepetition(t *testing.T) {
	s := keywordStore(t, filler(map[string]string{
		"alpha": "socket socket socket socket socket socket socket socket",
		"beta":  "close the socket after the deadline and then some more text to make this body longer than the other one",
		"gamma": "deadline",
	}))
	if got := found(t, s, "socket deadline"); len(got) == 0 || got[0] != "beta" {
		t.Fatalf("order = %v, want beta first: it matches both words", got)
	}
}

func TestKeywordIgnoresFunctionWordsAndRepeats(t *testing.T) {
	s := keywordStore(t, filler(map[string]string{
		"alpha": "how the how the how the how the",
		"beta":  "socket",
	}))
	if got := found(t, s, "how is the socket"); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("hits = %v, want beta alone: how, is and the carry no meaning", got)
	}
	if got := found(t, s, "how the"); len(got) == 0 {
		t.Fatal("a query of function words only must still search them")
	}
}

func TestKeywordSplitsIdentifiersTheCallerGuessed(t *testing.T) {
	s := keywordStore(t, filler(map[string]string{
		"RetryPolicyConfig": "settings",
	}))
	if got := found(t, s, "limit retryPolicy"); len(got) == 0 || got[0] != "RetryPolicyConfig" {
		t.Fatalf("hits = %v, want RetryPolicyConfig: retryPolicy is retry policy", got)
	}
}

func TestKeywordFallsBackForAGuessedNameThatDoesNotExist(t *testing.T) {
	s := keywordStore(t, filler(map[string]string{
		"TryFileLock": "take it without waiting",
		"wait":        "drain the buffers",
	}))
	// acquireFileLock does not exist: the nearest name shares file and lock.
	if got := found(t, s, "exclusive acquireFileLock"); !slices.Contains(got, "TryFileLock") {
		t.Fatalf("hits = %v, want TryFileLock", got)
	}
	// flushBuffers shares one word only; its longest word still searches.
	if got := found(t, s, "exclusive flushBuffers"); !slices.Contains(got, "wait") {
		t.Fatalf("hits = %v, want wait", got)
	}
	// One word on its own is a look-up, not a question: no guessing.
	if got := found(t, s, "flushBuffers"); len(got) != 0 {
		t.Fatalf("hits = %v, want none", got)
	}
}

func TestKeywordDropsTheWeakTail(t *testing.T) {
	bodies := map[string]string{"best": "socket deadline retry backoff"}
	for i := range 8 {
		bodies["weak"+strconv.Itoa(i)] = "socket " + "one two three four five six seven eight nine ten eleven twelve"
	}
	s := keywordStore(t, filler(bodies))
	got := found(t, s, "socket deadline retry backoff")
	if len(got) != minRankedHits || got[0] != "best" {
		t.Fatalf("hits = %v, want best plus the minimum of %d", got, minRankedHits)
	}
}

func TestQueryWordsNamesTheGuessesThatAreNotThere(t *testing.T) {
	s := keywordStore(t, filler(map[string]string{
		"TryFileLock": "take it without waiting",
	}))
	ctx := context.Background()
	w, err := s.QueryWords(ctx, "exclusive waiting acquireFileLock zzz")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.NotFound, []string{"exclusive", "acquireFileLock", "zzz"}) {
		t.Fatalf("not found = %v", w.NotFound)
	}
	if !slices.Equal(w.Similar, []string{"TryFileLock"}) {
		t.Fatalf("similar = %v", w.Similar)
	}
	if w, err = s.QueryWords(ctx, "waiting without"); err != nil || len(w.NotFound)+len(w.Similar) != 0 {
		t.Fatalf("every word exists, got %+v, %v", w, err)
	}
}
