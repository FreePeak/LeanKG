package memory

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/FreePeak/LeanKG/internal/embed"
)

// Dense recall (RS-19). BM25 finds memories that share words with the
// question; it cannot find "We store embeddings in pgvector" for "which
// database holds the vectors". When the server has a query embedder, bank
// rows are embedded lazily and recall fuses the BM25 ranking with a cosine
// ranking by reciprocal rank fusion. A row that matches on meaning alone is
// admitted only above the collection's calibrated noise floor (the best score
// off-topic text reaches), so an unrelated question still recalls nothing —
// recalled rows are injected into agent prompts, where noise is a cost.

// denseArm is the dense recall arm: the embedding provider whose vector space
// the rows are stored in, and the calibrated noise floor of that collection.
// Without a floor the arm is off.
type denseArm struct {
	p     embed.Provider
	floor func(context.Context) (float64, bool)
}

// SetProvider enables dense recall with p, whose collection noise floor is
// floor (nil p disables dense recall). Rows embedded under another vector
// space key are ignored and re-embedded.
func (m *Memory) SetProvider(p embed.Provider, floor func(context.Context) (float64, bool)) {
	m.vecMu.Lock()
	defer m.vecMu.Unlock()
	if p == nil {
		m.vec = nil
		return
	}
	m.vec = &denseArm{p: p, floor: floor}
}

// SetKeepModelIDs names the vector collections that survive the stale
// sweep. Empty (the default) means "keep every collection": a caller that
// does not know which collection is live must not be able to delete it —
// the same rule the store-side sweep follows (maintain.DeleteStaleStamps).
//
// The serve path sets it to the query embedder's model id, which is the
// collection the dense arm reads.
func (m *Memory) SetKeepModelIDs(ids []string) {
	m.vecMu.Lock()
	defer m.vecMu.Unlock()
	m.keepModelIDs = append([]string(nil), ids...)
}

// modelIDOf is the model id part of a vector space key
// ("model|revision|provider|dims|chunker|prefixes"): the model id is the
// first field, the rest describes the space the model was embedded in.
func modelIDOf(key string) string {
	if i := strings.IndexByte(key, '|'); i >= 0 {
		return key[:i]
	}
	return key
}

// PruneStaleVectors drops the vector collections under a model id the
// memory index does not use any more, and reports how many collections and
// rows went.
//
// It mirrors the store-side stale-stamp sweep: only the collections that
// are NOT live go, and with no live collection known, nothing is dropped at
// all. The live collection is the wired vectorizer's, unless the caller
// named the keep set explicitly (the serve path names the embedder's model
// id, which is the same collection).
//
// Measured before this existed: the memory index held 427 vectors
// (655,872 B) under the stale model id "local|bge-small-en-v1.5-f16.gguf|
// local|384" next to the live collection's 690 rows (1,413,120 B), and the
// old collection was never collected — dense.go keys vectors by model, so
// nothing ever looked at it again.
func (m *Memory) PruneStaleVectors(ctx context.Context) (models int, vectors int, err error) {
	if err := m.ready(ctx); err != nil {
		return 0, 0, err
	}
	m.vecMu.Lock()
	defer m.vecMu.Unlock()
	keep := m.keepModelIDs
	if len(keep) == 0 && m.vec != nil {
		if id := m.vec.p.Identity().Model; id != "" {
			keep = []string{id}
		}
	}
	live := make(map[string]bool, len(keep))
	for _, id := range keep {
		if id != "" {
			live[id] = true
		}
	}
	if len(live) == 0 {
		// Nothing is known to be live: keep every collection.
		return 0, 0, nil
	}
	rows, err := m.fts.QueryContext(ctx, `SELECT model, COUNT(*) FROM memory_vectors GROUP BY model`)
	if err != nil {
		return 0, 0, fmt.Errorf("memory: read vector collections: %w", err)
	}
	type stale struct {
		model string
		count int
	}
	var drop []stale
	for rows.Next() {
		var model string
		var count int
		if err := rows.Scan(&model, &count); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("memory: read vector collections: %w", err)
		}
		if !live[modelIDOf(model)] {
			drop = append(drop, stale{model, count})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("memory: read vector collections: %w", err)
	}
	for _, d := range drop {
		if _, err := m.fts.ExecContext(ctx, `DELETE FROM memory_vectors WHERE model = ?`, d.model); err != nil {
			return models, vectors, fmt.Errorf("memory: prune vector collection %s: %w", d.model, err)
		}
		models++
		vectors += d.count
	}
	return models, vectors, nil
}

