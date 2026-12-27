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
	if err := exec(drop, `DROP TABLE IF EXISTS elements_fts`, graphDDL); err != nil {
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
	}
	return nil
}

// reclaimUpgrade gives the pages of the dropped tables back before the store is
// indexed again: little is live then, so VACUUM costs little. A process that
// holds the store open keeps it large until a later start.
func (s *Store) reclaimUpgrade(ctx context.Context) error {
	rebuilding, err := IndexRebuilding(ctx, s)
	if err != nil || !rebuilding {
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
	if free*2 < pages {
		return nil
	}
	if err := vacuumSQLite(ctx, s.db); err != nil && !leankghome.IsBusy(err) {
		return fmt.Errorf("store: reclaim the upgraded store: %w", err)
	}
	return nil
}
