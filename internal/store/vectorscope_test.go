package store

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// TestSearchVectorsScopedFiltersThePopulation is the corpus-scoping primitive.
// Measured on this repository's own 10,737-element store: 2,389 elements are
// test fixtures (22%) and 4,011 are archived docs (37%) — so 60% of the vector
// population is a document a working engineer is not asking about, and a
// bare-symbol query ranks those documents above the function.
//
// The divergence #449 measured is the same shape today: both arms rank over
// the same set, so no weight pair helps; scoping the SET is the only lever.
func TestSearchVectorsScopedFiltersThePopulation(t *testing.T) {
	st := openTestStore(t)
	if err := upsertVectorsFor(t, st, "m",
		Element{QualifiedName: "pkg/alpha.go::Alpha", Name: "Alpha", FilePath: "pkg/alpha.go"},
		Element{QualifiedName: "testdata/fixture.go::Beta", Name: "Beta", FilePath: "testdata/fixture.go"},
		Element{QualifiedName: "docs/archive/x.md::Gamma", Name: "Gamma", FilePath: "docs/archive/x.md"},
	); err != nil {
		t.Fatal(err)
	}
	q := []float32{1, 0, 0, 0}
	// The default (unscoped) population is byte-for-byte what it was: every
	// row, in corpus order, no hidden filter.
	all, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("unscoped hits = %d, want 3 (the default must not move)", len(all))
	}
	// A code scope excludes fixtures and archived docs.
	codeOnly, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: 10, Filter: ElementFilter{
		ExcludePathContains: []string{"testdata"},
		ExcludePathPrefixes: []string{"docs/archive/"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(codeOnly) != 1 || codeOnly[0].Element.Name != "Alpha" {
		t.Fatalf("code scope hits = %+v, want exactly Alpha", codeOnly)
	}
}

// TestSearchVectorsZeroFilterIsUnscoped pins that the zero filter admits every
// row: an empty filter must mean unscoped, never a silently emptied result.
func TestSearchVectorsZeroFilterIsUnscoped(t *testing.T) {
	st := openTestStore(t)
	if err := upsertVectorsFor(t, st, "m",
		Element{QualifiedName: "a.go::A", Name: "A", FilePath: "a.go"},
		Element{QualifiedName: "testdata/b.go::B", Name: "B", FilePath: "testdata/b.go"},
	); err != nil {
		t.Fatal(err)
	}
	q := []float32{1, 0, 0, 0}
	unscoped, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(unscoped) != 2 {
		t.Fatalf("zero filter hits = %d, want 2 (an empty filter must mean unscoped)", len(unscoped))
	}
}

// upsertVectorsFor writes elements AND one distinct 4-dim vector each, so the
// scan has a population. The vectors are deliberately identical in direction
// for the assertion that matters (which rows the filter admits), because the
// scoping test is about the population, not about cosine ordering.
func upsertVectorsFor(t *testing.T, st *Store, modelID string, els ...Element) error {
	t.Helper()
	vecs := make([][]float32, len(els))
	for i := range els {
		vecs[i] = []float32{1, 0, 0, 0}
	}
	return upsertElementVecs(t, st, modelID, els, vecs)
}

// upsertElementVecs writes the elements and gives els[i] the vector vecs[i].
func upsertElementVecs(t *testing.T, st *Store, modelID string, els []Element, vecs [][]float32) error {
	t.Helper()
	if err := st.UpsertElements(context.Background(), els); err != nil {
		return err
	}
	rows := make([]VectorRow, len(els))
	for i := range els {
		rows[i] = VectorRow{QualifiedName: els[i].QualifiedName, Vec: vecs[i]}
	}
	return st.UpsertVectors(context.Background(), modelID, rows)
}

// TestSearchVectorsNegativeKReturnsEmpty pins that a negative K is clamped to
// zero: the SQLite arm sliced hits[:k] unguarded and panicked, while the
// PostgreSQL arm clamps with max(q.K, 0).
func TestSearchVectorsNegativeKReturnsEmpty(t *testing.T) {
	st := openTestStore(t)
	if err := upsertVectorsFor(t, st, "m",
		Element{QualifiedName: "a.go::A", Name: "A", FilePath: "a.go"},
		Element{QualifiedName: "b.go::B", Name: "B", FilePath: "b.go"},
	); err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: []float32{1, 0, 0, 0}, K: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("negative K hits = %d, want 0", len(hits))
	}
}

func randVec(rng *rand.Rand, dims int) []float32 {
	v := make([]float32, dims)
	for i := range v {
		v[i] = rng.Float32()*2 - 1
	}
	return v
}

// scoredRef is one brute-force reference hit.
type scoredRef struct {
	qn  string
	sim float64
}

