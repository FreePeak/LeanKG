package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// Engine names the storage backends.
const (
	EngineSQLite   = "sqlite"
	EnginePostgres = "postgres"
)

// Backend is the full storage contract of the Go engine: the lifecycle plus
// every role declared in roles.go. The SQLite implementation is *Store
// (internal/store); the PostgreSQL+pgvector implementation is *PGStore.
// Consumers depend on the narrowest role they use; Backend is for composition
// roots (cmd/*, core.New, OpenBackend) and for code that really needs all roles.
type Backend interface {
	// lifecycle
	Close() error
	Path() string // connection target (file path or DSN); for status display
	Migrate(ctx context.Context) error
	AppliedMigrations(ctx context.Context) ([]int, error)
	Engine() string
	Mode() Mode // how the store was opened (RW or RO)

	IndexWriter
	RowDeleter
	ElementReader
	GraphReader
	Searcher
	Vectors
	EmbedRuns
	Inventories
	Maintainer
	KVLister
	Audit
	Tokens
	Identity
	Knowledge
	Metrics
	Projects
	Summaries
}

// AuditEntry is one hash-chained audit record. Hash = sha256(prev_hash |
// at | actor | action | target | details_json); the chain makes any
// tampering detectable via VerifyAuditChain.
type AuditEntry struct {
	Seq      int64          `json:"seq"`
	At       int64          `json:"at"`
	Actor    string         `json:"actor"`
	Action   string         `json:"action"`
	Target   string         `json:"target"`
	Details  map[string]any `json:"details,omitempty"`
	PrevHash string         `json:"prev_hash"`
	Hash     string         `json:"hash"`
}

// Elements enumerates every indexed element (ordered by qualified_name).
func (s *Store) Elements(ctx context.Context) ([]Element, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+elementCols+` FROM code_elements ce WHERE ce.project_id = ? ORDER BY ce.qualified_name`, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.readElements(ctx, rows)
}

// ElementPresence is 1 when the project holds an element and 0 when it holds
// none, which is all that freshness and the cold rung ask.
func (s *Store) ElementPresence(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM elem WHERE pj = `+projectSQL+`)`, s.project).Scan(&n)
	return n, err
}

// GoTypes returns the Go type declarations, ordered by qualified_name, with
// only the identity, the file and the content set.
func (s *Store) GoTypes(ctx context.Context) ([]Element, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT qualified_name, name, file_path, content FROM code_elements
		WHERE project_id = ? AND element_type = 'type' AND language = 'go'`, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Element
	for rows.Next() {
		e := Element{ElementType: "type", Language: "go"}
		if err := rows.Scan(&e.QualifiedName, &e.Name, &e.FilePath, &e.Content); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := cmp.Or(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b Element) int { return strings.Compare(a.QualifiedName, b.QualifiedName) })
	return out, s.fillText(ctx, len(out), func(i int) *Element { return &out[i] })
}

