package store

// The relations of the SQLite store. The edges are kept in one packed blob per
// prefix of their sources, which for code is the file that states them, so an
// edit rewrites one row. Who points at a symbol is a list of those prefixes,
// built in bulk (rel_rev) and never rewritten by an edit: a new pair goes to
// rel_new until the next fold. A list can name a file that no longer points
// there, never the other way round, as reading the file's edges settles it.

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
)

// relationsDDL is the tables of migrations 25 and 26.
const relationsDDL = `
CREATE TABLE IF NOT EXISTS rel_file (
	id    INTEGER PRIMARY KEY, -- str.id of the prefix, or of the Go file
	pj    INTEGER NOT NULL,
	n     INTEGER NOT NULL DEFAULT 0, -- the edges of the blob
	hash  TEXT,                       -- the content the Go uses were read under
	edges BLOB
);
CREATE TABLE IF NOT EXISTS rel_rev (dst INTEGER PRIMARY KEY, files BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS rel_new (dst INTEGER NOT NULL, file INTEGER NOT NULL, PRIMARY KEY (dst, file)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS use_base (pj INTEGER NOT NULL, name TEXT NOT NULL, data BLOB NOT NULL, PRIMARY KEY (pj, name)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS use_new (file INTEGER PRIMARY KEY, pj INTEGER NOT NULL, data BLOB NOT NULL);
`

// queryFunc reads: the store's prepared reads, or a transaction's.
type queryFunc func(ctx context.Context, query string, args ...any) (*sql.Rows, error)

// eachRow calls visit for every row query selects.
func eachRow(ctx context.Context, q queryFunc, visit func(*sql.Rows) error, query string, args ...any) error {
	rows, err := q(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := visit(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readIDs(ctx context.Context, q queryFunc, query string, args ...any) ([]int64, error) {
	var out []int64
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var id int64
		err := rows.Scan(&id)
		out = append(out, id)
		return err
	}, query, args...)
	return out, err
}

// idList is ids as the argument of json_each.
func idList(ids []int64) string {
	b, _ := json.Marshal(ids) // a slice of numbers always encodes
	return string(b)
}

// symRef is a symbol and its prefix, the key of the blob its edges are in.
type symRef struct{ id, pre int64 }

// symRefSQL reads the symRef of a name; its arguments are symArgs.
const symRefSQL = `SELECT s.id, s.pre FROM graph_project g JOIN str p ON p.pj = g.id JOIN sym s ON s.pre = p.id
	WHERE g.project_id = ? AND p.text = ? AND s.local = ?`

// symRefsSQL reads the symRefs of a JSON array of names (symsOfSQL).
var symRefsSQL = strings.Replace(symsOfSQL, "SELECT s.id", "SELECT s.id, s.pre", 1)

// fileSymsSQL reads the symRefs of the elements of one file.
const fileSymsSQL = `SELECT s.id, s.pre FROM elem e JOIN sym s ON s.id = e.id WHERE e.file = ` + fileByPathSQL

func readRefs(ctx context.Context, q queryFunc, query string, args ...any) ([]symRef, error) {
	var out []symRef
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var r symRef
		err := rows.Scan(&r.id, &r.pre)
		out = append(out, r)
		return err
	}, query, args...)
	return out, err
}

const (
	revSQL   = `SELECT files FROM rel_rev WHERE dst = ?`
	revNew   = `SELECT file FROM rel_new WHERE dst = ?`
	blobsSQL = `SELECT f.id, f.edges FROM json_each(?) j CROSS JOIN rel_file f ON f.id = j.value WHERE f.edges IS NOT NULL`
	namesSQL = `SELECT s.id, p.text || s.local FROM json_each(?) j CROSS JOIN sym s ON s.id = j.value CROSS JOIN str p ON p.id = s.pre`
)

