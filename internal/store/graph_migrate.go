package store

// Migration 25 replaces the element and edge tables with the compact graph.
// What `leankg index` writes is dropped and extracted again by the next run;
// every other row (documents, requirements, git history, conversations,
// ontology, meaning nodes, notes, federation pushes) is converted.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/leankghome"
)

// derivedSQL picks the elements of e that an index run writes again: those of
// an indexed code file and the Go packages. A document's file record carries
// "doc:" (index.DocContentKey) and a federated element names its source: an
// index run brings neither back.
const derivedSQL = `(e.element_type = 'package' OR EXISTS (SELECT 1 FROM code_files c
		WHERE c.project_id = e.project_id AND c.path = e.file_path AND c.content_hash NOT LIKE 'doc:%'))
	AND COALESCE(e.metadata, '') NOT LIKE '%"federation_source"%'`

func applyCompactGraph(ctx context.Context, q migrationConn) error {
	tx, ok := q.(*sql.Tx)
	if !ok {
		return errors.New("store: the compact graph needs a transaction")
	}
	var tables int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN ('code_elements', 'relationships', 'code_files', 'kv', 'go_uses')`).Scan(&tables); err != nil {
		return err
	}
	old := tables == 5 // fewer is a partial (synthetic upgrade-test) schema: nothing to carry over
	exec := func(statements ...string) error {
		for _, s := range statements {
			if _, err := tx.ExecContext(ctx, s); err != nil {
				return err
			}
		}
		return nil
	}
	drop := `DROP TABLE IF EXISTS code_elements; DROP TABLE IF EXISTS relationships`
	if old {
		drop = `ALTER TABLE code_elements RENAME TO old_elements; ALTER TABLE relationships RENAME TO old_relationships`
	}
	if err := exec(drop, `DROP TABLE IF EXISTS elements_fts`, graphDDL, relationsDDL); err != nil {
		return err
	}
	if !old {
		return nil
	}
	if err := convertKept(ctx, tx); err != nil {
		return err
	}
	// The next run must extract every code file, and until it has, an answer
	// must say so.
	return exec(
		`INSERT OR REPLACE INTO kv (project_id, key, value)
			SELECT DISTINCT project_id, 'index' || char(31) || 'incomplete', 'rebuild' FROM code_files WHERE content_hash NOT LIKE 'doc:%'`,
		`DELETE FROM code_files WHERE content_hash NOT LIKE 'doc:%'`,
		`DELETE FROM kv WHERE key LIKE 'go-%' OR key IN ('index' || char(31) || 'extractor_version', 'index' || char(31) || 'head')`,
		`DELETE FROM go_uses`,
		`DROP TABLE old_elements`, `DROP TABLE old_relationships`, `DROP TABLE dropped`)
}

// convertKept writes the rows an index run does not produce into the compact
// graph. An edge goes when its source is derived.
func convertKept(ctx context.Context, tx *sql.Tx) error {
	for _, s := range []string{
		`CREATE TEMP TABLE dropped (project_id TEXT, name TEXT, PRIMARY KEY (project_id, name)) WITHOUT ROWID`,
		`INSERT OR IGNORE INTO dropped SELECT project_id, qualified_name FROM old_elements e WHERE ` + derivedSQL,
		`INSERT OR IGNORE INTO dropped SELECT project_id, path FROM code_files WHERE content_hash NOT LIKE 'doc:%'`,
	} {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	els := map[string][]Element{}
	rows, err := tx.QueryContext(ctx, `SELECT project_id, qualified_name, element_type, name, file_path, line_start, line_end,
		language, COALESCE(parent_qualified, ''), content, COALESCE(metadata, '{}') FROM old_elements e WHERE NOT (`+derivedSQL+`) ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Element
		var project, meta string
		if err := rows.Scan(&project, &e.QualifiedName, &e.ElementType, &e.Name, &e.FilePath, &e.LineStart, &e.LineEnd,
			&e.Language, &e.ParentQualified, &e.Content, &meta); err != nil {
			return err
		}
		e.Metadata = decodeJSONObject(meta)
		els[project] = append(els[project], e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rels := map[string][]Relationship{}
	rows, err = tx.QueryContext(ctx, `SELECT project_id, source_qualified, target_qualified, rel_type, confidence, metadata
		FROM old_relationships r WHERE NOT EXISTS (SELECT 1 FROM dropped d WHERE d.project_id = r.project_id AND d.name = r.source_qualified)
		ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r Relationship
		var project, meta string
		if err := rows.Scan(&project, &r.Source, &r.Target, &r.RelType, &r.Confidence, &meta); err != nil {
			return err
		}
		r.Metadata = decodeJSONObject(meta)
		rels[project] = append(rels[project], r)
		if _, ok := els[project]; !ok {
			els[project] = nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for project, kept := range els {
		w, err := newGraphWriter(ctx, tx, project)
		if err != nil {
			return err
		}
		if err := w.elements(ctx, kept); err != nil {
			return err
		}
		for _, r := range rels[project] {
			if err := w.edge(ctx, r); err != nil {
				return err
			}
		}
		if err := w.flush(ctx); err != nil {
			return err
		}
	}
	return nil
}

// reclaimDue, in the database header's user_version, says the tables an upgrade
// dropped are still to be given back. It is set with the conversion and cleared
// once that is done, so a run cut in between leaves it to a later open.
const reclaimDue = 1

// rewriteDue is reclaimDue for an upgrade that shrinks rows where they are:
// the file is rewritten whatever the share of free pages.
const rewriteDue = 2

// reclaimFailed, added to a due value, says VACUUM failed (on a full disk):
// opens leave it, and the next index run tries again (ReclaimDeferred).
const reclaimFailed = 4

// reclaimUpgrade gives the pages of the dropped tables back after an upgrade,
// or before the store is indexed again: little is live then, so VACUUM costs
// little. A store another process is using is left for a later start.
func (s *Store) reclaimUpgrade(ctx context.Context) error {
	due, err := s.reclaimState(ctx)
	if err != nil || due&reclaimFailed != 0 {
		return err
	}
	return s.reclaim(ctx, due)
}

// ReclaimDeferred is the clean-up of an upgrade that failed at an open. An
// index run calls it at its end.
func (s *Store) ReclaimDeferred(ctx context.Context) error {
	due, err := s.reclaimState(ctx)
	if err != nil || due&reclaimFailed == 0 {
		return err
	}
	return s.reclaim(ctx, due&^reclaimFailed)
}

func (s *Store) reclaimState(ctx context.Context) (due int, err error) {
	err = s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&due)
	return due, err
}

func (s *Store) reclaim(ctx context.Context, due int) error {
	rebuilding, err := IndexRebuilding(ctx, s)
	if err != nil || !rebuilding && due == 0 {
		if isNoSuchTable(err) { // a partial (synthetic upgrade-test) schema
			return nil
		}
		return err
	}
	var free, pages int
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free); err != nil {
		return err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		return err
	}
	if due == rewriteDue || free*4 >= pages {
		err = reclaimVacuum(ctx, s)
		if err != nil && !leankghome.IsBusy(err) && ctx.Err() == nil {
			log.Printf("store: reclaim the upgraded store: %v; the next index run tries again", err)
			// A full disk can refuse this write too: the next open tries then.
			_, _ = s.db.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, max(due, reclaimDue)|reclaimFailed))
			return nil
		}
	}
	if err == nil && due != 0 {
		_, err = s.db.ExecContext(ctx, `PRAGMA user_version = 0`)
	}
	if err != nil && !leankghome.IsBusy(err) {
		return fmt.Errorf("store: reclaim the upgraded store: %w", err)
	}
	return nil
}

// reclaimVacuum is a variable so a test can fail it.
var reclaimVacuum = func(ctx context.Context, s *Store) error { return vacuumSQLite(ctx, s.db) }

// relationsVersion is the migration that packs the relations and the Go uses.
const relationsVersion = 26

// applyRelationsPerFile moves the edge rows and the Go use rows of a store into
// the packed tables (relations.go). A store migrated from before the compact
// graph has no edge table: migration 25 wrote its kept edges packed.
func applyRelationsPerFile(ctx context.Context, q migrationConn) error {
	tx, ok := q.(*sql.Tx)
	if !ok {
		return errors.New("store: packing the relations needs a transaction")
	}
	if _, err := tx.ExecContext(ctx, relationsDDL); err != nil {
		return err
	}
	var edges, uses, names int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE name = 'edge'), COUNT(*) FILTER (WHERE name = 'go_uses'),
		COUNT(*) FILTER (WHERE name = 'str') FROM sqlite_master WHERE type = 'table'`).Scan(&edges, &uses, &names); err != nil {
		return err
	}
	if names == 0 { // a partial (synthetic upgrade-test) schema
		return nil
	}
	w := newWriter(tx)
	if edges > 0 {
		if err := packEdgeRows(ctx, w); err != nil {
			return err
		}
	}
	if uses > 0 {
		if err := packUseRows(ctx, w); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, reclaimDue))
	return err
}

