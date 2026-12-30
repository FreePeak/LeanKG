package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Element is one indexed code element (the index layer).
type Element struct {
	QualifiedName   string         `json:"qualified_name"`
	ElementType     string         `json:"element_type"`
	Name            string         `json:"name"`
	FilePath        string         `json:"file_path"`
	LineStart       int            `json:"line_start"`
	LineEnd         int            `json:"line_end"`
	Language        string         `json:"language"`
	ParentQualified string         `json:"parent_qualified,omitempty"`
	Content         string         `json:"content,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	// Blob says where Content lies in a git blob (MarkBlob); the SQLite store
	// keeps that in place of the text.
	Blob *BlobMark `json:"-"`
}

// Relationship is one directed edge between elements.
type Relationship struct {
	Source     string         `json:"source"`
	Target     string         `json:"target"`
	RelType    string         `json:"rel_type"`
	Confidence float64        `json:"confidence"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

// FileRecord is the per-file index state used by 3-signal change detection.
type FileRecord struct {
	Path        string
	Size        int64
	MtimeNS     int64
	ContentHash string
}

// UpsertElements writes a batch of elements in one transaction and keeps the
// FTS5 L2 index in sync. Qualified names already present are replaced.
func (s *Store) UpsertElements(ctx context.Context, els []Element) error {
	if len(els) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return err
	}
	if err := w.elements(ctx, els); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// The rows are committed: the watermark bump runs detached so a cancel
	// cannot report a write that landed as failed.
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// elements writes a batch of elements with their keyword rows and their text.
func (w *graphWriter) elements(ctx context.Context, els []Element) error {
	texts := map[int64]map[int64]elemText{} // file -> element id -> its text
	for _, e := range els {
		e = e.sanitize()
		id, file, err := w.element(ctx, e)
		if err != nil {
			return fmt.Errorf("store: upsert element %s: %w", e.QualifiedName, err)
		}
		if texts[file] == nil {
			texts[file] = map[int64]elemText{}
		}
		if SourceMissing(e.Content) {
			continue // a notice is not the text: what is stored stays
		}
		texts[file][id] = elemText{e.Content, e.Blob}
		if err := ftsSync(ctx, w, id, e); err != nil {
			return err
		}
	}
	for _, file := range slices.Sorted(maps.Keys(texts)) {
		if err := w.putText(ctx, file, texts[file]); err != nil {
			return err
		}
	}
	return nil
}

// ftsSync replaces the FTS row for one element. The rowid is the element id.
func ftsSync(ctx context.Context, tx execer, id int64, e Element) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM elements_fts WHERE rowid = ?`, id); err != nil {
		return fmt.Errorf("store: fts delete %s: %w", e.QualifiedName, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO elements_fts (rowid, name, qualified_name, content) VALUES (?, ?, ?, ?)`,
		id, e.Name, e.QualifiedName, ftsContent(e)); err != nil {
		return fmt.Errorf("store: fts insert %s: %w", e.QualifiedName, err)
	}
	return nil
}

// SplitIdentifier spells a code identifier as words — camelCase, PascalCase
// (acronyms kept together), snake_case and kebab-case — lowercased; "" when
// the name has nothing to split. FTS5's unicode61 tokenizer keeps
// RotateStagingCredentials as one token, so "rotate staging credentials" never
// matched it on the keyword rung (RS-13).
func SplitIdentifier(name string) string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case r == '_' || r == '-' || r == '.' || r == ' ':
			flush()
			continue
		case unicode.IsUpper(r) && len(cur) > 0:
			prevLower := unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1])
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if prevLower || (unicode.IsUpper(rs[i-1]) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	if len(words) < 2 {
		return ""
	}
	return strings.Join(words, " ")
}

func ftsContent(e Element) string {
	// Bound the indexed text: content is the source snippet already; cap it so
	// the FTS index does not balloon on generated files.
	const maxContent = 8000
	c := ClipUTF8(e.Content, maxContent)
	head := e.Name
	if terms := SplitIdentifier(e.Name); terms != "" {
		head += " " + terms
	}
	return head + " " + e.QualifiedName + " " + c
}

// UpsertRelationships writes a batch of relationships in one transaction.
// Duplicate (source, target, rel_type) rows are overwritten, not duplicated.
func (s *Store) UpsertRelationships(ctx context.Context, rels []Relationship) error {
	if len(rels) == 0 {
		return nil
	}
	return s.write(ctx, func(w *graphWriter) error { return w.addEdges(ctx, rels) })
}