func (m *Memory) vectorizer() *denseArm {
	m.vecMu.Lock()
	defer m.vecMu.Unlock()
	return m.vec
}

// denseMinWords gates the dense arm to natural-language questions. The
// noise floor is calibrated on sentence-length probes; a one- or two-word
// query embeds close to almost everything (validation: "alpha" recalled
// "gamma deploy note"), while BM25 is already precise for keyword queries.
const denseMinWords = 3

func wordCount(q string) int {
	return len(strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
}

const (
	denseEmbedBatch  = 32
	denseEmbedPerRun = 256 // rows embedded per recall call; the rest catch up on later calls
	rrfK             = 60
	// denseRecallTimeout bounds one whole dense recall (probe, vectors, query
	// embedding and scan), which may outlive the recall that asked (denseWait).
	denseRecallTimeout = 20 * time.Second
)

// ensureVectors embeds bank rows of the given banks that have no vector in
// v's space yet, at most denseEmbedPerRun per call.
func (m *Memory) ensureVectors(ctx context.Context, v *denseArm, banks []string) error {
	key := v.p.Identity().Key()
	args := make([]any, 0, len(banks)+2)
	marks := make([]string, 0, len(banks))
	for _, b := range banks {
		args = append(args, sanitizeBank(b))
		marks = append(marks, "?")
	}
	args = append(args, key, denseEmbedPerRun) // SQL order: banks…, model, limit
	rows, err := m.fts.QueryContext(ctx, `SELECT f.bank, f.entry_id, json_extract(f.doc, '$.content') FROM memory_fts f
		WHERE f.kind = 'bank' AND f.bank IN (`+strings.Join(marks, ",")+`)
		  AND NOT EXISTS (SELECT 1 FROM memory_vectors v WHERE v.model = ? AND v.bank = f.bank AND v.entry_id = f.entry_id)
		LIMIT ?`, args...)
	if err != nil {
		return err
	}
	type pending struct{ bank, id, body string }
	var todo []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.bank, &p.id, &p.body); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, p)
	}
	rows.Close()
	for i := 0; i < len(todo); i += denseEmbedBatch {
		batch := todo[i:min(i+denseEmbedBatch, len(todo))]
		texts := make([]string, len(batch))
		for j, p := range batch {
			texts[j] = p.body
		}
		vecs, err := embed.EmbedDocuments(ctx, v.p, texts)
		if err != nil || len(vecs) != len(batch) {
			return err
		}
		for j, p := range batch {
			if _, err := m.fts.ExecContext(ctx, `INSERT OR REPLACE INTO memory_vectors (model, bank, entry_id, vec) VALUES (?, ?, ?, ?)`,
				key, p.bank, p.id, encodeVec(vecs[j])); err != nil {
				return err
			}
		}
	}
	return nil
}

// denseWait is how long a recall waits for the dense arm before it answers from
// the text index. A ready provider answers well within it, and clients give up
// after about 3 s.
const denseWait = 500 * time.Millisecond

// denseJobs tracks the dense calls of one handle, so that a slow provider costs
// recall neither its time nor a queue, and Close ends what still runs.
type denseJobs struct {
	late atomic.Int32 // calls that outlived their recall and still run

	mu      sync.Mutex
	wg      sync.WaitGroup
	closing chan struct{} // closed by stop
	stopped bool
}

// start runs fn on a context that Close cancels and that outlives ctx, so the
// vectors a slow first recall embeds are there for a later one. It reports
// false after stop.
func (j *denseJobs) start(ctx context.Context, fn func(context.Context)) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.stopped {
		return false
	}
	if j.closing == nil {
		j.closing = make(chan struct{})
	}
	closing := j.closing
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j.wg.Add(2)
	go func() {
		defer j.wg.Done()
		select {
		case <-closing:
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		defer j.wg.Done()
		defer cancel()
		fn(ctx)
	}()
	return true
}

func (j *denseJobs) stop() {
	j.mu.Lock()
	if !j.stopped && j.closing != nil {
		close(j.closing)
	}
	j.stopped = true
	j.mu.Unlock()
	j.wg.Wait()
}

