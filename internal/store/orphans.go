package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
)

// An edge is an orphan when an endpoint is neither an element nor a file.

// filePathSQL is true when the symbol s of the prefix p is the path of a file
// of the project, its argument.
const filePathSQL = `s.local = '' AND EXISTS (SELECT 1 FROM code_files f WHERE f.project_id = ? AND f.path = p.text)`

// liveEndsSQL reads the symbols an edge of the project may end at.
const liveEndsSQL = `SELECT id FROM elem
	UNION ALL SELECT s.id FROM sym s JOIN str p ON p.id = s.pre WHERE ` + filePathSQL

// deadNamesSQL reads, among the names of a JSON array, those an edge must not
// end at. Its arguments are the array, the project and the project.
var deadNamesSQL = symRefsSQL + ` AND NOT EXISTS (SELECT 1 FROM elem x WHERE x.id = s.id) AND NOT (` + filePathSQL + `)`

// sweepType tells which edges a sweep looks at.
func sweepType(ctx context.Context, tx *sql.Tx, relTypes []string) (func(int64) bool, error) {
	if len(relTypes) == 0 {
		return func(int64) bool { return true }, nil
	}
	ids, err := relationIDs(ctx, tx, relTypes)
	return func(rel int64) bool { return ids[rel] }, err
}

// DeleteOrphanRelationships removes every orphan edge of the project. relTypes
// limits the sweep to those edge types; none sweeps every type (gc). It also
// folds the lists the writes left behind. The watermark bumps only when
// something actually went.
func (s *Store) DeleteOrphanRelationships(ctx context.Context, relTypes ...string) (int, error) {
	n, err := s.sweepEdges(ctx, relTypes)
	if err != nil {
		return 0, err
	}
	return n, s.fold(ctx, true)
}

// sweptKey holds, in KV, the watermark the last whole sweep read. Every write
// moves the watermark, so a store still at it has nothing new to sweep.
const sweptNamespace, sweptKey = "store", "swept_seq"

func (s *Store) sweepEdges(ctx context.Context, relTypes []string) (int, error) {
	if err := requireWritable(s.mode); err != nil {
		return 0, err
	}
	// Read before the sweep's snapshot: a write in between sweeps again.
	seq, _, err := s.Watermark(ctx)
	if err != nil {
		return 0, err
	}
	at := strconv.FormatInt(seq, 10)
	if swept, _, err := s.KVGet(ctx, sweptNamespace, sweptKey); err != nil || swept == at {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return 0, err
	}
	swept, err := sweepType(ctx, tx, relTypes)
	if err != nil {
		return 0, err
	}
	ids, err := readIDs(ctx, tx.QueryContext, liveEndsSQL, s.project)
	if err != nil {
		return 0, err
	}
	live := make(map[int64]bool, len(ids))
	for _, id := range ids {
		live[id] = true
	}
	files, err := readIDs(ctx, tx.QueryContext, `SELECT id FROM rel_file WHERE pj = ? AND edges IS NOT NULL`, w.pj)
	if err != nil {
		return 0, err
	}
	mine := make(map[int64]bool, len(files))
	for _, pre := range files {
		mine[pre] = true
	}
	// One read of the blobs tells both which names the edges that stay use and
	// which files of the project hold an orphan; only those are written.
	orphan := func(e packedEdge) bool { return swept(e.rel) && !(live[e.src] && live[e.dst]) }
	used := map[int64]bool{}
	var dirty []int64
	if err := eachBlob(ctx, tx.QueryContext, func(pre int64, edges []packedEdge) bool {
		for _, e := range edges {
			if mine[pre] && orphan(e) {
				if len(dirty) == 0 || dirty[len(dirty)-1] != pre {
					dirty = append(dirty, pre)
				}
				continue
			}
			used[e.src], used[e.dst] = true, true
		}
		return true
	}, ""); err != nil {
		return 0, err
	}
	n := 0
	for _, pre := range dirty {
		f, err := w.fileEdges(ctx, pre)
		if err != nil {
			return 0, err
		}
		n += f.drop(orphan)
		if err := w.flush(ctx); err != nil {
			return 0, err
		}
		delete(w.files, pre) // one file at a time stays in memory
	}
	if err := sweepNames(ctx, w, used); err != nil {
		return 0, err
	}
	if len(relTypes) == 0 {
		if err := s.kvPut(ctx, tx, sweptNamespace, sweptKey, at); err != nil {
			return 0, err
		}
	}
	return n, s.commitSweep(ctx, w, n)
}

// DeleteOrphanRelationshipsAmong is DeleteOrphanRelationships for the edges
// that touch names: what an incremental index run wrote or removed. It reads the
// blobs of the orphan names and of the files that point at them, so the cost
// follows len(names), not the size of the store.
func (s *Store) DeleteOrphanRelationshipsAmong(ctx context.Context, names []string, relTypes ...string) (int, error) {
	if len(names) == 0 {
		return 0, nil
	}
	if err := requireWritable(s.mode); err != nil {
		return 0, err
	}
	list, err := json.Marshal(names)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return 0, err
	}
	dead, err := readRefs(ctx, tx.QueryContext, deadNamesSQL, string(list), s.project, s.project)
	if err != nil {
		return 0, err
	}
	n := 0
	if len(dead) > 0 {
		swept, err := sweepType(ctx, tx, relTypes)
		if err != nil {
			return 0, err
		}
		gone := refSet(dead)
		var files []int64
		for _, d := range dead {
			into, err := filesPointingAt(ctx, tx.QueryContext, d.id)
			if err != nil {
				return 0, err
			}
			files = append(append(files, d.pre), into...)
		}
		slices.Sort(files)
		for _, pre := range slices.Compact(files) {
			f, err := w.fileEdges(ctx, pre)
			if err != nil {
				return 0, err
			}
			n += f.drop(func(e packedEdge) bool { return swept(e.rel) && (gone[e.src] || gone[e.dst]) })
		}
	}
	if err := s.commitSweep(ctx, w, n); err != nil {
		return 0, err
	}
	return n, s.fold(ctx, false)
}

// commitSweep commits a sweep that removed n edges.
func (s *Store) commitSweep(ctx context.Context, w *graphWriter, n int) error {
	if err := s.commit(ctx, w); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// sweepNames drops the symbols and prefixes nothing names any more. A symbol
// keeps its id while an element or an edge (used, by the edges) uses it, so a
// file indexed again keeps its ids.
func sweepNames(ctx context.Context, w *graphWriter, used map[int64]bool) error {
	ids, err := readIDs(ctx, w.tx.QueryContext, `SELECT id FROM elem UNION ALL SELECT parent FROM elem WHERE parent IS NOT NULL`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		used[id] = true
	}
	all, err := readIDs(ctx, w.tx.QueryContext, `SELECT id FROM sym`)
	if err != nil {
		return err
	}
	gone := idList(slices.DeleteFunc(all, func(id int64) bool { return used[id] }))
	for _, statement := range []string{
		`DELETE FROM sym WHERE id IN (SELECT value FROM json_each(?))`,
		`DELETE FROM rel_rev WHERE dst IN (SELECT value FROM json_each(?))`,
	} {
		if _, err := w.ExecContext(ctx, statement, gone); err != nil {
			return err
		}
	}
	_, err = w.ExecContext(ctx, `DELETE FROM str WHERE id NOT IN (SELECT pre FROM sym) AND id NOT IN (SELECT file FROM elem)
		AND id NOT IN (SELECT id FROM rel_file) AND id NOT IN (SELECT file FROM use_new)`)
	return err
}