func packEdgeRows(ctx context.Context, w *graphWriter) error {
	if _, err := w.tx.ExecContext(ctx, `DROP VIEW IF EXISTS relationships`); err != nil {
		return err
	}
	var pre, pj int64
	var list []packedEdge
	write := func() error {
		if len(list) == 0 {
			return nil
		}
		slices.SortFunc(list, compareEdges)
		if _, err := w.ExecContext(ctx, `INSERT INTO rel_file (id, pj, n, edges) VALUES (?,?,?,?)`, pre, pj, len(list), encodeEdges(list)); err != nil {
			return err
		}
		targets := map[int64]bool{}
		for _, e := range list {
			if !targets[e.dst] {
				targets[e.dst] = true
				if _, err := w.ExecContext(ctx, `INSERT OR IGNORE INTO rel_new (dst, file) VALUES (?,?)`, e.dst, pre); err != nil {
					return err
				}
			}
		}
		list = list[:0]
		return nil
	}
	err := eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var e packedEdge
		var of, project int64
		if err := rows.Scan(&of, &project, &e.src, &e.dst, &e.rel, &e.attr, &e.lines); err != nil {
			return err
		}
		if of != pre {
			if err := write(); err != nil {
				return err
			}
			pre, pj = of, project
		}
		list = append(list, e)
		return nil
	}, `SELECT s.pre, e.pj, e.src, e.dst, e.rel, e.attr, e.lines FROM edge e JOIN sym s ON s.id = e.src ORDER BY s.pre`)
	if err != nil {
		return err
	}
	if err := write(); err != nil {
		return err
	}
	if err := foldRelations(ctx, w); err != nil {
		return err
	}
	_, err = w.tx.ExecContext(ctx, `DROP TABLE edge`)
	return err
}

