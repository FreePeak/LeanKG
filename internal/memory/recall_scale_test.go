package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// synthText is n words from a skewed vocabulary, with a path now and then, the
// shape of a transcript turn.
func synthText(r *rand.Rand, n int) string {
	var b strings.Builder
	for i := range n {
		if i%40 == 39 {
			fmt.Fprintf(&b, "see /srv/app/file_%d.go:%d\n", r.Intn(500), r.Intn(900))
		}
		fmt.Fprintf(&b, "term%d ", int(r.ExpFloat64()*400))
	}
	return b.String()
}

// synthBanks writes banks JSONL files of the given byte sizes under root, with
// rows of about rowBytes.
func synthBanks(t *testing.T, root string, rowBytes int, sizes ...int) {
	t.Helper()
	r := rand.New(rand.NewSource(1))
	if err := os.MkdirAll(filepath.Join(root, "banks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, size := range sizes {
		var b strings.Builder
		for j := 0; b.Len() < size; j++ {
			tags := []string{"project:x"}
			if j%3 == 0 {
				tags = []string{"project:y"}
			}
			line, err := json.Marshal(Entry{ID: fmt.Sprintf("b%d-%d", i, j), Content: synthText(r, rowBytes/8), Source: "s",
				Timestamp: int64(1000 + j%7), Metadata: map[string]any{"tags": tags}})
			if err != nil {
				t.Fatal(err)
			}
			b.Write(line)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(filepath.Join(root, "banks", fmt.Sprintf("bank%02d.jsonl", i)), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// singlePass is the ranking recall had before it ranked a long query in passes:
// one bm25 query, every matching row read, then ordered, deduped and filtered.
func singlePass(t *testing.T, m *Memory, banks []string, query string, limit int, keep func(Entry) bool) []string {
	t.Helper()
	args := []any{matchQuery(query)}
	for _, b := range banks {
		args = append(args, b)
	}
	rows, err := m.fts.Query(`SELECT bank, doc, bm25(memory_fts) FROM memory_fts WHERE memory_fts MATCH ? AND kind = 'bank' AND bank IN (?`+
		strings.Repeat(",?", len(banks)-1)+`)`, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type hit struct {
		e     Entry
		score float64
		bank  int
	}
	var hits []hit
	for rows.Next() {
		var bank, doc string
		var h hit
		if err := rows.Scan(&bank, &doc, &h.score); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(doc), &h.e); err != nil {
			t.Fatal(err)
		}
		h.bank = slices.Index(banks, bank)
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.score != b.score {
			return a.score < b.score
		}
		if a.e.Timestamp != b.e.Timestamp {
			return a.e.Timestamp > b.e.Timestamp
		}
		return a.bank < b.bank
	})
	var ids []string
	seen := map[string]bool{}
	for _, h := range hits {
		if seen[h.e.ID] || len(ids) == limit {
			continue
		}
		seen[h.e.ID] = true
		if keep == nil || keep(h.e) {
			ids = append(ids, h.e.ID)
		}
	}
	return ids
}

// TestRecallRanksLikeOnePass pins that recall returns the ids, in the order,
// one bm25 query over the whole bank set returns, for short and long queries,
// with ties and with a filter.
func TestRecallRanksLikeOnePass(t *testing.T) {
	root := t.TempDir()
	synthBanks(t, root, 400, 60<<10, 30<<10, 10<<10)
	// Rows of one body tie on score: the newer one, then the first bank, wins.
	dup := `{"id":"%s","content":"term1 term2 term3 tiebreak","timestamp":%d}` + "\n"
	for bank, rows := range map[string]string{
		"bank00": fmt.Sprintf(dup, "old", 1) + fmt.Sprintf(dup, "new", 2) + fmt.Sprintf(dup, "shared", 2),
		"bank01": fmt.Sprintf(dup, "other-bank", 2) + fmt.Sprintf(dup, "shared", 2),
	} {
		f, err := os.OpenFile(filepath.Join(root, "banks", bank+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(rows); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	m, err := OpenRoot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	banks := []string{"bank00", "bank01", "bank02"}
	onlyX := func(e Entry) bool {
		tags, _ := e.Metadata["tags"].([]any)
		return len(tags) == 0 || tags[0] == "project:x"
	}
	r := rand.New(rand.NewSource(7))
	queries := []string{"tiebreak", "term1 term2 term3 tiebreak"}
	for _, words := range []int{1, 3, 8, 40, 200, 700} {
		queries = append(queries, synthText(r, words), synthText(r, words))
	}
	for _, q := range queries {
		for _, keep := range []func(Entry) bool{nil, onlyX} {
			got, err := m.RecallFiltered(context.Background(), banks, q, 12, keep)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, e := range got {
				ids = append(ids, e.ID)
			}
			if want := singlePass(t, m, banks, q, 12, keep); !slices.Equal(ids, want) {
				t.Errorf("query %.60q filtered=%v:\n got %v\nwant %v", q, keep != nil, ids, want)
			}
		}
	}
}

// TestRecallLatencyAtScale is the measured bound on the owner's data shape: 23
// banks, 12 MB. It measures time, so it runs only with LEANKG_RECALL_PERF=1.
func TestRecallLatencyAtScale(t *testing.T) {
	if os.Getenv("LEANKG_RECALL_PERF") == "" {
		t.Skip("set LEANKG_RECALL_PERF=1 to measure recall, list and retain at scale")
	}
	sizes := []int{4 << 20, 2 << 20}
	for len(sizes) < 23 {
		sizes = append(sizes, 6<<20/21)
	}
	ctx := context.Background()
	report := func(what string, d []time.Duration) (p95 time.Duration) {
		slices.Sort(d)
		p95 = d[len(d)*95/100]
		t.Logf("%s p50=%v p95=%v max=%v", what, d[len(d)/2].Round(time.Millisecond), p95.Round(time.Millisecond), d[len(d)-1].Round(time.Millisecond))
		return p95
	}
	timed := func(fn func() error) time.Duration {
		start := time.Now()
		if err := fn(); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	for _, rowBytes := range []int{2 << 10, 64 << 10} {
		root := t.TempDir()
		synthBanks(t, root, rowBytes, sizes...)
		var m *Memory
		t.Logf("row=%d rebuild of a missing index %v", rowBytes, timed(func() (err error) {
			m, err = OpenRoot(ctx, root)
			return err
		}))
		r := rand.New(rand.NewSource(2))
		for _, words := range []int{8, 200, 1000} {
			var d []time.Duration
			for range 8 {
				q := synthText(r, words)
				d = append(d, timed(func() error {
					_, err := m.RecallBanks(ctx, []string{"bank00"}, q, 8)
					return err
				}))
			}
			// A pasted page of 1000 words ranks in about half a second.
			bound := 300 * time.Millisecond
			if words > 200 {
				bound = time.Second
			}
			if p95 := report(fmt.Sprintf("row=%d words=%d recall", rowBytes, words), d); p95 > bound {
				t.Errorf("row=%d words=%d: recall p95 %v, want under %v", rowBytes, words, p95, bound)
			}
		}
		var list, retain []time.Duration
		for range 4 {
			list = append(list, timed(func() error { _, _, err := m.List("bank00", 0, 0); return err }))
			retain = append(retain, timed(func() error {
				_, err := m.RetainReplacing(ctx, "bank00", []Entry{{Content: synthText(r, 300), Metadata: map[string]any{"document_id": "doc"}}}, []string{"doc"})
				return err
			}))
		}
		// The whole 4 MB bank is read, and rewritten by a document replace.
		for what, d := range map[string][]time.Duration{"list": list, "retain": retain} {
			if p95 := report(fmt.Sprintf("row=%d %s", rowBytes, what), d); p95 > time.Second {
				t.Errorf("row=%d: %s p95 %v, want under 1s", rowBytes, what, p95)
			}
		}
		// A recall shares the index connection with the writer's transaction.
		stop, written := make(chan struct{}), make(chan error, 1)
		go func() {
			for {
				select {
				case <-stop:
					written <- nil
					return
				default:
				}
				if _, err := m.RetainReplacing(ctx, "bank00", []Entry{{Content: "one turn", Metadata: map[string]any{"document_id": "doc"}}}, []string{"doc"}); err != nil {
					written <- err
					return
				}
			}
		}()
		var during []time.Duration
		for range 12 {
			during = append(during, timed(func() error {
				_, err := m.RecallBanks(ctx, []string{"bank00"}, synthText(r, 8), 8)
				return err
			}))
		}
		close(stop)
		if err := <-written; err != nil {
			t.Fatal(err)
		}
		if p95 := report(fmt.Sprintf("row=%d recall during retains", rowBytes), during); p95 > time.Second {
			t.Errorf("row=%d: recall during retains p95 %v, want under 1s", rowBytes, p95)
		}
		m.Close()
		// A server start over an index that is already built.
		cold := timed(func() error {
			s, err := OpenServingRoot(ctx, root)
			if err != nil {
				return err
			}
			defer s.Close()
			_, err = s.RecallBanks(ctx, []string{"bank00"}, synthText(r, 8), 8)
			return err
		})
		t.Logf("row=%d open and first recall %v", rowBytes, cold.Round(time.Millisecond))
		if cold > time.Second {
			t.Errorf("row=%d: open and first recall %v, want under 1s", rowBytes, cold)
		}
	}
}
