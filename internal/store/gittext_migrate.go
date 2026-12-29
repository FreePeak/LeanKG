package store

// Migration 27 makes a store smaller without extracting anything again: it
// rebuilds the keyword index with the text first, and turns the kept text of
// the files indexed from git into operations on their blobs (blobtext.go).
// A file whose blob cannot be read keeps its text.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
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
		`DROP TABLE elements_fts`, ftsDDL,
	}
	if column == 0 {
		statements = append([]string{`ALTER TABLE source_text ADD COLUMN git BLOB`}, statements...)
	}
	for _, s := range statements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	// The index is written from the kept text, so before any of it goes.
	if err := reindexFTS(ctx, tx); err != nil {
		return err
	}
	if err := dropGitText(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, rewriteDue))
	return err
}

// reindexFTS writes the keyword row of every element, with the text git holds
// read from git. A project with a text that cannot be read is marked for a new
// index, which writes the rows left as they were.
func reindexFTS(ctx context.Context, tx *sql.Tx) error {
	type row struct {
		id      int64
		project string
		e       Element
	}
	const batch = 2000
	held := &gitText{}
	defer held.close()
	reads, unread := map[string]*textRead{}, map[string]bool{}
	for last := int64(0); ; {
		var all []row
		err := eachRow(ctx, tx.QueryContext, func(rows *sql.Rows) error {
			var r row
			if err := rows.Scan(&r.id, &r.project, &r.e.FilePath, &r.e.Name, &r.e.QualifiedName, &r.e.Content); err != nil {
				return err
			}
			all = append(all, r)
			return nil
		}, `SELECT id, project_id, file_path, name, qualified_name, COALESCE(content, '') FROM code_elements
			WHERE id > ? ORDER BY id LIMIT ?`, last, batch)
		if err != nil {
			return fmt.Errorf("store: fts rebuild read: %w", err)
		}
		for _, r := range all {
			if strings.HasPrefix(r.e.Content, blobMark) {
				read := reads[r.project]
				if read == nil {
					if read, err = projectTexts(ctx, tx, held, r.project); err != nil {
						return err
					}
					reads[r.project] = read
				}
				var reason string
				if r.e.Content, reason = read.resolve(ctx, r.e.FilePath, r.e.Content); reason != "" {
					unread[r.project] = true
					continue
				}
			}
			if err := ftsSync(ctx, tx, r.id, r.e); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(all) < batch {
			break
		}
		last = all[len(all)-1].id
	}
	for project := range unread {
		if err := markReindex(ctx, tx, project); err != nil {
			return err
		}
	}
	return nil
}

// projectTexts reads the texts of one project inside a migration.
func projectTexts(ctx context.Context, tx *sql.Tx, held *gitText, project string) (*textRead, error) {
	root, _, err := (&Store{project: project}).kvGet(ctx, tx, IndexKVNamespace, RootKVKey)
	return &textRead{held: held, root: root, rooted: true}, err
}

// markReindex makes the next index run of a project extract every file again,
// and says until then that the store is incomplete.
func markReindex(ctx context.Context, tx *sql.Tx, project string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM kv WHERE project_id = ?
		AND key IN ('index' || char(31) || 'extractor_version', 'index' || char(31) || 'reextract_cursor')`, project); err != nil {
		return fmt.Errorf("store: mark for a new index: %w", err)
	}
	s := &Store{project: project}
	v, _, err := s.kvGet(ctx, tx, IndexKVNamespace, IncompleteKVKey)
	if err != nil || v != "" {
		return err
	}
	return s.kvPut(ctx, tx, IndexKVNamespace, IncompleteKVKey, "1")
}

// gitFile is a file indexed from git whose text the store still copies.
type gitFile struct {
	project, path, oid string
	id                 int64
}

func dropGitText(ctx context.Context, tx *sql.Tx) error {
	var files []gitFile
	err := eachRow(ctx, tx.QueryContext, func(rows *sql.Rows) error {
		var f gitFile
		if err := rows.Scan(&f.project, &f.id, &f.path, &f.oid); err != nil {
			return err
		}
		f.oid = strings.TrimPrefix(f.oid, GitKeyPrefix)
		files = append(files, f)
		return nil
	}, `SELECT g.project_id, t.file, f.text, c.content_hash
		FROM source_text t JOIN str f ON f.id = t.file JOIN graph_project g ON g.id = f.pj
		JOIN code_files c ON c.project_id = g.project_id AND c.path = f.text
		WHERE t.git IS NULL AND c.content_hash LIKE '`+GitKeyPrefix+`%'
		ORDER BY g.project_id, f.text`)
	if err != nil || len(files) == 0 {
		return err
	}
	held := &gitText{}
	defer held.close()
	var read *textRead
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i == 0 || f.project != files[i-1].project {
			if read, err = projectTexts(ctx, tx, held, f.project); err != nil {
				return err
			}
		}
		oid, err := hex.DecodeString(f.oid)
		if err != nil {
			continue // not a blob id: keep the text
		}
		blob, reason := read.read(ctx, f.path, f.oid)
		if reason != "" {
			continue
		}
		if err := packText(ctx, tx, f.id, oid, blob); err != nil {
			return fmt.Errorf("store: text of %s: %w", f.path, err)
		}
	}
	return nil
}

// packText writes the kept text of one file as operations on blob. The offsets
// of its elements stay: the text is the same.
func packText(ctx context.Context, tx *sql.Tx, file int64, oid, blob []byte) error {
	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM source_text WHERE file = ?`, file).Scan(&data); err != nil {
		return err
	}
	text, err := inflate(data)
	if err != nil {
		return err
	}
	type span struct{ off, n, first, last int }
	var spans []span
	err = eachRow(ctx, tx.QueryContext, func(rows *sql.Rows) error {
		var s span
		if err := rows.Scan(&s.off, &s.n, &s.first, &s.last); err != nil {
			return err
		}
		spans = append(spans, s)
		return nil
	}, `SELECT off, len, line_start, line_end FROM elem WHERE file = ? AND len > 0`, file)
	if err != nil {
		return err
	}
	slices.SortFunc(spans, func(a, b span) int { return a.off - b.off })
	f := newBlob(blob)
	var ops []byte
	at := 0
	add := func(from, to, first, last int) {
		ops = append(ops, f.ops(string(text[from:to]), first, last)...)
		at = to
	}
	for _, s := range spans {
		if s.off < at || s.off+s.n > len(text) {
			continue
		}
		if s.off > at {
			add(at, s.off, 0, 0)
		}
		add(s.off, s.off+s.n, s.first, s.last)
	}
	add(at, len(text), 0, 0)
	// The kept text goes only when the operations give it back.
	if again, ok := applyOps(ops, blob); !ok || !bytes.Equal(again, text) {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE source_text SET data = ?, git = ? WHERE file = ?`, deflate(ops), oid, file)
	return err
}