// filesPointingAt is the prefixes whose edges may target dst.
func filesPointingAt(ctx context.Context, q queryFunc, dst int64) ([]int64, error) {
	var out []int64
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var packed sql.RawBytes
		if err := rows.Scan(&packed); err != nil {
			return err
		}
		ids, err := decodeIDs(packed)
		out = ids
		return err
	}, revSQL, dst)
	if err != nil {
		return nil, err
	}
	added, err := readIDs(ctx, q, revNew, dst)
	if err != nil || len(added) == 0 {
		return out, err
	}
	out = append(out, added...)
	slices.Sort(out)
	return slices.Compact(out), nil
}

// ---- writes ----

// fileEdges is the edges of one prefix as a transaction changes them.
type fileEdges struct {
	stored []byte
	edges  map[edgeKey]packedEdge
	had    map[int64]bool // the targets the stored blob has
}

func (f *fileEdges) put(e packedEdge) { f.edges[e.key()] = e }

// drop removes the edges gone accepts and returns how many went.
func (f *fileEdges) drop(gone func(packedEdge) bool) int {
	n := len(f.edges)
	maps.DeleteFunc(f.edges, func(_ edgeKey, e packedEdge) bool { return gone(e) })
	return n - len(f.edges)
}

func (f *fileEdges) sorted() []packedEdge {
	return slices.SortedFunc(maps.Values(f.edges), compareEdges)
}

// fileEdges loads the edges of one prefix once per transaction.
func (w *graphWriter) fileEdges(ctx context.Context, pre int64) (*fileEdges, error) {
	if f := w.files[pre]; f != nil {
		return f, nil
	}
	f := &fileEdges{edges: map[edgeKey]packedEdge{}, had: map[int64]bool{}}
	row, err := w.queryRow(ctx, `SELECT edges FROM rel_file WHERE id = ?`, pre)
	if err != nil {
		return nil, err
	}
	if err := row.Scan(&f.stored); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	edges, err := decodeEdges(f.stored)
	if err != nil {
		return nil, err
	}
	for _, e := range edges {
		f.put(e)
		f.had[e.dst] = true
	}
	w.files[pre] = f
	return f, nil
}

// preOf is the prefix of a symbol.
func (w *graphWriter) preOf(ctx context.Context, sym int64) (int64, error) {
	if pre, ok := w.pres[sym]; ok {
		return pre, nil
	}
	var pre int64
	row, err := w.queryRow(ctx, `SELECT pre FROM sym WHERE id = ?`, sym)
	if err != nil {
		return 0, err
	}
	err = row.Scan(&pre)
	w.pres[sym] = pre
	return pre, err
}

// flush writes the prefixes the transaction changed, and notes the pairs the
// built lists do not hold.
func (w *graphWriter) flush(ctx context.Context) error {
	for _, pre := range slices.Sorted(maps.Keys(w.files)) {
		f := w.files[pre]
		edges := f.sorted()
		blob := encodeEdges(edges)
		if bytes.Equal(blob, f.stored) {
			continue
		}
		var err error
		if len(edges) == 0 {
			if _, err = w.ExecContext(ctx, `UPDATE rel_file SET n = 0, edges = NULL WHERE id = ?`, pre); err == nil {
				_, err = w.ExecContext(ctx, `DELETE FROM rel_file WHERE id = ? AND hash IS NULL`, pre)
			}
		} else {
			_, err = w.ExecContext(ctx, `INSERT INTO rel_file (id, pj, n, edges) VALUES (?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET n = excluded.n, edges = excluded.edges`, pre, w.pj, len(edges), blob)
		}
		if err != nil {
			return err
		}
		f.stored = blob
		for _, e := range edges {
			if f.had[e.dst] {
				continue
			}
			f.had[e.dst] = true
			if err := w.notePair(ctx, e.dst, pre); err != nil {
				return err
			}
		}
	}
	return nil
}