// ElementNames returns every element with only Name and QualifiedName set, in
// no particular order.
func (s *Store) ElementNames(ctx context.Context) ([]Element, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, qualified_name FROM code_elements WHERE project_id = ?`, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Element
	for rows.Next() {
		var e Element
		if err := rows.Scan(&e.Name, &e.QualifiedName); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// containsFold is true when column holds ?2, a lower-case text, ignoring case.
// SQLite's lower folds ASCII only, so a column with other letters also goes
// through Go's.
func containsFold(column string) string {
	return strings.ReplaceAll(`(instr(lower(x), ?2) > 0 OR length(x) <> length(CAST(x AS BLOB)) AND instr(leankg_lower(x), ?2) > 0)`, "x", column)
}

// The ids come from the narrow tables, so only the matches go through the view.
var elementsContainingSQL = `SELECT ` + elementBareCols + ` FROM code_elements ce
	WHERE ce.id IN (SELECT e.id FROM elem e WHERE e.pj = (SELECT id FROM graph_project WHERE project_id = ?1)
			AND (` + containsFold("e.name") + ` OR e.file IN (SELECT s.id FROM str s
				WHERE s.pj = (SELECT id FROM graph_project WHERE project_id = ?1) AND ` + containsFold("s.text") + `)))
		AND (?3 = '' OR ce.element_type = ?3) AND (?4 = '' OR instr(ce.file_path, ?4) > 0)
	ORDER BY length(CAST(ce.name AS BLOB)), ce.qualified_name LIMIT ?5`

// ElementsContaining implements ElementReader.
func (s *Store) ElementsContaining(ctx context.Context, text, elementType, filePath string, limit int) ([]Element, error) {
	rows, err := s.read(ctx, elementsContainingSQL, s.project, strings.ToLower(text), elementType, filePath, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanElements(rows)
}

// ElementsInFile returns the elements of one file, ordered by line_start. The
// text of the file is read once and cut for each element: the content column of
// the view would copy it for every row.
func (s *Store) ElementsInFile(ctx context.Context, path string) ([]Element, error) {
	rows, err := s.read(ctx, fileSpansSQL, s.project, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	els := []Element{}
	var spans [][2]int
	for rows.Next() {
		var e Element
		var span [2]int
		if err := scanElement(rows, &e, &span[0], &span[1]); err != nil {
			return nil, err
		}
		els, spans = append(els, e), append(spans, span)
	}
	if err := rows.Err(); err != nil || len(els) == 0 {
		return els, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// SELECT * reads a store from before the git column as well (read-only
	// handles do not migrate).
	text, missing, err := s.storedText(ctx, s.textRead(), path, `SELECT * FROM source_text WHERE file = `+fileByPathSQL, s.project, path)
	if err != nil {
		return nil, err
	}
	for i, span := range spans {
		switch off, n := span[0], span[1]; {
		case n == 0:
		case missing != "":
			els[i].Content = missingNotice(missing)
		case off+n <= len(text):
			els[i].Content = string(text[off : off+n])
		}
	}
	return els, nil
}

// storedText is the text of the elements of the file at path, from the row of
// source_text that query selects, or why git's copy cannot be read.
func (s *Store) storedText(ctx context.Context, read *textRead, path, query string, args ...any) (text []byte, missing string, err error) {
	rows, err := s.read(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var data, oid []byte
	if rows.Next() {
		cols, err := rows.Columns()
		if err != nil {
			return nil, "", err
		}
		var file int64
		dest := []any{&file, &data, &oid}
		if err := rows.Scan(dest[:len(cols)]...); err != nil {
			return nil, "", err
		}
	}
	if err := cmp.Or(rows.Err(), rows.Close()); err != nil {
		return nil, "", err
	}
	if text, err = inflate(data); err != nil || oid == nil {
		return text, "", err
	}
	text, missing = read.text(ctx, path, oid, text)
	return text, missing, nil
}

// ElementHeadsInFile is ElementsInFile for a walk over many files: no content,
// and the metadata only of an interface method, which a walk asks about.
func (s *Store) ElementHeadsInFile(ctx context.Context, path string) ([]Element, error) {
	return s.elementsInFile(ctx, elementHeadCols, path)
}

func (s *Store) elementsInFile(ctx context.Context, cols, path string) ([]Element, error) {
	rows, err := s.read(ctx, `SELECT `+cols+` FROM code_elements ce
		WHERE ce.file = `+fileByPathSQL+` ORDER BY ce.line_start, ce.qualified_name`, s.project, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	els, err := scanElements(rows)
	if els == nil {
		els = []Element{}
	}
	return els, err
}

// VectorCoverage reports (covered, orphans) for a model via anti-join.
func (s *Store) VectorCoverage(ctx context.Context, modelID string) (covered, orphans int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT
			COALESCE(SUM(CASE WHEN ce.qualified_name IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN ce.qualified_name IS NULL     THEN 1 ELSE 0 END), 0)
		FROM embedding_vectors v
		LEFT JOIN code_elements ce ON ce.id = `+symOfSQL("v.project_id", "v.qualified_name")+`
		WHERE v.project_id = ? AND v.model_id = ?`, s.project, modelID).Scan(&covered, &orphans)
	return covered, orphans, err
}