// UpsertFiles records per-file index state.
func (s *Store) UpsertFiles(ctx context.Context, files []FileRecord) error {
	if len(files) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := putFiles(ctx, tx, s.project, files); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

func putFiles(ctx context.Context, tx execer, project string, files []FileRecord) error {
	for _, f := range files {
		if _, err := tx.ExecContext(ctx, `INSERT INTO code_files (project_id, path, size, mtime_ns, content_hash, indexed_at)
			VALUES (?,?,?,?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))
			ON CONFLICT(project_id, path) DO UPDATE SET size=excluded.size, mtime_ns=excluded.mtime_ns,
				content_hash=excluded.content_hash, indexed_at=excluded.indexed_at`,
			project, f.Path, f.Size, f.MtimeNS, f.ContentHash); err != nil {
			return fmt.Errorf("store: upsert file %s: %w", f.Path, err)
		}
	}
	return nil
}

// Files returns all indexed file records.
func (s *Store) Files(ctx context.Context) ([]FileRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, size, mtime_ns, content_hash FROM code_files WHERE project_id = ?`, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileRecord
	for rows.Next() {
		var f FileRecord
		if err := rows.Scan(&f.Path, &f.Size, &f.MtimeNS, &f.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ReplaceFileRelationships swaps the relTypes edges sourced at file path for
// rels (see IndexWriter). The compare and the write share one transaction.
func (s *Store) ReplaceFileRelationships(ctx context.Context, path string, relTypes []string, rels []Relationship) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return err
	}
	syms, err := readRefs(ctx, tx.QueryContext, fileSymsSQL, s.project, path)
	if err != nil {
		return err
	}
	types, err := relationIDs(ctx, tx, relTypes)
	if err != nil {
		return err
	}
	ofFile := refSet(syms)
	replaced := func(e packedEdge) bool { return ofFile[e.src] && types[e.rel] }
	var stored []packedEdge
	files, err := w.filesOf(ctx, syms)
	if err != nil {
		return err
	}
	for _, f := range files {
		for _, e := range f.edges {
			if replaced(e) {
				stored = append(stored, e)
			}
		}
	}
	old, err := relationships(ctx, tx.QueryContext, stored)
	if err != nil {
		return err
	}
	if sameRelationshipSet(old, rels) {
		return nil
	}
	for _, f := range files {
		f.drop(replaced)
	}
	for _, r := range rels {
		if err := w.edge(ctx, r); err != nil {
			return err
		}
	}
	if err := s.commit(ctx, w); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// relationIDs is the numbers of the relation types the store knows.
func relationIDs(ctx context.Context, tx *sql.Tx, relTypes []string) (map[int64]bool, error) {
	args := make([]any, len(relTypes))
	for i, t := range relTypes {
		args[i] = t
	}
	ids, err := readIDs(ctx, tx.QueryContext, `SELECT id FROM edge_rel WHERE rel_type IN (`+sqlPlaceholders(len(relTypes), false)+`)`, args...)
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

func refSet(refs []symRef) map[int64]bool {
	out := make(map[int64]bool, len(refs))
	for _, r := range refs {
		out[r.id] = true
	}
	return out
}

// filesOf loads the edges of the prefixes of syms.
func (w *graphWriter) filesOf(ctx context.Context, syms []symRef) (map[int64]*fileEdges, error) {
	out := map[int64]*fileEdges{}
	for _, r := range syms {
		f, err := w.fileEdges(ctx, r.pre)
		if err != nil {
			return nil, err
		}
		out[r.pre] = f
	}
	return out, nil
}

// DeleteByFile removes all elements and relationships belonging to a file and
// their FTS rows. Used by incremental re-index before a file is re-inserted.
// It is scoped to the store's project: the same path in another project is
// never touched.
func (s *Store) DeleteByFile(ctx context.Context, path string) error {
	return s.write(ctx, func(w *graphWriter) error { return w.deleteFile(ctx, s.project, path) })
}

// write runs change in one transaction and bumps the watermark.
func (s *Store) write(ctx context.Context, change func(*graphWriter) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return err
	}
	if err := change(w); err != nil {
		return err
	}
	if err := s.commit(ctx, w); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// ReplaceFiles swaps everything stored for each file for what it now says, all
// in one transaction (see FileReplacer), so each row and each page it changes
// is written once.
func (s *Store) ReplaceFiles(ctx context.Context, files []FileWrite) error {
	return s.write(ctx, func(w *graphWriter) error {
		for _, f := range files {
			if err := w.replaceFile(ctx, s.project, f); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *graphWriter) replaceFile(ctx context.Context, project string, f FileWrite) error {
	if !f.New {
		if err := w.deleteFile(ctx, project, f.Record.Path); err != nil {
			return err
		}
	}
	if err := w.elements(ctx, f.Elements); err != nil {
		return err
	}
	if err := w.addEdges(ctx, f.Relationships); err != nil {
		return err
	}
	if err := putFiles(ctx, w, project, []FileRecord{f.Record}); err != nil {
		return err
	}
	if f.Uses == nil {
		return nil
	}
	return w.putUses(ctx, *f.Uses)
}

// addEdges puts rels in the blobs of their sources' prefixes.
func (w *graphWriter) addEdges(ctx context.Context, rels []Relationship) error {
	for _, r := range rels {
		if err := w.edge(ctx, r); err != nil {
			return fmt.Errorf("store: upsert relationship %s->%s: %w", r.Source, r.Target, err)
		}
	}
	return nil
}

func (w *graphWriter) deleteFile(ctx context.Context, project, path string) error {
	if _, err := w.ExecContext(ctx, `DELETE FROM elements_fts WHERE rowid IN (SELECT id FROM elem WHERE file = `+fileByPathSQL+`)`, project, path); err != nil {
		return err
	}
	// A file owns the edges its elements source and the edges sourced by its
	// path (a Kotlin WorkManager request names its worker from the file, which
	// has no element).
	syms, err := readRefs(ctx, w.tx.QueryContext, fileSymsSQL+` UNION ALL `+symRefSQL,
		append([]any{project, path}, symArgs(project, path)...)...)
	if err != nil {
		return err
	}
	files, err := w.filesOf(ctx, syms)
	if err != nil {
		return err
	}
	ofFile := refSet(syms)
	for _, f := range files {
		f.drop(func(e packedEdge) bool { return ofFile[e.src] })
	}
	for _, del := range []string{
		`DELETE FROM source_text WHERE file = ` + fileByPathSQL,
		`DELETE FROM elem WHERE file = ` + fileByPathSQL,
	} {
		if _, err := w.ExecContext(ctx, del, project, path); err != nil {
			return err
		}
	}
	return w.dropUses(ctx, project, path)
}

// DeleteRows removes the named elements and edges (see RowDeleter).
func (s *Store) DeleteRows(ctx context.Context, qualifiedNames []string, edges []Relationship) error {
	if len(qualifiedNames) == 0 && len(edges) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, qn := range qualifiedNames {
		for _, del := range []string{`DELETE FROM elements_fts WHERE rowid = `, `DELETE FROM elem WHERE id = `} {
			if _, err := tx.ExecContext(ctx, del+symByNameSQL, symArgs(s.project, qn)...); err != nil {
				return err
			}
		}
	}
	w, err := newGraphWriter(ctx, tx, s.project)
	if err != nil {
		return err
	}
	for _, r := range edges {
		if err := w.dropEdge(ctx, s.project, r); err != nil {
			return err
		}
	}
	if err := s.commit(ctx, w); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// dropEdge removes the edge r names, if the store holds it.
func (w *graphWriter) dropEdge(ctx context.Context, project string, r Relationship) error {
	src, err := readRefs(ctx, w.tx.QueryContext, symRefSQL, symArgs(project, r.Source)...)
	if err != nil || len(src) == 0 {
		return err
	}
	dst, err := readRefs(ctx, w.tx.QueryContext, symRefSQL, symArgs(project, r.Target)...)
	if err != nil || len(dst) == 0 {
		return err
	}
	types, err := relationIDs(ctx, w.tx, []string{r.RelType})
	if err != nil {
		return err
	}
	f, err := w.fileEdges(ctx, src[0].pre)
	if err != nil {
		return err
	}
	f.drop(func(e packedEdge) bool { return e.src == src[0].id && e.dst == dst[0].id && types[e.rel] })
	return nil
}

// DeleteFileRecord removes a file's row from code_files (file deleted from disk).
func (s *Store) DeleteFileRecord(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM code_files WHERE project_id = ? AND path = ?`, s.project, path); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// nameTokens extracts the tokens of a query worth searching for in a SYMBOL
// NAME. It is the gate that keeps the name arm from being a noise machine, and
// it is deliberately NOT a shape test: measured against the labelled questions
// of an earlier label set, a capital/underscore/digit test let the arm
// fire on 0 of 84 questions, because agents ask in PROSE ("take the
// single-flight lock for embedding") and the informative token is a plain
// lowercase word (`lock`, `stamp`, `runes`).
//
// Two filters, in order:
//
//  1. length and duplicates — at least 3 characters, so "go" and "a" never
//     become name searches;
//  2. RARITY IN THIS CORPUS. A token inside many symbol names ("read" in 142,
//     "text" in 210) discriminates nothing and returns a wall of near-identical
//     names; a rare token is the one an agent typed because it IS the answer's
//     name. Rarity is measured from the store, so it adapts to the project
//     rather than to the author's guesses about English — a stop-list can never
//     be complete, and every word it omits is a real symbol name somewhere
//     (`lock`, `stamp`, `list`, `run`).
//
// An UNSEEN token counts as rare (that is how `runes` reaches an arm on a
// corpus that happens not to contain it), which is why the small function-word
// list is not optional: rarity alone would let "the" through on any project.
//
// total is the ELEMENT count, not the distinct-name count: a three-element
// fixture would otherwise make every English word "rare" and the arm would fire
// on prose, which is exactly the noise it must not produce.
func nameTokens(query string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(query, func(r rune) bool {
		return !(r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r))
	}) {
		low := strings.ToLower(f)
		if len(f) < 3 || seen[low] || nameStopWords[low] {
			continue
		}
		seen[low] = true
		out = append(out, low)
	}
	return out
}

