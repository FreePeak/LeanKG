package store

// Migration 27 lets the text of a file indexed from git be kept as operations on
// its blob (blobtext.go): the column that names the blob, and the view that
// reads it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// gitTextVersion is the migration that stops copying the text git holds.
const gitTextVersion = 27

// GitKeyPrefix marks the content hash of a file record read from a git blob
// (index.GitKey).
const GitKeyPrefix = "git:"

func applyGitText(ctx context.Context, q migrationConn) error {
	tx, ok := q.(*sql.Tx)
	if !ok {
		return errors.New("store: keeping git text out needs a transaction")
	}
	var tables, column int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE name IN ('source_text', 'elem', 'code_elements', 'elements_fts', 'code_files', 'kv')`).Scan(&tables); err != nil {
		return err
	}
	if tables < 6 {
		return nil // a partial (synthetic upgrade-test) schema
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('source_text') WHERE name = 'git'`).Scan(&column); err != nil {
		return err
	}
	statements := []string{
		`DROP VIEW code_elements`,
		elementsView(`leankg_source((SELECT data FROM source_text t WHERE t.file = e.file), e.off, e.len,
			(SELECT git FROM source_text t WHERE t.file = e.file))`),
	}
	if column == 0 {
		statements = append([]string{`ALTER TABLE source_text ADD COLUMN git BLOB`}, statements...)
	}
	for _, s := range statements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// reindexFTS writes the keyword row of every element whose text the store
// holds. A file whose text git holds got its rows with the current terms.
func reindexFTS(ctx context.Context, tx *sql.Tx) error {
	type row struct {
		id int64
		e  Element
	}
	const batch = 2000
	for last := int64(0); ; {
		var all []row
		err := eachRow(ctx, tx.QueryContext, func(rows *sql.Rows) error {
			var r row
			if err := rows.Scan(&r.id, &r.e.Name, &r.e.QualifiedName, &r.e.Content); err != nil {
				return err
			}
			all = append(all, r)
			return nil
		}, `SELECT id, name, qualified_name, COALESCE(content, '') FROM code_elements
			WHERE id > ? ORDER BY id LIMIT ?`, last, batch)
		if err != nil {
			return fmt.Errorf("store: fts rebuild read: %w", err)
		}
		for _, r := range all {
			if strings.HasPrefix(r.e.Content, blobMark) {
				continue
			}
			if err := ftsSync(ctx, tx, r.id, r.e); err != nil {
				return err
			}
		}
		if len(all) < batch {
			return nil
		}
		last = all[len(all)-1].id
	}
}