// OpenOptions selects the storage for one project directory.
//
//   - Engine is EngineSQLite (also "") or EnginePostgres.
//   - PGURL is the PostgreSQL DSN; the postgres engine requires it.
//   - DBPath is the caller's explicit SQLite store file (serve's --db flag).
//     When it is empty the LEANKG_DB_PATH / leankg.yaml db.standalone_db_path
//     override is resolved here, and an empty path resolves to the shared
//     store (or the per-project file under LEANKG_STORE_LAYOUT=project), so
//     every caller opens the same store the configured paths name.
//   - Mode RO never creates the store: a missing SQLite file or PostgreSQL
//     schema is an error and nothing is written.
type OpenOptions struct {
	ProjectDir string
	Engine     string
	PGURL      string
	DBPath     string
	Mode       Mode
}

// Pinned is o with the engine and the SQLite file st was opened with, for a
// child that has to write that store whatever the project's files say later.
func (o OpenOptions) Pinned(st Backend) OpenOptions {
	o.Engine = st.Engine()
	if s, ok := st.(interface{ Path() string }); ok {
		o.DBPath = s.Path()
	}
	return o
}

// sqliteFile is the file a SQLite open of o uses.
func (o OpenOptions) sqliteFile() string {
	if o.DBPath != "" {
		return o.DBPath
	}
	if p := StandaloneDBPath(o.ProjectDir); p != "" {
		return p
	}
	return DefaultStorePath(o.ProjectDir)
}

// OpenBackend opens the storage that opts selects. It is the one exported
// constructor of both engines.
func OpenBackend(ctx context.Context, opts OpenOptions) (Backend, error) {
	switch opts.Engine {
	case "", EngineSQLite:
		return openSQLiteProject(ctx, opts.sqliteFile(), opts.Mode, ProjectID(opts.ProjectDir))
	case EnginePostgres:
		if opts.PGURL == "" {
			return nil, fmt.Errorf("store: postgres engine requires LEANKG_PG_URL")
		}
		return openPG(ctx, opts.PGURL, opts.ProjectDir, opts.Mode)
	default:
		return nil, fmt.Errorf("store: unknown engine %q (want sqlite|postgres)", opts.Engine)
	}
}

// Freshness labels (FR-ZCP-06): the vocabulary every transport uses to say how
// far behind the working tree the index is.
const (
	FreshnessFresh         = "fresh"
	FreshnessPossiblyStale = "possibly_stale"
	FreshnessCold          = "cold"
)

// Freshness derives the index-freshness label from two DB-resident facts: the
// write watermark seq and the seq the last inventory snapshot was computed at
// (and the unfinished-index mark, IndexIncomplete).
// An index with no elements is cold; anything whose watermark moved past the
// snapshot — or whose snapshot/watermark cannot be read — is only
// possibly_stale, because the label is a claim about being able to *prove*
// freshness, not proof that the tree changed.
//
// totalElements is a parameter, not a lookup: `status` has already counted it,
// so the shared helper must not add a second query per response.
func Freshness(ctx context.Context, st interface {
	KV
	Inventories
}, totalElements int,
) string {
	if totalElements == 0 {
		return FreshnessCold
	}
	if incomplete, err := IndexIncomplete(ctx, st); err != nil || incomplete {
		return FreshnessPossiblyStale
	}
	inv, err := st.LoadInventory(ctx)
	if err != nil || inv == nil {
		return FreshnessPossiblyStale
	}
	seq, _, err := st.Watermark(ctx)
	if err != nil {
		return FreshnessPossiblyStale
	}
	if seq == inv.LastInventorySeq {
		return FreshnessFresh
	}
	return FreshnessPossiblyStale
}