// Rarity bound: a token may appear in at most nameArmBound(total) symbol names
// and still count as evidence. Derived as elements/nameArmDivisor with a floor
// of nameArmFloor, so it is scale-free: a three-element fixture cannot make
// every English word "rare". Both engines call this one function (PostgreSQL in
// store_pg.go), so a token is classified the same way on each.
const (
	nameArmDivisor = 5000
	nameArmFloor   = 2
)

// nameArmBound is the rarity bound (see the constants above).
//
// The divisor is MEASURED, not chosen, and /5000 is the SQLite value that
// shipped before CX-11. CX-11 unified the two engines on /500 (decision D2 in
// docs/plan-context-and-interfaces-refactor.md); the measurement below says /500
// is worse, so the bound went back to /5000 on both engines. PostgreSQL recall
// was NOT measured, so its change from /500 to /5000 is unscored.
//
// Scored on an earlier set of 84 labelled questions (git history), with the
// keyword and name arms only (no query vector, no embedder), at 12,413 elements
// (elements/5000 is the floor 2 for any corpus under 10,000 elements):
//
//	bound  Hit@1  Hit@3  Hit@10  MRR@10
//	  2      29     59     67    0.520   <- elements/5000 (floor), shipped
//	  3      26     57     67    0.493
//	  5      22     50     66    0.437
//	  8      20     45     65    0.405
//	 12      19     38     62    0.372
//	 16      21     37     61    0.384
//	 24      21     37     61    0.380   <- elements/500, the CX-11 interim
//
// Paired per question against bound 2: /500 is 38 worse and 12 better (exact
// sign test p=0.0003); bound 3 is 7 worse and 0 better (p=0.0156). No tested
// bound from 3 to 24 beats bound 2 on this set. The earlier claim that the
// name arm's in-pool gain is bound-independent is NOT reproduced here: Hit@10
// falls from 67 to 61 as the bound rises.
//
// The behaviour set (133 questions, scored in the same run) moves the other way
// (Hit@1 25 at bound 2, 36 at /500), but each question is built from the
// symbol's own name tokens, so the name arm is favoured by construction. It is
// weighted lower and is not evidence against the labelled set.
//
// OPEN (decision D2): the production L3 fusion includes the vector arm, which
// was not in this measurement. Re-sweep with a live embedding provider
// before choosing a different divisor.
// Until then the bound stays at /5000 on both engines.
//
// LEANKG_NAME_ARM_BOUND overrides it, because the threshold is a corpus
// property: a different project should re-run the sweep rather than inherit
// this number.
func nameArmBound(total int) int {
	bound := total / nameArmDivisor
	if bound < nameArmFloor {
		bound = nameArmFloor
	}
	if v := os.Getenv("LEANKG_NAME_ARM_BOUND"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			bound = n
		}
	}
	return bound
}

