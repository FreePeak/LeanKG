package memory

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	_ "modernc.org/sqlite"

	"github.com/FreePeak/LeanKG/internal/leankghome"
)

// openFTS opens (creating if needed) the FTS5 side index at path and applies
// its schema. It mirrors the store's DSN style: busy_timeout plus WAL, one
// connection so writes serialize.
func openFTS(ctx context.Context, path string) (*sql.DB, error) {
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if err := initSchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// openDB is openFTS without the schema: it creates the file but does not read
// or write it yet.
func openDB(path string) (*sql.DB, error) {
	if err := leankghome.PrepareDatabase(path); err != nil {
		return nil, fmt.Errorf("memory: %w", err)
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("memory: open FTS index %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func initSchema(ctx context.Context, db *sql.DB) error {
	// modernc.org/sqlite builds FTS5 in; these statements fail as one
	// ErrNoRows-shaped nothing if not, which the round-trip test catches.
	for _, stmt := range []string{
		// RS-18: one ranked index over memory files (one row per line) and
		// bank rows (one row per entry, the entry JSON carried in `doc` so
		// recall never re-reads the JSONL). porter stems (embedding ~
		// embeddings), remove_diacritics 2 folds accents (tim kiem ~ tìm
		// kiếm), bm25 weighs rare terms over common ones. The JSONL banks and
		// Markdown files stay the source of truth; this file is derived and
		// rebuilt from them when indexVersion changes.
		`DROP TABLE IF EXISTS memory_index`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(
			kind UNINDEXED, path UNINDEXED, bank UNINDEXED, entry_id UNINDEXED, doc UNINDEXED, body,
			tokenize='porter unicode61 remove_diacritics 2')`,
		`CREATE TABLE IF NOT EXISTS memory_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		// RS-20: retain cursors, maintained on append, so a retain no longer
		// re-reads every bank file to find them.
		// RS-19: dense recall vectors, keyed by vector space (model) so a
		// model change re-embeds instead of mixing spaces. Derived like the
		// rest of this file: losing it only costs re-embedding.
		`CREATE TABLE IF NOT EXISTS memory_vectors (
			model TEXT NOT NULL, bank TEXT NOT NULL, entry_id TEXT NOT NULL, vec BLOB NOT NULL,
			PRIMARY KEY (model, bank, entry_id))`,
		`CREATE TABLE IF NOT EXISTS memory_cursors (
			kind TEXT NOT NULL, key TEXT NOT NULL, value INTEGER NOT NULL, PRIMARY KEY (kind, key))`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("memory: init FTS schema: %w", err)
		}
	}
	return nil
}

// reindex replaces a file's rows in the FTS index. One row per non-empty
// line, path-keyed; called after every successful write.
func (m *Memory) reindex(ctx context.Context, key string) error {
	wctx := context.WithoutCancel(ctx)
	if err := m.deleteRows(wctx, key); err != nil {
		return err
	}
	data, err := m.readNote(key)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	tx, err := m.fts.BeginTx(wctx, nil)
	if err != nil {
		return err
	}
	if err := insertFileRows(wctx, tx, key, string(data)); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func insertFileRows(ctx context.Context, tx *sql.Tx, key, data string) error {
	for i, line := range strings.Split(Redact(data), "\n") {
		if i > 10000 {
			break // index the head; whole-file BLOBs are a W2 upgrade
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO memory_fts(kind, path, bank, entry_id, doc, body) VALUES ('file', ?, '', '', ?, ?)`, key, line, searchFold(line)); err != nil {
			return err
		}
	}
	return nil
}

// deleteRows removes all index rows for one path.
func (m *Memory) deleteRows(ctx context.Context, key string) error {
	wctx := context.WithoutCancel(ctx)
	if _, err := m.fts.ExecContext(wctx, `DELETE FROM memory_fts WHERE kind = 'file' AND path = ?`, key); err != nil {
		return err
	}
	return nil
}

// Hit is one FTS search result.
type Hit struct {
	Path    string
	Snippet string
	Score   float64
}

// Search queries across all memory files and returns up to limit hits
// ordered by bm25 relevance. limit <= 0 means 10. Terms are ORed (a hit
// needs one of them, ranking rewards more and rarer ones) after dropping
// stopwords; the old per-line AND missed any fact whose words spanned two
// lines.
func (m *Memory) Search(ctx context.Context, query string, limit int) ([]Hit, error) {
	match := matchQuery(query)
	if match == "" {
		return []Hit{}, nil
	}
	if limit <= 0 {
		limit = 10
	}
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	rows, err := m.fts.QueryContext(ctx, `
		SELECT path, CASE WHEN doc = '' THEN body ELSE doc END, bm25(memory_fts) AS score
		FROM memory_fts
		WHERE memory_fts MATCH ? AND kind = 'file'
		ORDER BY score
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []Hit{}
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.Path, &h.Snippet, &h.Score); err != nil {
			return nil, err
		}
		h.Snippet = Redact(h.Snippet)
		h.Score = -h.Score // bm25() returns negative-better
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// stopwords are dropped from memory queries: under raw token overlap a row of
// nothing but "the the the and of" outranked real content for "what is the
// plan". A query made only of stopwords keeps them (searching for "it" is
// still a search).
var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be but by can could did do does for from had has have
		how i if in into is it its me my no not of on or our so than that the their them then there these
		they this to was we were what when where which who why will with would you your`) {
		stopwords[w] = true
	}
}

// matchQuery turns free text into a safe FTS5 OR expression of quoted terms,
// stopwords removed. "" when nothing searchable remains.
func matchQuery(query string) string {
	return strings.Join(matchTerms(query), " OR ")
}

// matchTerms is the FTS5 phrases of a query: its words without stopwords, or
// all of them when it has nothing else.
func matchTerms(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(norm.NFC.String(query)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var kept, all []string
	for _, w := range words {
		// Stopwords are matched before the fold: "đo" is not "do".
		term := `"` + searchFold(w) + `"`
		// An older release still running writes unfolded rows.
		if raw := `"` + w + `"`; raw != term {
			term += " OR " + raw
		}
		all = append(all, term)
		if !stopwords[w] {
			kept = append(kept, term)
		}
	}
	if len(kept) == 0 {
		kept = all
	}
	return kept
}

// SpaceReport is the FTS side index's on-disk footprint: total bytes, the
// freelist pages a delete left behind, and the -wal sidecar. It mirrors
// store.SpaceReport so one caller can report both layers in one shape.
type SpaceReport struct {
	Path      string
	SizeBytes int64
	FreeBytes int64
	LiveBytes int64
	PageSize  int64
	WALBytes  int64
}

// Compact reclaims the FTS index's free pages and truncates its WAL sidecar.
//
// Every memory write replaces a path's rows (deleteRows + reindex) — the same
// freelist growth the graph store has, and unbounded here because nothing in
// this package ever compacted. On a long-lived memory server that is a slow
// leak in <root>/index.db and its -wal sidecar, which no amount of Markdown
// editing gives back.
//
// The auto_vacuum upgrade is here for the same reason as in store: SQLite
// adopts a new header mode only while a VACUUM rewrites the file, so the
// request and the VACUUM are both required, and both run at most once, ever.
//
// Safe on a live memory: it takes this handle's own write connection (one per
// Memory, MaxOpenConns(1)) and no other.
//
// Only the bank files whose name starts with one of prefixes are rewritten;
// each bank is rewritten at most once, even when several prefixes match it.
// An empty prefix ("") matches every bank, and an empty list matches none:
// with no prefixes this returns nil and touches nothing. The index work is
// the same either way.
func (m *Memory) CompactPrefix(ctx context.Context, prefixes ...string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	if len(prefixes) == 0 {
		return nil
	}
	var mode int64
	if err := m.fts.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		// An index too old to answer the pragma is not a reason to skip the
		// reclaim; fall through to the vacuum.
		mode = 0
	}
	if mode == 0 {
		if _, err := m.fts.ExecContext(ctx, `PRAGMA auto_vacuum=INCREMENTAL`); err != nil {
			return fmt.Errorf("memory: request incremental vacuum: %w", err)
		}
		if _, err := m.fts.ExecContext(ctx, `VACUUM`); err != nil {
			return fmt.Errorf("memory: enable incremental vacuum: %w", err)
		}
	}
	if _, err := m.fts.ExecContext(ctx, `PRAGMA incremental_vacuum`); err != nil {
		return fmt.Errorf("memory: incremental vacuum: %w", err)
	}
	// The bank JSONL files are the source of truth on disk. A compaction
	// that touched only the FTS side left the duplicate rows in the file
	// forever (measured: the live bank grew ~88.6 KB/day, ~45 rows/day,
	// 448 rows for 304 distinct bodies), so the bank files are rewritten
	// here too — crash-safely, and with no row lost.
	// Every prefix is attempted; the first error is returned after the rest
	// have run. A single prefix behaves as it always did.
	var compactErr error
	for _, prefix := range disjointPrefixes(prefixes) {
		if err := m.compactBanks(ctx, prefix); err != nil && compactErr == nil {
			compactErr = fmt.Errorf("memory: compact banks: %w", err)
		}
	}
	if compactErr != nil {
		return compactErr
	}
	// The stale vector collections go with them: a collection under a model
	// id nobody queries any more is dead weight (dense.go keys vectors by
	// model, so nothing ever looked at it again). The live collection is
	// never touched.
	if _, _, err := m.PruneStaleVectors(ctx); err != nil {
		return fmt.Errorf("memory: prune stale vectors: %w", err)
	}
	if _, err := m.fts.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return fmt.Errorf("memory: wal_checkpoint(TRUNCATE): %w", err)
	}
	return nil
}

// Compact is CompactPrefix over every bank: the maintenance sweep's pass.
func (m *Memory) Compact(ctx context.Context) error {
	return m.CompactPrefix(ctx, "")
}

// disjointPrefixes reduces prefixes to a set in which no bank name can match
// two members, so compactBanks (one prefix per call) rewrites each bank at
// most once. A prefix is dropped when a shorter prefix in the list covers it,
// or when an earlier copy of it is present. Two prefixes that match a common
// bank must be prefix-related, so the survivors are pairwise unrelated.
func disjointPrefixes(prefixes []string) []string {
	var out []string
	for i, p := range prefixes {
		covered := false
		for j, q := range prefixes {
			if strings.HasPrefix(p, q) && (len(q) < len(p) || j < i) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, p)
		}
	}
	return out
}

// Space reports the FTS side index's footprint. Like store.Space it is a
// no-write probe, and it reports page_count rather than the stat size: in WAL
// mode a mass delete frees pages into the -wal sidecar, and the main file only
// shrinks once that sidecar is checkpointed back — which is what Compact does.
func (m *Memory) Space(ctx context.Context) (SpaceReport, error) {
	rep := SpaceReport{Path: m.ftsPath}
	if err := m.ready(ctx); err != nil {
		return rep, err
	}
	if fi, err := os.Stat(m.ftsPath); err == nil {
		rep.SizeBytes = fi.Size()
	}
	if fi, err := os.Stat(m.ftsPath + "-wal"); err == nil {
		rep.WALBytes = fi.Size()
	}
	var pageSize, pageCount, freelist int64
	if err := m.fts.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return rep, fmt.Errorf("memory: page_size: %w", err)
	}
	if err := m.fts.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pageCount); err != nil {
		return rep, fmt.Errorf("memory: page_count: %w", err)
	}
	if err := m.fts.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelist); err != nil {
		return rep, fmt.Errorf("memory: freelist_count: %w", err)
	}
	rep.PageSize = pageSize
	rep.FreeBytes = freelist * pageSize
	rep.SizeBytes = pageCount * pageSize
	if rep.SizeBytes < rep.FreeBytes {
		rep.SizeBytes = rep.FreeBytes
	}
	rep.LiveBytes = rep.SizeBytes - rep.FreeBytes
	return rep, nil
}
