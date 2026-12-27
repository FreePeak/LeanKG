package memory

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// indexVersion versions the derived index.db layout. On open, a different
// stored version rebuilds the whole index from the Markdown files and JSONL
// banks (the sources of truth), so an upgrade never needs a migration.
//
// "3": index rows pass through Redact, so memory written before write-side
// redaction is masked when the index is rebuilt.
//
// "4": the body column holds searchFold text (NFC, đ as d), and a file row
// carries its original line in doc.
const indexVersion = "4"

// ensureIndex rebuilds index.db when it was built by another version.
func (m *Memory) ensureIndex(ctx context.Context) error {
	if current, err := m.indexCurrent(ctx); current || err != nil {
		return err
	}
	return m.rebuildIndex(ctx)
}

func (m *Memory) indexCurrent(ctx context.Context) (bool, error) {
	var v string
	err := m.fts.QueryRowContext(ctx, `SELECT value FROM memory_meta WHERE key = 'index_version'`).Scan(&v)
	if err != nil && err != sql.ErrNoRows {
		return false, fmt.Errorf("memory: read index version: %w", err)
	}
	return err == nil && v == indexVersion, nil
}

// rebuildIndex re-derives every index row and cursor from the source files.
// The holder of the lock may be rebuilding too, so it waits longer than a write
// does, and does nothing when that holder has finished the job.
func (m *Memory) rebuildIndex(ctx context.Context) error {
	unlock, err := m.lockBanksWithin(ctx, rebuildLockWait)
	if err != nil {
		return err
	}
	defer unlock()
	if current, err := m.indexCurrent(ctx); current || err != nil {
		return err
	}
	tx, err := m.fts.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range []string{`DELETE FROM memory_fts`, `DELETE FROM memory_cursors`} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("memory: clear index: %w", err)
		}
	}
	keys := []string{"MEMORY.md", "USER.md"}
	if topics, err := m.readDir("topics"); err == nil {
		for _, t := range topics {
			if !t.IsDir() && strings.HasSuffix(t.Name(), ".md") {
				keys = append(keys, "topics/"+t.Name())
			}
		}
	}
	for _, key := range keys {
		data, err := m.readFile(filepath.FromSlash(key))
		if err != nil {
			continue
		}
		if err := insertFileRows(ctx, tx, key, string(data)); err != nil {
			return err
		}
	}
	banks, _ := m.readDir("banks")
	for _, b := range banks {
		if b.IsDir() || !strings.HasSuffix(b.Name(), ".jsonl") {
			continue
		}
		bank := strings.TrimSuffix(b.Name(), ".jsonl")
		entries, err := m.readBankRows(bank)
		if err != nil {
			return err
		}
		if err := insertBankRows(ctx, tx, bank, entries); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO memory_meta (key, value) VALUES ('index_version', ?)`, indexVersion); err != nil {
		return err
	}
	return tx.Commit()
}

// insertBankRows indexes entries of one bank and advances the cursors.
func insertBankRows(ctx context.Context, tx *sql.Tx, bank string, entries []Entry) error {
	bank = sanitizeBank(bank)
	redacted := redactEntries(slices.Clone(entries))
	for _, e := range redacted {
		doc, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO memory_fts(kind, path, bank, entry_id, doc, body) VALUES ('bank', '', ?, ?, ?, ?)`,
			bank, e.ID, string(doc), searchFold(e.Content)); err != nil {
			return fmt.Errorf("memory: index bank row: %w", err)
		}
		turn, ok := intOf(e.Metadata["retained_through_user_turn"])
		if !ok {
			continue
		}
		if err := raiseCursor(ctx, tx, "bank", bank, turn); err != nil {
			return err
		}
		if sid, _ := e.Metadata["session_id"].(string); sid != "" {
			if err := raiseCursor(ctx, tx, "session", sid, turn); err != nil {
				return err
			}
		}
	}
	return nil
}