// rareNameTokens is nameTokens narrowed to the tokens this CORPUS cannot answer
// with a wall of near-identical names: a token inside many symbol names
// discriminates nothing, while a rare one is the name an agent typed because it
// IS the answer.
//
// The bound is a fraction of the ELEMENT count (elements/5000, floor 2; see
// nameArmBound for the measurement), so it is scale-free: on a three-element
// fixture the floor of 2 stops every English word from counting as rare.
func (s *Store) rareNameTokens(ctx context.Context, query string) ([]string, error) {
	toks := nameTokens(query)
	if len(toks) == 0 {
		return nil, nil
	}
	// The bound is a fraction of the ELEMENT count, so it is scale-free. The
	// env override exists so a threshold can be SWEPT against the labelled set
	// rather than guessed; it is read here and passed down, so the count's SQL
	// LIMIT and the comparison cannot disagree.
	// The total is needed to DERIVE the bound before counting, so read it first
	// (one COUNT, then the token counts are capped at bound+1).
	var total int
	if err := s.db.QueryRowContext(ctx, countElementsSQL, s.project).Scan(&total); err != nil {
		return nil, err
	}
	bound := nameArmBound(total)
	counts, _, err := s.nameTokenCounts(ctx, toks, bound)
	if err != nil {
		return nil, err
	}
	return keepRareNameTokens(toks, counts, bound), nil
}