// notePair records that the edges of prefix pre target dst.
func (w *graphWriter) notePair(ctx context.Context, dst, pre int64) error {
	var packed []byte
	row, err := w.queryRow(ctx, revSQL, dst)
	if err != nil {
		return err
	}
	if err := row.Scan(&packed); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	built, err := decodeIDs(packed)
	if err != nil {
		return err
	}
	if _, ok := slices.BinarySearch(built, pre); ok {
		return nil
	}
	res, err := w.ExecContext(ctx, `INSERT OR IGNORE INTO rel_new (dst, file) VALUES (?, ?)`, dst, pre)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	w.noted += int(n)
	return err
}

// ---- folding ----

const (
	// foldPairs is the number of new pairs at which a write folds them: the
	// first index of a repository writes every pair as new.
	foldPairs = 100_000
	// foldUseBytes is the size of the uses read since the last fold at which
	// they are folded: a query of a name reads all of them.
	foldUseBytes = 512 << 10
)

// foldRelations moves the new pairs into the built lists.
func foldRelations(ctx context.Context, w *graphWriter) error {
	var dsts []int64
	added := map[int64][]int64{}
	err := eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var dst, file int64
		err := rows.Scan(&dst, &file)
		if len(dsts) == 0 || dsts[len(dsts)-1] != dst {
			dsts = append(dsts, dst)
		}
		added[dst] = append(added[dst], file)
		return err
	}, `SELECT dst, file FROM rel_new ORDER BY dst, file`)
	if err != nil || len(dsts) == 0 {
		return err
	}
	for _, dst := range dsts {
		var packed []byte
		row, err := w.queryRow(ctx, revSQL, dst)
		if err != nil {
			return err
		}
		if err := row.Scan(&packed); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		built, err := decodeIDs(packed)
		if err != nil {
			return err
		}
		all := append(built, added[dst]...)
		slices.Sort(all)
		if _, err := w.ExecContext(ctx, `INSERT OR REPLACE INTO rel_rev (dst, files) VALUES (?, ?)`, dst, encodeIDs(slices.Compact(all))); err != nil {
			return err
		}
	}
	_, err = w.ExecContext(ctx, `DELETE FROM rel_new`)
	return err
}