// bruteForceRank ranks every row the filter admits and whose vector has
// len(q) dimensions, by cosine descending. sort.SliceStable keeps insertion
// order among equal similarities. The similarity itself is the package's
// cosine: the test checks ranking, not the formula.
func bruteForceRank(els []Element, vecs [][]float32, q []float32, f ElementFilter) []scoredRef {
	var out []scoredRef
	for i := range els {
		if len(vecs[i]) != len(q) || !f.Admits(els[i]) {
			continue
		}
		out = append(out, scoredRef{qn: els[i].QualifiedName, sim: cosine(q, vecs[i])})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].sim > out[b].sim })
	return out
}

// bigBody is a distinct body of about size bytes for element i.
func bigBody(i, size int) string {
	prefix := fmt.Sprintf("// element %d\n", i)
	return prefix + strings.Repeat("x", size-len(prefix))
}

// TestSearchVectorsHydratesOnlyWinners pins that the scan reads the light
// columns and the vector only, and that content and metadata are hydrated for
// the K winners alone. Before the two-phase scan every row's content (8 KiB
// here, 24 MiB in total) was materialised, which is well over the budget.
func TestSearchVectorsHydratesOnlyWinners(t *testing.T) {
	const (
		n        = 3000
		dims     = 384
		bodySize = 8 << 10
		k        = 5
		budget   = 12 << 20
	)
	st := openTestStore(t)
	rng := rand.New(rand.NewSource(11))
	els := make([]Element, n)
	vecs := make([][]float32, n)
	byQN := make(map[string]Element, n)
	for i := range els {
		file := fmt.Sprintf("big/f%d.go", i%30)
		els[i] = Element{
			QualifiedName: fmt.Sprintf("%s::Fn%d", file, i), ElementType: "function", Name: fmt.Sprintf("Fn%d", i),
			FilePath: file, Language: "go", LineStart: 1, LineEnd: 2, Content: bigBody(i, bodySize),
		}
		vecs[i] = randVec(rng, dims)
		byQN[els[i].QualifiedName] = els[i]
	}
	if err := upsertElementVecs(t, st, "m", els, vecs); err != nil {
		t.Fatal(err)
	}
	q := randVec(rng, dims)
	want := bruteForceRank(els, vecs, q, ElementFilter{})[:k]

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	hits, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: k})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	delta := after.TotalAlloc - before.TotalAlloc
	t.Logf("SearchVectors over %d rows x %d-byte content: TotalAlloc delta = %d bytes (%.2f MiB), budget %d MiB",
		n, bodySize, delta, float64(delta)/(1<<20), budget>>20)
	if delta >= budget {
		t.Fatalf("SearchVectors allocated %d bytes (%.2f MiB), budget is %d MiB: content is hydrated for every row, not only the K winners",
			delta, float64(delta)/(1<<20), budget>>20)
	}
	if len(hits) != k {
		t.Fatalf("hits = %d, want %d", len(hits), k)
	}
	for i := range hits {
		if hits[i].Element.QualifiedName != want[i].qn {
			t.Fatalf("hit %d = %s, want %s", i, hits[i].Element.QualifiedName, want[i].qn)
		}
		if math.Abs(hits[i].Similarity-want[i].sim) > 1e-9 {
			t.Fatalf("hit %d similarity = %v, want %v", i, hits[i].Similarity, want[i].sim)
		}
		exp := byQN[hits[i].Element.QualifiedName]
		if hits[i].Element.Content != exp.Content || hits[i].Element.Name != exp.Name || hits[i].Element.FilePath != exp.FilePath {
			t.Fatalf("hit %d is not fully hydrated: content %d bytes, want %d", i, len(hits[i].Element.Content), len(exp.Content))
		}
	}
}