// nameStopWords is the SMALL set of function words that must never reach a name
// search. It is deliberately tiny and deliberately not "English": every word
// here is one the arm must reject regardless of how rare it is in the corpus,
// and every word NOT here gets the rarity test instead.
var nameStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "not": true, "but": true,
	"you": true, "your": true, "its": true, "are": true, "was": true, "were": true,
	"can": true, "did": true, "has": true, "had": true, "out": true,
	"own": true, "same": true, "too": true, "very": true, "just": true, "into": true,
	"that": true, "this": true, "then": true, "than": true, "when": true,
	"how": true, "what": true, "where": true, "which": true, "who": true, "why": true,
	"with": true, "from": true, "use": true, "used": true, "using": true,
	"one": true, "two": true, "all": true, "any": true, "some": true, "each": true,
	"does": true, "get": true, "via": true, "per": true, "upon": true, "there": true, "here": true,
}

// nameTokenCounts returns, for each CANDIDATE token of the query, how many
// elements have it as a SUBSTRING of their symbol name or qualified name, plus
// the total ELEMENT count (the rarity bound's denominator).
//
// One SQL COUNT per token — 1-3 queries for a normal question — because the
// alternatives both measured badly: enumerating every substring of every name
// costs ~6ms per 200 names (≈330ms per query on this repository's 10,885
// elements, plus a 100k-entry map), and scanning every row in Go is
// O(elements x tokens) per query. The gate must not cost more than the arm it
// guards.
//
// The unit counted is what the LIKE will MATCH: FindByNameToken searches
// "%token%", a substring of the name. Tokenizing both sides would call `read`
// rare while the LIKE matches 347 names that merely contain it — measured on
// this corpus: `read` 347, `text` 307, `get` 292, `list` 136, `lock` 95,
// `stamp` 33.
func (s *Store) nameTokenCounts(ctx context.Context, toks []string, bound int) (map[string]int, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, countElementsSQL, s.project).Scan(&total); err != nil {
		return nil, 0, err
	}
	if bound < 1 {
		bound = 1
	}
	counts := map[string]int{}
	for _, t := range toks {
		// The count is only needed to decide RARITY, so it STOPS at bound+1:
		// the question is "does this token appear in more than bound names",
		// never "how many". A LIMIT on the subquery makes a common token cost a
		// short indexed-ish scan instead of a full one — measured on this
		// repository's 10,885 elements, a prose question with four candidate
		// tokens took 402ms unbounded.
		pat := "%" + t + "%"
		var n int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM (SELECT 1 FROM code_elements WHERE project_id = ? AND (name LIKE ? COLLATE NOCASE OR qualified_name LIKE ? COLLATE NOCASE) LIMIT ?)`,
			s.project, pat, pat, bound+1).Scan(&n); err != nil {
			return nil, 0, err
		}
		counts[t] = n
	}
	return counts, total, nil
}

// FindByNameToken ranks elements whose SYMBOL NAME contains a rare token of the
// query, shortest (most specific) name first; f is applied in the WHERE before
// the LIMIT. It is the ArmName ranking arm, and
// it reads the name alone: the FTS arm reads name + qualified_name + content but
// only for words that MATCH, and a vector embedding reads the body — so a
// question that paraphrases ("cut a string to n runes") reaches neither.
//
// Tokens become LIKE patterns with the argument bound (never concatenated), and
// the score is 0 for every hit: this arm ranks by SPECIFICITY, not relevance,
// and the fusion only needs the order.
func (s *Store) FindByNameToken(ctx context.Context, query string, limit int, f ElementFilter) ([]FuzzyMatch, error) {
	toks, err := s.rareNameTokens(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	var where []string
	args := []any{s.project}
	for _, t := range toks {
		pat := "%" + t + "%"
		where = append(where, "(ce.name LIKE ? COLLATE NOCASE OR ce.qualified_name LIKE ? COLLATE NOCASE)")
		args = append(args, pat, pat)
	}
	filter := andWhere(f.whereSQLite("ce.qualified_name", "ce.file_path", &args))
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+elementCols+`, 0.0 AS score
		FROM code_elements ce
		WHERE ce.project_id = ? AND (`+strings.Join(where, " OR ")+`)`+filter+`
		ORDER BY length(ce.name) ASC, length(ce.qualified_name) ASC, ce.id ASC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.readMatches(ctx, rows)
}