// fold folds the overlays of every project whose size calls for it; all of
// them when always.
func (s *Store) fold(ctx context.Context, always bool) error {
	if err := requireWritable(s.mode); err != nil {
		return err
	}
	var pairs, size int64
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM (SELECT 1 FROM rel_new LIMIT ?)),
		(SELECT COALESCE(SUM(length(data)) + COUNT(*), 0) FROM use_new)`, foldPairs).Scan(&pairs, &size); err != nil {
		return err
	}
	edges, uses := pairs >= foldPairs || always && pairs > 0, size >= foldUseBytes || always && size > 0
	if !edges && !uses {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w := newWriter(tx)
	if edges {
		if err := foldRelations(ctx, w); err != nil {
			return err
		}
	}
	if uses {
		if err := foldUses(ctx, w); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.noted.Store(0)
	s.used.Store(0)
	return nil
}

// foldAll folds every overlay.
func (s *Store) foldAll(ctx context.Context) error { return s.fold(ctx, true) }

// commit flushes and commits w, then folds when what this handle has written
// since the last fold has piled up. A sweep looks at the store itself.
func (s *Store) commit(ctx context.Context, w *graphWriter) error {
	if err := w.flush(ctx); err != nil {
		return err
	}
	if err := w.tx.Commit(); err != nil {
		return err
	}
	pairs, used := s.noted.Add(int64(w.noted)), s.used.Add(int64(w.used))
	if pairs >= foldPairs || used >= foldUseBytes {
		return s.fold(ctx, false)
	}
	return nil
}

// ---- reads ----

// relationNames are the relation types and the shared edge attributes by id.
type relationNames struct {
	types map[int64]string
	attrs map[int64]edgeAttr
}

func readRelationNames(ctx context.Context, q queryFunc) (relationNames, error) {
	d := relationNames{map[int64]string{}, map[int64]edgeAttr{}}
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var id int64
		var s string
		err := rows.Scan(&id, &s)
		d.types[id] = s
		return err
	}, `SELECT id, rel_type FROM edge_rel`)
	if err != nil {
		return d, err
	}
	return d, eachRow(ctx, q, func(rows *sql.Rows) error {
		var id int64
		var a edgeAttr
		err := rows.Scan(&id, &a.confidence, &a.metadata)
		d.attrs[id] = a
		return err
	}, `SELECT id, confidence, metadata FROM edge_attr`)
}

// relationships are the edges with their names.
func relationships(ctx context.Context, q queryFunc, edges []packedEdge) ([]Relationship, error) {
	if len(edges) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, 2*len(edges))
	for _, e := range edges {
		ids = append(ids, e.src, e.dst)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	names := make(map[int64]string, len(ids))
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var id int64
		var name string
		err := rows.Scan(&id, &name)
		names[id] = name
		return err
	}, namesSQL, idList(ids))
	if err != nil {
		return nil, err
	}
	d, err := readRelationNames(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Relationship, len(edges))
	for i, e := range edges {
		a := d.attrs[e.attr]
		out[i] = Relationship{Source: names[e.src], Target: names[e.dst], RelType: d.types[e.rel], Confidence: a.confidence,
			Metadata: decodeJSONObject(unpackLines(a.metadata, e.lines))}
	}
	return out, nil
}

// decodedEdges keeps the decoded blobs a walk reads again and again. A blob is
// taken for decoded only when its bytes are the same.
type decodedEdges struct {
	sync.Mutex
	files map[int64]decodedFile
	held  int
}

type decodedFile struct {
	blob  []byte
	edges []packedEdge
}

// decodedEdgesHeld bounds the cache, at some 40 bytes an edge.
const decodedEdgesHeld = 400_000

func (c *decodedEdges) decode(pre int64, blob []byte) ([]packedEdge, error) {
	c.Lock()
	defer c.Unlock()
	if f, ok := c.files[pre]; ok && bytes.Equal(f.blob, blob) {
		return f.edges, nil
	}
	own := bytes.Clone(blob)
	edges, err := decodeEdges(own)
	if err != nil {
		return nil, err
	}
	if c.files == nil || c.held+len(edges) > decodedEdgesHeld {
		c.files, c.held = map[int64]decodedFile{}, 0
	}
	c.held += len(edges) - len(c.files[pre].edges)
	c.files[pre] = decodedFile{own, edges}
	return edges, nil
}

// edgesOf is the edges keep accepts among those of the prefixes.
func (s *Store) edgesOf(ctx context.Context, files []int64, keep func(packedEdge) bool) ([]packedEdge, error) {
	if len(files) == 0 {
		return nil, nil
	}
	var out []packedEdge
	err := eachRow(ctx, s.read, func(rows *sql.Rows) error {
		var pre int64
		var blob sql.RawBytes
		if err := rows.Scan(&pre, &blob); err != nil {
			return err
		}
		edges, err := s.decoded.decode(pre, blob)
		for _, e := range edges {
			if keep(e) {
				out = append(out, e)
			}
		}
		return err
	}, blobsSQL, idList(files))
	return out, err
}

// ends reads the edges of one symbol: those into it when incoming, else those
// it sources. They come by the name at their other end: ids follow the order of
// writing, which an incremental index does not repeat.
func (s *Store) ends(ctx context.Context, name string, incoming bool) ([]Relationship, error) {
	refs, err := readRefs(ctx, s.read, symRefSQL, symArgs(s.project, name)...)
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	sym, files := refs[0], []int64{refs[0].pre}
	keep := func(e packedEdge) bool { return e.src == sym.id }
	if incoming {
		keep = func(e packedEdge) bool { return e.dst == sym.id }
		if files, err = filesPointingAt(ctx, s.read, sym.id); err != nil {
			return nil, err
		}
	}
	edges, err := s.edgesOf(ctx, files, keep)
	if err != nil {
		return nil, err
	}
	out, err := relationships(ctx, s.read, edges)
	slices.SortFunc(out, func(a, b Relationship) int {
		return cmp.Or(strings.Compare(a.Source, b.Source), strings.Compare(a.Target, b.Target), strings.Compare(a.RelType, b.RelType))
	})
	return out, err
}

// Outgoing returns relationships sourced at `source`.
func (s *Store) Outgoing(ctx context.Context, source string) ([]Relationship, error) {
	return s.ends(ctx, source, false)
}

// Incoming returns relationships targeting `target`.
func (s *Store) Incoming(ctx context.Context, target string) ([]Relationship, error) {
	return s.ends(ctx, target, true)
}

// eachBlob calls visit with the edges of every prefix, of the project whose id
// selects, or of all.
func eachBlob(ctx context.Context, q queryFunc, visit func(pre int64, edges []packedEdge) bool, where string, args ...any) error {
	stop := errors.New("enough")
	err := eachRow(ctx, q, func(rows *sql.Rows) error {
		var pre int64
		var blob sql.RawBytes
		if err := rows.Scan(&pre, &blob); err != nil {
			return err
		}
		edges, err := decodeEdges(bytes.Clone(blob))
		if err == nil && !visit(pre, edges) {
			err = stop
		}
		return err
	}, `SELECT id, edges FROM rel_file WHERE edges IS NOT NULL`+where+` ORDER BY id`, args...)
	if errors.Is(err, stop) {
		return nil
	}
	return err
}

// allEdges is the edges of the project that keep accepts.
func (s *Store) allEdges(ctx context.Context, keep func(packedEdge) bool) ([]packedEdge, error) {
	var out []packedEdge
	err := eachBlob(ctx, s.db.QueryContext, func(_ int64, edges []packedEdge) bool {
		for _, e := range edges {
			if keep(e) {
				out = append(out, e)
			}
		}
		return true
	}, ` AND pj = `+projectSQL, s.project)
	return out, err
}

// RelationshipsAll returns up to limit relationships, by source then target.
func (s *Store) RelationshipsAll(ctx context.Context, limit int) ([]Relationship, error) {
	if limit <= 0 {
		limit = 1000
	}
	edges, err := s.allEdges(ctx, func(packedEdge) bool { return true })
	if err != nil {
		return nil, err
	}
	slices.SortFunc(edges, compareEdges)
	return relationships(ctx, s.db.QueryContext, edges[:min(limit, len(edges))])
}

// RelationshipCount returns the total number of indexed relationships.
func (s *Store) RelationshipCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(n), 0) FROM rel_file WHERE pj = `+projectSQL, s.project).Scan(&n)
	return n, err
}

// relationshipsOfType is every edge of one relation type of the project.
func (s *Store) relationshipsOfType(ctx context.Context, relType string) ([]Relationship, error) {
	ids, err := readIDs(ctx, s.db.QueryContext, `SELECT id FROM edge_rel WHERE rel_type = ?`, relType)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	edges, err := s.allEdges(ctx, func(e packedEdge) bool { return e.rel == ids[0] })
	if err != nil {
		return nil, err
	}
	return relationships(ctx, s.db.QueryContext, edges)
}

// SampleRelationships reads up to limit edges of any project through db, a
// handle on a SQLite store that is not a Store (the doctor's probes).
func SampleRelationships(ctx context.Context, db *sql.DB, limit int) ([]Relationship, error) {
	var out []packedEdge
	err := eachBlob(ctx, db.QueryContext, func(_ int64, edges []packedEdge) bool {
		out = append(out, edges[:min(len(edges), limit-len(out))]...)
		return len(out) < limit
	}, "")
	if err != nil {
		return nil, err
	}
	return relationships(ctx, db.QueryContext, out)
}