// denseWithin returns the dense candidates that arrive within denseWait, else
// none. While a call runs late no other is started: the provider is not ready,
// and recall answers from the text index at once.
func (m *Memory) denseWithin(ctx context.Context, v *denseArm, banks []string, query string) []Entry {
	if m.dense.late.Load() > 0 {
		return nil
	}
	const waiting, answered, late = 0, 1, 2
	var state atomic.Int32
	done := make(chan []Entry, 1)
	banks = slices.Clone(banks)
	if !m.dense.start(ctx, func(ctx context.Context) {
		out := m.denseCandidates(ctx, v, banks, query)
		if state.CompareAndSwap(waiting, answered) {
			done <- out
		} else {
			m.dense.late.Add(-1)
		}
	}) {
		return nil
	}
	timer := time.NewTimer(denseWait)
	defer timer.Stop()
	select {
	case out := <-done:
		return out
	case <-ctx.Done():
	case <-timer.C:
	}
	// Counted before the call can see that it is late.
	m.dense.late.Add(1)
	if state.CompareAndSwap(waiting, late) {
		return nil
	}
	m.dense.late.Add(-1)
	return <-done
}

// denseCandidates returns the bank rows whose similarity to the query beats
// the noise floor, best first.
func (m *Memory) denseCandidates(ctx context.Context, v *denseArm, banks []string, query string) []Entry {
	if wordCount(query) < denseMinWords {
		return nil
	}
	// One deadline for the whole dense recall, not one per batch: a hung query
	// embedder does not run for ever.
	ctx, cancel := context.WithTimeout(ctx, denseRecallTimeout)
	defer cancel()
	// Resolve the vector space (a sidecar's revision) before its key and its
	// calibrated floor are read.
	if err := v.p.Probe(ctx); err != nil {
		return nil
	}
	floor, ok := v.floor(ctx)
	if !ok {
		return nil
	}
	if err := m.ensureVectors(ctx, v, banks); err != nil {
		return nil // dense arm unavailable: BM25 still answers
	}
	qv, err := embed.EmbedQuery(ctx, v.p, query)
	if err != nil || len(qv) == 0 {
		return nil
	}
	args := []any{v.p.Identity().Key()}
	marks := make([]string, 0, len(banks))
	for _, b := range banks {
		args = append(args, sanitizeBank(b))
		marks = append(marks, "?")
	}
	rows, err := m.fts.QueryContext(ctx, `SELECT f.doc, v.vec FROM memory_vectors v
		JOIN memory_fts f ON f.kind = 'bank' AND f.bank = v.bank AND f.entry_id = v.entry_id
		WHERE v.model = ? AND v.bank IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	type scored struct {
		e   Entry
		sim float64
	}
	var out []scored
	for rows.Next() {
		var doc string
		var blob []byte
		if rows.Scan(&doc, &blob) != nil {
			continue
		}
		sim := cosine(qv, decodeVec(blob))
		if sim <= floor {
			continue
		}
		var e Entry
		if json.Unmarshal([]byte(doc), &e) == nil {
			out = append(out, scored{e, sim})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].sim > out[j].sim })
	entries := make([]Entry, len(out))
	for i, s := range out {
		entries[i] = s.e
		entries[i].Score = s.sim // cosine; fuseRRF replaces it with the fused score
	}
	return entries
}

// fuseRRF merges ranked entry lists by reciprocal rank fusion (k=60), ties
// broken by first appearance; entries are keyed by id.
func fuseRRF(lists ...[]Entry) []Entry {
	score := map[string]float64{}
	first := map[string]Entry{}
	var order []string
	for _, l := range lists {
		for i, e := range l {
			if _, ok := first[e.ID]; !ok {
				first[e.ID] = e
				order = append(order, e.ID)
			}
			score[e.ID] += 1 / float64(rrfK+i+1)
		}
	}
	// Equal fusion score prefers the newer row (K7), matching the lexical
	// tie-break in recallIndexed: a stale row must not outrank a fresh one just
	// because the two arms agreed on it equally.
	sort.SliceStable(order, func(i, j int) bool {
		if score[order[i]] != score[order[j]] {
			return score[order[i]] > score[order[j]]
		}
		return first[order[i]].Timestamp > first[order[j]].Timestamp
	})
	out := make([]Entry, len(order))
	for i, id := range order {
		out[i] = first[id]
		out[i].Score = score[id]
	}
	return out
}

func encodeVec(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func decodeVec(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return -1
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return -1
	}
	return dot / math.Sqrt(na*nb)
}