// GoElementsNamed returns every Go element named exactly name, without content,
// by file and line. Cross-package resolution needs all of them: a row cap made
// an incremental index link less than a first one.
func (s *Store) GoElementsNamed(ctx context.Context, name string) ([]Element, error) {
	rows, err := s.read(ctx, goElementsNamedSQL, name, name, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Element
	for rows.Next() {
		e := Element{Name: name, Language: "go"}
		if err := rows.Scan(&e.QualifiedName, &e.ElementType, &e.FilePath); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// The name index picks the rows: the unary plus keeps the planner off the
// project.
const goElementsNamedSQL = `SELECT qualified_name, element_type, file_path FROM code_elements
	WHERE id IN (SELECT id FROM elem WHERE name = ? COLLATE NOCASE) AND name = ? AND language = 'go' AND +project_id = ?
	ORDER BY file_path, line_start, qualified_name`

// A walk looks thousands of names up, so both halves need an index: the name of
// an element, and the prefix of a symbol without regard to case.
var findNamedSQL = `SELECT ` + elementHeadCols + ` FROM code_elements ce
	WHERE ce.id IN (SELECT id FROM elem WHERE name = ? COLLATE NOCASE
		UNION ALL SELECT s.id FROM str p JOIN sym s ON s.pre = p.id
			WHERE p.text = ? COLLATE NOCASE AND s.local = ? COLLATE NOCASE)
		AND +ce.project_id = ?
	ORDER BY (ce.name = ? OR ce.qualified_name = ?) DESC, length(ce.qualified_name) ASC,
		ce.file_path ASC, ce.qualified_name ASC`

// FindExactCap is the rows of FindExact and FindCapped.
const FindExactCap = 200

// Matches is what a capped name lookup found: Cut says that more elements match
// than Elements holds.
type Matches struct {
	Elements []Element
	Cut      bool
}

func capped(els []Element) Matches {
	return Matches{Elements: els[:min(len(els), FindExactCap)], Cut: len(els) > FindExactCap}
}

var (
	findExactSQL  = strings.Replace(findNamedSQL, elementHeadCols, elementCols, 1) + " LIMIT " + strconv.Itoa(FindExactCap)
	findCappedSQL = strings.Replace(findNamedSQL, elementHeadCols, elementCols, 1) + " LIMIT " + strconv.Itoa(FindExactCap+1)
)

// FindNamed is every element FindExact matches, in its order, with no row cap
// and the columns of ElementHeadsNamed. An answer that claims to be whole reads
// this one.
func (s *Store) FindNamed(ctx context.Context, name string) ([]Element, error) {
	return s.findExact(ctx, findNamedSQL, name)
}

// FindCapped is FindExact that says whether it was cut.
func (s *Store) FindCapped(ctx context.Context, name string) (Matches, error) {
	els, err := s.findExact(ctx, findCappedSQL, name)
	return capped(els), err
}

// FindExact implements the L1 rung: exact (case-insensitive) match on element
// name or qualified name. An exact-case match ranks first, then the shorter
// qualified name, then path and qualified name ascending, so the order never
// depends on the order the rows were written.
func (s *Store) FindExact(ctx context.Context, name string) ([]Element, error) {
	return s.findExact(ctx, findExactSQL, name)
}

// ElementHeadsNamed is FindExact for a walk: no content, and the metadata only
// of an interface method.
func (s *Store) ElementHeadsNamed(ctx context.Context, name string) ([]Element, error) {
	return s.findExact(ctx, findExactHeadsSQL, name)
}

// The name index picks the rows, then the qualified part narrows them: a name
// that many methods share would pass the cap of FindExact.
var findQualifiedSQL = `SELECT ` + elementBareCols + ` FROM code_elements ce
	WHERE ce.id IN (SELECT e.id FROM elem e CROSS JOIN sym s ON s.id = e.id CROSS JOIN str f ON f.id = e.file
		WHERE e.name = ?1 COLLATE NOCASE AND (substr(s.local, -length(?2)) = ?2 OR
			substr('/' || rtrim(f.text, replace(f.text, '/', '')), -length(?3) - 2) = '/' || ?3 || '/'))
		AND +ce.project_id = ?4
	ORDER BY ce.qualified_name`

// FindQualified implements ElementReader.
func (s *Store) FindQualified(ctx context.Context, name, suffix, dir string) ([]Element, error) {
	rows, err := s.read(ctx, findQualifiedSQL, name, suffix, dir, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.readElements(ctx, rows)
}

func (s *Store) findExact(ctx context.Context, query, name string) ([]Element, error) {
	// The name index and the symbols pick the rows. The unary plus keeps the
	// planner off the project, which would read every element of it.
	pre, local := splitName(name)
	rows, err := s.read(ctx, query, name, pre, local, s.project, name, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.readElements(ctx, rows)
}

const elementCols = `ce.qualified_name, ce.element_type, ce.name, ce.file_path, ce.line_start, ce.line_end, ce.language, COALESCE(ce.parent_qualified,''), ce.content, COALESCE(ce.metadata,'{}')`

var findExactHeadsSQL = findNamedSQL + " LIMIT " + strconv.Itoa(FindExactCap)

// elementBareCols are elementCols without the content; elementHeadCols keep the
// metadata of an interface method and of a literal constant only, too.
var elementBareCols = strings.Replace(elementCols, "ce.content", "''", 1)

var elementHeadCols = strings.Replace(elementBareCols,
	"COALESCE(ce.metadata,'{}')", `CASE WHEN instr(ce.metadata,'interface_spec') > 0 OR instr(ce.metadata,'literal_value') > 0 THEN ce.metadata ELSE '{}' END`, 1)

// fileSpansSQL is the elements of one file without content, each with where its
// text lies in the text of the file.
var fileSpansSQL = `SELECT ` + elementBareCols + `, x.off, x.len FROM code_elements ce JOIN elem x ON x.id = ce.id
	WHERE ce.file = ` + fileByPathSQL + ` ORDER BY ce.line_start, ce.qualified_name`

// FuzzyMatch is one L2 hit with its bm25 relevance score (lower is better).
type FuzzyMatch struct {
	Element Element
	Score   float64
}

// FindFuzzy implements the L2 rung over FTS5 and reports ArmFTS5. The query is
// tokenized into quoted OR terms so user input can never inject FTS syntax. A
// single term is ranked by bm25 alone; several are re-ranked (see rankFuzzy).
func (s *Store) FindFuzzy(ctx context.Context, query string, limit int) ([]FuzzyMatch, Arm, error) {
	if len(ftsTerms(query)) > 1 {
		return s.rankFuzzy(ctx, query, limit)
	}
	return s.findFuzzy(ctx, query, limit, ElementFilter{})
}

// findFuzzy is FindFuzzy restricted to the elements f admits; the filter is part
// of the WHERE, before the LIMIT, so the hybrid arm spends its window on
// admitted rows only.
func (s *Store) findFuzzy(ctx context.Context, query string, limit int, f ElementFilter) ([]FuzzyMatch, Arm, error) {
	q := ftsQuery(query)
	if q == "" {
		return nil, ArmFTS5, nil
	}
	if limit <= 0 {
		limit = 50
	}
	out, err := s.matchElements(ctx, q, limit, f)
	if err == nil {
		err = s.fillMatches(ctx, out)
	}
	return out, ArmFTS5, err
}

// matchElements is the bm25-ordered elements of an FTS5 expression. The text git
// holds is not read yet: the caller fills the matches it keeps.
func (s *Store) matchElements(ctx context.Context, q string, limit int, f ElementFilter) ([]FuzzyMatch, error) {
	args := []any{q, s.project}
	filter := andWhere(f.whereSQLite("ce.qualified_name", "ce.file_path", &args))
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+elementCols+`, bm25(elements_fts) AS score
		FROM elements_fts JOIN code_elements ce ON ce.id = elements_fts.rowid
		WHERE elements_fts MATCH ? AND ce.project_id = ?`+filter+`
		ORDER BY score LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFuzzyMatches(rows)
}

// ftsQuery turns free text into a safe FTS5 query: the terms of ftsTerms,
// OR-joined.
func ftsQuery(query string) string {
	return strings.Join(ftsTerms(query), " OR ")
}

// ftsTerms turns free text into FTS5-safe terms. Plain identifier-ish terms
// pass through (so `parse*` stays a prefix query); anything else is quoted so
// user input can never inject FTS5 syntax.
func ftsTerms(query string) []string {
	fields := strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '*'
	})
	var parts []string
	for _, f := range fields {
		if f == "*" || f == "" {
			continue
		}
		if isBareTerm(f) {
			parts = append(parts, f)
			continue
		}
		f = strings.ReplaceAll(f, `"`, "")
		if f == "" {
			continue
		}
		parts = append(parts, `"`+f+`"`)
	}
	return parts
}

// isBareTerm reports whether f is a safe FTS5 bare token (letters, digits,
// underscore, optional single trailing star).
func isBareTerm(f string) bool {
	// FTS5 query keywords must never pass through bare — a quoted "OR" is a
	// literal term, a bare OR changes query semantics.
	switch strings.ToUpper(f) {
	case "AND", "OR", "NOT", "NEAR":
		return false
	}
	f = strings.TrimSuffix(f, "*")
	if f == "" || strings.Contains(f, "*") {
		return false
	}
	for _, r := range f {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' {
			return false
		}
	}
	return true
}

const countElementsSQL = `SELECT COUNT(*) FROM elem WHERE pj = ` + projectSQL

// ElementCount returns the total number of indexed elements.
func (s *Store) ElementCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, countElementsSQL, s.project).Scan(&n)
	return n, err
}

// ElementsByType returns element counts grouped by element_type.
func (s *Store) ElementsByType(ctx context.Context) (map[string]int, error) {
	// Counted per kind on the index alone, then named: a join first looks the
	// kind of every element up, and an index run asks for this at its end.
	rows, err := s.db.QueryContext(ctx, `SELECT k.element_type, SUM(c.n) FROM
		(SELECT kind, COUNT(*) AS n FROM elem WHERE pj = `+projectSQL+` GROUP BY kind) c
		JOIN elem_kind k ON k.id = c.kind GROUP BY k.element_type`, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out[t] = n
	}
	return out, rows.Err()
}

// FileCount returns the number of indexed files.
func (s *Store) FileCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM code_files WHERE project_id = ?`, s.project).Scan(&n)
	return n, err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// KVSet writes a namespaced key (upsert).
func (s *Store) KVSet(ctx context.Context, namespace, key, value string) error {
	if err := s.kvPut(ctx, s.db, namespace, key, value); err != nil {
		return err
	}
	return s.BumpWatermark(ctx)
}

// kvPut is KVSet's write on q, without the watermark bump.
func (s *Store) kvPut(ctx context.Context, q migrationConn, namespace, key, value string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO kv (project_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT(project_id, key) DO UPDATE SET value=excluded.value`, s.project, namespace+"\x1f"+key, packValue(value))
	return err
}