func raiseCursor(ctx context.Context, tx *sql.Tx, kind, key string, v int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO memory_cursors (kind, key, value) VALUES (?, ?, ?)
		ON CONFLICT (kind, key) DO UPDATE SET value = MAX(value, excluded.value)`, kind, key, v)
	return err
}

// intOf reads a cursor value: int in memory, float64 after a JSON round trip.
func intOf(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}

// indexAppendLocked indexes freshly appended rows. Callers hold bankMu.
func (m *Memory) indexAppendLocked(ctx context.Context, bank string, entries []Entry) error {
	wctx := context.WithoutCancel(ctx)
	tx, err := m.fts.BeginTx(wctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertBankRows(wctx, tx, bank, entries); err != nil {
		return err
	}
	return tx.Commit()
}

// reindexBankLocked re-derives one bank's rows after a rewrite (document
// replace/delete) and recomputes the cursors it can have changed. Callers
// hold bankMu.
func (m *Memory) reindexBankLocked(ctx context.Context, bank string) error {
	wctx := context.WithoutCancel(ctx)
	entries, err := m.readBankRows(bank)
	if err != nil {
		return err
	}
	key := sanitizeBank(bank)
	tx, err := m.fts.BeginTx(wctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range []struct {
		q    string
		args []any
	}{
		{`DELETE FROM memory_fts WHERE kind = 'bank' AND bank = ?`, []any{key}},
		{`DELETE FROM memory_cursors WHERE kind = 'bank' AND key = ?`, []any{key}},
	} {
		if _, err := tx.ExecContext(wctx, stmt.q, stmt.args...); err != nil {
			return err
		}
	}
	if err := insertBankRows(wctx, tx, bank, entries); err != nil {
		return err
	}
	if _, err := tx.ExecContext(wctx, `DELETE FROM memory_vectors WHERE bank = ? AND entry_id NOT IN
		(SELECT entry_id FROM memory_fts WHERE kind = 'bank' AND bank = ?)`, key, key); err != nil {
		return err
	}
	// Session cursors span banks: recompute them all from the indexed rows.
	if _, err := tx.ExecContext(wctx, `DELETE FROM memory_cursors WHERE kind = 'session'`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(wctx, `INSERT INTO memory_cursors (kind, key, value)
		SELECT 'session', json_extract(doc, '$.metadata.session_id'),
		       MAX(CAST(json_extract(doc, '$.metadata.retained_through_user_turn') AS INTEGER))
		FROM memory_fts
		WHERE kind = 'bank'
		  AND json_extract(doc, '$.metadata.session_id') IS NOT NULL
		  AND json_extract(doc, '$.metadata.retained_through_user_turn') IS NOT NULL
		GROUP BY 2`); err != nil {
		return fmt.Errorf("memory: recompute session cursors: %w", err)
	}
	return tx.Commit()
}

// cursor reads one stored cursor.
func (m *Memory) cursor(ctx context.Context, kind, key string) (int, bool) {
	var v int
	if err := m.fts.QueryRowContext(ctx, `SELECT value FROM memory_cursors WHERE kind = ? AND key = ?`, kind, key).Scan(&v); err != nil {
		return 0, false
	}
	return v, true
}

// recallIndexed ranks bank rows by bm25 over the requested banks. Rows are
// deduped by id in score order (a tie keeps bank order), filtered by keep
// BEFORE the limit (the hindsight tag filter contract), and only rows that
// match at least one query term surface. Each returned row carries its
// relative Score (Entry.Score). denseIDs names the rows the dense arm ranked
// (nil when it did not contribute).
func (m *Memory) recallIndexed(ctx context.Context, banks []string, query string, limit int, keep func(Entry) bool) (out []Entry, denseIDs map[string]bool, err error) {
	if err := m.ready(ctx); err != nil {
		return nil, nil, stoppedRecall(ctx, "waiting for the index", err)
	}
	terms := matchTerms(query)
	if len(terms) == 0 || len(banks) == 0 {
		return nil, nil, nil
	}
	var dense []Entry
	if v := m.vectorizer(); v != nil {
		dense = m.denseWithin(ctx, v, banks, query)
		if err := ctx.Err(); err != nil {
			return nil, nil, stoppedRecall(ctx, "waiting for the embedding provider", err)
		}
	}
	// One snapshot, so a write between two passes cannot mix two indexes.
	tx, err := m.readDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, stoppedRecall(ctx, "ranking", fmt.Errorf("memory: recall: %w", err))
	}
	defer func() { _ = tx.Rollback() }()
	hits, err := rankBankRows(ctx, tx, banks, terms)
	if err != nil {
		return nil, nil, stoppedRecall(ctx, "ranking", fmt.Errorf("memory: recall: %w", err))
	}
	// admit keeps the rows the filter accepts, until the page is full.
	admit := func(e Entry) bool {
		if keep == nil || keep(e) {
			out = append(out, e)
		}
		return len(out) < limit
	}
	if len(dense) == 0 {
		err = eachRanked(ctx, tx, hits, admit)
	} else {
		// Fusion ranks by position in both lists, so it needs every row.
		var lexical []Entry
		err = eachRanked(ctx, tx, hits, func(e Entry) bool {
			lexical = append(lexical, e)
			return true
		})
		denseIDs = make(map[string]bool, len(dense))
		for _, d := range dense {
			denseIDs[d.ID] = true
		}
		for _, e := range fuseRRF(lexical, dense) {
			if !admit(e) {
				break
			}
		}
	}
	if err != nil {
		return nil, nil, stoppedRecall(ctx, "reading rows", fmt.Errorf("memory: recall: %w", err))
	}
	return redactEntries(out), denseIDs, nil
}

// StoppedError is a recall the caller gave up on; Step is what it was doing.
type StoppedError struct {
	Step string
	Err  error // the context's error
}

func (e *StoppedError) Error() string {
	return "memory: recall stopped while " + e.Step + ": " + e.Err.Error()
}

func (e *StoppedError) Unwrap() error { return e.Err }

// stoppedRecall returns err, or, when ctx is done, the step it ended at.
func stoppedRecall(ctx context.Context, step string, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		return &StoppedError{Step: step, Err: cerr}
	}
	return err
}

// recallTermsPerPass is how many query terms one bm25 pass ranks. FTS5 ranks a
// row in time proportional to its hits times the query's phrases, so one pass
// over a pasted prompt takes seconds. bm25 is a sum over the phrases, so passes
// over groups of terms add up to the same score.
const recallTermsPerPass = 32

// rankPasses splits terms into passes. A term the query repeats is ranked once
// and counted times[term] times; the terms of one pass share that count.
func rankPasses(terms []string) (passes [][]string, times map[string]float64) {
	times = map[string]float64{}
	var uniq []string
	for _, t := range terms {
		if times[t]++; times[t] == 1 {
			uniq = append(uniq, t)
		}
	}
	slices.SortStableFunc(uniq, func(a, b string) int { return cmp.Compare(times[a], times[b]) })
	for len(uniq) > 0 {
		n := 1
		for n < len(uniq) && n < recallTermsPerPass && times[uniq[n]] == times[uniq[0]] {
			n++
		}
		passes, uniq = append(passes, uniq[:n]), uniq[n:]
	}
	return passes, times
}

// rankedRow is one bank row that matches the query. Its JSON is read only if
// the page reaches it.
type rankedRow struct {
	rowid int64
	bank  int // position of its bank in the request
	score float64
	hit   bool
}

// rankBankRows returns the rows of banks that match any term, best bm25 score
// first; rows of one score stay in index order.
func rankBankRows(ctx context.Context, tx *sql.Tx, banks, terms []string) ([]*rankedRow, error) {
	order := make(map[string]int, len(banks))
	args := make([]any, 0, len(banks))
	for i, b := range banks {
		key := sanitizeBank(b)
		if _, dup := order[key]; !dup {
			order[key] = i
			args = append(args, key)
		}
	}
	var all []*rankedRow
	byRow := map[int64]*rankedRow{}
	err := eachRow(ctx, tx, `SELECT rowid, bank FROM memory_fts WHERE kind = 'bank' AND bank IN (?`+
		strings.Repeat(",?", len(args)-1)+`) ORDER BY rowid`, args, func(rows *sql.Rows) error {
		var r rankedRow
		var bank string
		if err := rows.Scan(&r.rowid, &bank); err != nil {
			return err
		}
		r.bank = order[bank]
		all, byRow[r.rowid] = append(all, &r), &r
		return nil
	})
	if err != nil || len(all) == 0 {
		return nil, err
	}
	passes, times := rankPasses(terms)
	for _, pass := range passes {
		err := eachRow(ctx, tx, `SELECT rowid, bm25(memory_fts) FROM memory_fts WHERE memory_fts MATCH ?`,
			[]any{strings.Join(pass, " OR ")}, func(rows *sql.Rows) error {
				var rowid int64
				var score float64
				if err := rows.Scan(&rowid, &score); err != nil {
					return err
				}
				if r := byRow[rowid]; r != nil {
					r.score, r.hit = r.score+times[pass[0]]*score, true
				}
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	hits := slices.DeleteFunc(all, func(r *rankedRow) bool { return !r.hit })
	slices.SortStableFunc(hits, func(a, b *rankedRow) int { return cmp.Compare(a.score, b.score) }) // bm25: more negative = better
	return hits, nil
}

// eachRanked reads the rows of hits, best first and each id once, until yield
// returns false. K7: equal relevance prefers the newer row, so a stale row
// cannot outrank a fresh one with the same score; bank order is the last
// tie-break (project before shared).
func eachRanked(ctx context.Context, tx *sql.Tx, hits []*rankedRow, yield func(Entry) bool) error {
	type row struct {
		e    Entry
		bank int
	}
	seen := map[string]bool{}
	for len(hits) > 0 {
		n := 1
		for n < len(hits) && hits[n].score == hits[0].score {
			n++
		}
		tied := make([]row, 0, n)
		for _, h := range hits[:n] {
			var doc string
			if err := tx.QueryRowContext(ctx, `SELECT doc FROM memory_fts WHERE rowid = ?`, h.rowid).Scan(&doc); err != nil {
				return err
			}
			r := row{bank: h.bank}
			if json.Unmarshal([]byte(doc), &r.e) != nil {
				continue
			}
			r.e.Score = -h.score // bm25 is more negative for better matches
			tied = append(tied, r)
		}
		slices.SortStableFunc(tied, func(a, b row) int {
			return cmp.Or(cmp.Compare(b.e.Timestamp, a.e.Timestamp), cmp.Compare(a.bank, b.bank))
		})
		for _, r := range tied {
			if seen[r.e.ID] {
				continue
			}
			seen[r.e.ID] = true
			if !yield(r.e) {
				return nil
			}
		}
		hits = hits[n:]
	}
	return nil
}

// eachRow runs query on tx and calls scan for every row.
func eachRow(ctx context.Context, tx *sql.Tx, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