// packUseRows rewrites go_uses, whose files are numbers of their paths: the row
// of the empty name holds a file's content hash and path.
func packUseRows(ctx context.Context, w *graphWriter) error {
	type owner struct {
		project string
		file    int64
	}
	files := map[owner]int64{} // the old number -> str.id of the path
	writers := map[string]*graphWriter{}
	var marks []struct {
		owner
		hash, path string
	}
	err := eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var o owner
		var mark []byte
		if err := rows.Scan(&o.project, &o.file, &mark); err != nil {
			return err
		}
		hash, rest, _ := strings.Cut(string(mark), "\n")
		path, _, _ := strings.Cut(rest, "\n")
		marks = append(marks, struct {
			owner
			hash, path string
		}{o, hash, path})
		return nil
	}, `SELECT project_id, file, data FROM go_uses WHERE name = ''`)
	if err != nil {
		return err
	}
	for _, m := range marks {
		of := writers[m.project]
		if of == nil {
			if of, err = newGraphWriter(ctx, w.tx, m.project); err != nil {
				return err
			}
			writers[m.project] = of
		}
		file, err := of.str(ctx, m.path)
		if err != nil {
			return err
		}
		files[m.owner] = file
		if _, err := w.ExecContext(ctx, `INSERT INTO rel_file (id, pj, hash) VALUES (?,?,?)
			ON CONFLICT(id) DO UPDATE SET hash = excluded.hash`, file, of.pj, m.hash); err != nil {
			return err
		}
	}
	byName := map[int64]map[string][]byte{}
	projects := map[int64]int64{}
	err = eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var o owner
		var name string
		var data []byte
		if err := rows.Scan(&o.project, &name, &o.file, &data); err != nil {
			return err
		}
		file, ok := files[o]
		if !ok {
			return nil
		}
		if byName[file] == nil {
			byName[file], projects[file] = map[string][]byte{}, writers[o.project].pj
		}
		byName[file][name] = data
		return nil
	}, `SELECT project_id, name, file, data FROM go_uses WHERE name != ''`)
	if err != nil {
		return err
	}
	for file, uses := range byName {
		if _, err := w.ExecContext(ctx, `INSERT INTO use_new (file, pj, data) VALUES (?,?,?)`, file, projects[file], encodeByName(uses)); err != nil {
			return err
		}
	}
	if err := foldUses(ctx, w); err != nil {
		return err
	}
	_, err = w.tx.ExecContext(ctx, `DROP TABLE go_uses`)
	return err
}