// KVGet reads a namespaced key.
func (s *Store) KVGet(ctx context.Context, namespace, key string) (string, bool, error) {
	return s.kvGet(ctx, s.db, namespace, key)
}

func (s *Store) kvGet(ctx context.Context, q migrationConn, namespace, key string) (string, bool, error) {
	var v any
	err := q.QueryRowContext(ctx, `SELECT value FROM kv WHERE project_id = ? AND key = ?`, s.project, namespace+"\x1f"+key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	text, err := unpackValue(v)
	return text, err == nil, err
}

// A long value (the lookup records of an index) is stored deflated, as a blob.
func packValue(v string) any {
	if len(v) < 1024 {
		return v
	}
	return deflate([]byte(v))
}

func unpackValue(v any) (string, error) {
	if b, ok := v.([]byte); ok {
		out, err := inflate(b)
		return string(out), err
	}
	s, _ := v.(string)
	return s, nil
}

// The base tables, not the view: a type read needs no qualified name, and each
// file's text is inflated once for all of its types.
const goTypeSpansSQL = `SELECT e.file, f.text, e.name, e.off, e.len
	FROM elem e JOIN elem_kind k ON k.id = e.kind JOIN graph_project g ON g.id = e.pj JOIN str f ON f.id = e.file
	WHERE g.project_id = ? AND k.element_type = 'type' AND k.language = 'go' AND e.len > 0
	ORDER BY e.file, e.off`

// GoTypeSources is the file, name and source of every Go type, nothing else of
// GoTypes, several times faster on a large index.
func (s *Store) GoTypeSources(ctx context.Context) ([]Element, error) {
	rows, err := s.read(ctx, goTypeSpansSQL, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type span struct {
		file, off, n int64
		el           Element
	}
	var spans []span
	for rows.Next() {
		v := span{el: Element{ElementType: "type", Language: "go"}}
		if err := rows.Scan(&v.file, &v.el.FilePath, &v.el.Name, &v.off, &v.n); err != nil {
			return nil, err
		}
		spans = append(spans, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := make([]Element, 0, len(spans))
	var text []byte
	read := s.textRead()
	for i, v := range spans {
		if i == 0 || v.file != spans[i-1].file {
			// A file that cannot be read gives none of its types; the read notes why.
			if text, _, err = s.storedText(ctx, read, v.el.FilePath, `SELECT * FROM source_text WHERE file = ?`, v.file); err != nil {
				return nil, err
			}
		}
		if v.off >= 0 && v.off+v.n <= int64(len(text)) {
			v.el.Content = string(text[v.off : v.off+v.n])
			out = append(out, v.el)
		}
	}
	return out, nil
}