// TestSearchVectorsMatchesBruteForceOrder compares SearchVectors with a
// brute-force reference over the same rows for several K values, with exact
// duplicate vectors (similarity ties), a filter that excludes rows, and rows
// of the wrong dimension. The SQL has no ORDER BY, so the scan order of tied
// rows is not part of the contract: ties are compared as sets at the boundary.
func TestSearchVectorsMatchesBruteForceOrder(t *testing.T) {
	const dims = 8
	st := openTestStore(t)
	rng := rand.New(rand.NewSource(7))
	kinds := []string{"function", "class", "method"}
	var els []Element
	var vecs [][]float32
	for i := 0; i < 300; i++ {
		file := fmt.Sprintf("pkg%d/file%d.go", i%4, i%9)
		typ := kinds[i%len(kinds)]
		els = append(els, Element{QualifiedName: fmt.Sprintf("%s::%s%d", file, typ, i), ElementType: typ,
			Name: fmt.Sprintf("%s%d", typ, i), FilePath: file, Language: "go"})
		v := randVec(rng, dims)
		if i%10 == 0 && i > 0 {
			v = append([]float32(nil), vecs[i-1]...) // exact duplicate: a similarity tie
		}
		vecs = append(vecs, v)
	}
	// A zero vector (similarity 0) and a row of another dimension (never ranked).
	els = append(els,
		Element{QualifiedName: "pkg0/zero.go::Zero", ElementType: "function", Name: "Zero", FilePath: "pkg0/zero.go", Language: "go"},
		Element{QualifiedName: "pkg1/short.go::Short", ElementType: "function", Name: "Short", FilePath: "pkg1/short.go", Language: "go"},
	)
	vecs = append(vecs, make([]float32, dims), []float32{1, 0, 0})
	if err := upsertElementVecs(t, st, "m", els, vecs); err != nil {
		t.Fatal(err)
	}

	filter := ElementFilter{ExcludePathPrefixes: []string{"pkg2/"}, ExcludePathSuffixes: []string{"file3.go"}}
	q := randVec(rng, dims)
	all := bruteForceRank(els, vecs, q, filter)
	sims := make(map[string]float64, len(all))
	for _, r := range all {
		sims[r.qn] = r.sim
	}
	for _, k := range []int{0, 1, 7, 500} {
		got, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: k, Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		want := all
		if len(want) > k {
			want = want[:k]
		}
		checkTopK(t, k, got, want, sims)
	}
}

// checkTopK compares got with the reference top-k: same length, same
// similarities in the same descending order, no duplicates, every hit admitted
// with its reference similarity, and every row strictly above the boundary
// present. Rows tied at the boundary may differ, as the scan order is not fixed.
func checkTopK(t *testing.T, k int, got []VectorSearchHit, want []scoredRef, sims map[string]float64) {
	t.Helper()
	const eps = 1e-12
	if len(got) != len(want) {
		t.Fatalf("k=%d: %d hits, want %d", k, len(got), len(want))
	}
	for i := range want {
		if math.Abs(got[i].Similarity-want[i].sim) > eps {
			t.Fatalf("k=%d hit %d: similarity %v, want %v", k, i, got[i].Similarity, want[i].sim)
		}
	}
	seen := make(map[string]bool, len(got))
	for _, h := range got {
		qn := h.Element.QualifiedName
		if seen[qn] {
			t.Fatalf("k=%d: %s returned twice", k, qn)
		}
		seen[qn] = true
		sim, ok := sims[qn]
		if !ok {
			t.Fatalf("k=%d: %s was not admitted or has the wrong dimension", k, qn)
		}
		if math.Abs(h.Similarity-sim) > eps {
			t.Fatalf("k=%d: %s similarity %v, want %v", k, qn, h.Similarity, sim)
		}
	}
	if len(want) == 0 {
		return
	}
	boundary := want[len(want)-1].sim
	for _, w := range want {
		if w.sim > boundary && !seen[w.qn] {
			t.Fatalf("k=%d: %s (similarity %v) above the boundary is missing", k, w.qn, w.sim)
		}
	}
}

// TestSearchVectorsSkipsNaNSimilarity pins that a stored vector with a
// non-finite component (its cosine is NaN) never occupies a top-K slot: NaN
// compares false with every value, so such a row would otherwise block all
// later hits. "a_bad" sorts first so it is scanned before the real elements.
func TestSearchVectorsSkipsNaNSimilarity(t *testing.T) {
	st := openTestStore(t)
	els := []Element{
		{QualifiedName: "a_bad.go::ABad", Name: "ABad", FilePath: "a_bad.go"},
		{QualifiedName: "b_good.go::BGood", Name: "BGood", FilePath: "b_good.go"},
		{QualifiedName: "c_ok.go::COk", Name: "COk", FilePath: "c_ok.go"},
	}
	vecs := [][]float32{
		{float32(math.Inf(1)), 0, 0, 0},
		{1, 0, 0, 0},
		{0, 1, 0, 0},
	}
	if err := upsertElementVecs(t, st, "m", els, vecs); err != nil {
		t.Fatal(err)
	}
	q := []float32{1, 0, 0, 0}
	for _, k := range []int{1, 3} {
		hits, err := st.SearchVectors(context.Background(), VectorQuery{ModelID: "m", Vec: q, K: k})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			if math.IsNaN(h.Similarity) {
				t.Fatalf("K=%d: hit %q has NaN similarity", k, h.Element.QualifiedName)
			}
		}
		if k == 1 {
			if len(hits) != 1 || hits[0].Element.QualifiedName != "b_good.go::BGood" {
				t.Fatalf("K=1 hits = %+v, want only b_good.go::BGood", hits)
			}
		}
	}
}
