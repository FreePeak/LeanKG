package store

// The compact code graph of the SQLite store. A full name is written once, as a
// symbol: a prefix (the text before the first "::", usually a path, shared by
// every name of a file) and the rest. An element is its symbol's row, an edge
// is a few numbers in the blob of its source's prefix (relations.go), and the
// text of the elements is kept deflated, one blob per file. The view
// code_elements shows the elements with their names, for reading; a statement
// that must use a key selects by id.

import (
	"bytes"
	"compress/flate"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"

	"modernc.org/sqlite"
)

var graphDDL = `
CREATE TABLE graph_project (id INTEGER PRIMARY KEY, project_id TEXT NOT NULL UNIQUE);
CREATE TABLE str (id INTEGER PRIMARY KEY, pj INTEGER NOT NULL, text TEXT NOT NULL, UNIQUE (pj, text));
CREATE INDEX idx_str_text ON str (text COLLATE NOCASE);
CREATE TABLE sym (id INTEGER PRIMARY KEY, pre INTEGER NOT NULL, local TEXT NOT NULL, UNIQUE (pre, local));
CREATE TABLE elem_kind (id INTEGER PRIMARY KEY, element_type TEXT NOT NULL, language TEXT NOT NULL, UNIQUE (element_type, language));
CREATE TABLE elem (
	id         INTEGER PRIMARY KEY, -- the id of its symbol
	pj         INTEGER NOT NULL,
	kind       INTEGER NOT NULL,
	file       INTEGER NOT NULL,    -- str.id of the file path
	name       TEXT NOT NULL,
	line_start INTEGER NOT NULL,
	line_end   INTEGER NOT NULL,
	parent     INTEGER,             -- sym.id
	off        INTEGER NOT NULL DEFAULT 0, -- the content, in the text of the file
	len        INTEGER NOT NULL DEFAULT 0,
	metadata   TEXT
);
CREATE INDEX idx_elem_file ON elem (file);
CREATE INDEX idx_elem_name ON elem (name COLLATE NOCASE);
CREATE INDEX idx_elem_kind ON elem (pj, kind);
CREATE TABLE source_text (file INTEGER PRIMARY KEY, data BLOB NOT NULL, git BLOB); -- git: see migration 27
CREATE TABLE edge_rel (id INTEGER PRIMARY KEY, rel_type TEXT NOT NULL UNIQUE);
CREATE TABLE edge_attr (id INTEGER PRIMARY KEY, confidence REAL NOT NULL, metadata TEXT NOT NULL, UNIQUE (confidence, metadata));
` + elementsView(`leankg_text((SELECT data FROM source_text t WHERE t.file = e.file), e.off, e.len)`) + ftsDDL

// elementsView is the view of the elements under their names; text is the
// content of an element that has one.
func elementsView(text string) string {
	return `CREATE VIEW code_elements AS
	SELECT e.id AS id, e.file AS file, g.project_id AS project_id, p.text || s.local AS qualified_name,
		k.element_type AS element_type, e.name AS name, f.text AS file_path, e.line_start AS line_start, e.line_end AS line_end,
		k.language AS language,
		(SELECT pp.text || ps.local FROM sym ps JOIN str pp ON pp.id = ps.pre WHERE ps.id = e.parent) AS parent_qualified,
		CASE WHEN e.len = 0 THEN '' ELSE ` + text + ` END AS content,
		COALESCE(e.metadata, '{}') AS metadata
	FROM elem e JOIN sym s ON s.id = e.id JOIN str p ON p.id = s.pre JOIN str f ON f.id = e.file
		JOIN elem_kind k ON k.id = e.kind JOIN graph_project g ON g.id = e.pj;
`
}

// content first: FTS5 marks the column of every entry outside the first, and the
// text holds most of them. No statement names a column by its position.
const ftsDDL = `CREATE VIRTUAL TABLE elements_fts USING fts5(content, name, qualified_name, content='', contentless_delete=1);
`

// splitName cuts a full name into its symbol's two parts. splitPreSQL and
// splitLocalSQL are the same cut in SQL.
func splitName(q string) (pre, local string) {
	if i := strings.Index(q, "::"); i >= 0 {
		return q[:i], q[i:]
	}
	return q, ""
}

func splitPreSQL(x string) string {
	return "CASE WHEN instr(" + x + ",'::') > 0 THEN substr(" + x + ",1,instr(" + x + ",'::')-1) ELSE " + x + " END"
}

func splitLocalSQL(x string) string {
	return "CASE WHEN instr(" + x + ",'::') > 0 THEN substr(" + x + ",instr(" + x + ",'::')) ELSE '' END"
}

// symByNameSQL is the id of one name of a project; symArgs are its arguments.
const symByNameSQL = `(SELECT s.id FROM graph_project g JOIN str p ON p.pj = g.id JOIN sym s ON s.pre = p.id
	WHERE g.project_id = ? AND p.text = ? AND s.local = ?)`

func symArgs(project, name string) []any {
	pre, local := splitName(name)
	return []any{project, pre, local}
}

// symOfSQL is symByNameSQL for a name held by a column.
func symOfSQL(project, name string) string {
	return `(SELECT s.id FROM graph_project g CROSS JOIN str p ON p.pj = g.id AND p.text = ` + splitPreSQL(name) + `
		CROSS JOIN sym s ON s.pre = p.id AND s.local = ` + splitLocalSQL(name) + ` WHERE g.project_id = ` + project + `)`
}

// symsOfSQL is the ids of the names of a JSON array; its arguments are the
// array and the project. CROSS JOIN reads the names first, then their rows.
var symsOfSQL = `SELECT s.id FROM graph_project g CROSS JOIN json_each(?) j CROSS JOIN str p ON p.pj = g.id AND p.text = ` + splitPreSQL("j.value") + `
	CROSS JOIN sym s ON s.pre = p.id AND s.local = ` + splitLocalSQL("j.value") + ` WHERE g.project_id = ?`

// projectSQL is the number of a project; its argument is the project id.
const projectSQL = `(SELECT id FROM graph_project WHERE project_id = ?)`

// fileByPathSQL is the id of a path; its arguments are the project and the path.
const fileByPathSQL = `(SELECT id FROM str WHERE pj = ` + projectSQL + ` AND text = ?)`

// graphWriter writes elements and edges inside one transaction and remembers
// the ids it has seen there. The edges are written by flush.
type graphWriter struct {
	preparedTx
	pj    int64
	strs  map[string]int64
	syms  map[string]int64
	kinds map[[2]string]int64
	rels  map[string]int64
	attrs map[edgeAttr]int64
	pres  map[int64]int64      // symbol -> its prefix
	files map[int64]*fileEdges // the edges of the prefixes it changes
	noted int                  // new (target, prefix) pairs
	used  int                  // bytes of uses written for a fold
}

type edgeAttr struct {
	confidence float64
	metadata   string
}

// newWriter is a writer that names no project: it folds and sweeps.
func newWriter(tx *sql.Tx) *graphWriter {
	return &graphWriter{preparedTx: prepared(tx), strs: map[string]int64{}, syms: map[string]int64{},
		kinds: map[[2]string]int64{}, rels: map[string]int64{}, attrs: map[edgeAttr]int64{},
		pres: map[int64]int64{}, files: map[int64]*fileEdges{}}
}

func newGraphWriter(ctx context.Context, tx *sql.Tx, project string) (*graphWriter, error) {
	w := newWriter(tx)
	var err error
	w.pj, err = w.id(ctx, `SELECT id FROM graph_project WHERE project_id = ?`, `INSERT INTO graph_project (project_id) VALUES (?)`, project)
	return w, err
}

// id returns the key of the row find selects, adding the row when there is none.
func (w *graphWriter) id(ctx context.Context, find, add string, args ...any) (int64, error) {
	var id int64
	row, err := w.queryRow(ctx, find, args...)
	if err != nil {
		return 0, err
	}
	switch err := row.Scan(&id); {
	case err == nil:
		return id, nil
	case !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}
	res, err := w.ExecContext(ctx, add, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (w *graphWriter) str(ctx context.Context, text string) (int64, error) {
	if id, ok := w.strs[text]; ok {
		return id, nil
	}
	id, err := w.id(ctx, `SELECT id FROM str WHERE pj = ? AND text = ?`, `INSERT INTO str (pj, text) VALUES (?, ?)`, w.pj, text)
	w.strs[text] = id
	return id, err
}

func (w *graphWriter) sym(ctx context.Context, name string) (int64, error) {
	if id, ok := w.syms[name]; ok {
		return id, nil
	}
	pre, local := splitName(name)
	p, err := w.str(ctx, pre)
	if err != nil {
		return 0, err
	}
	id, err := w.id(ctx, `SELECT id FROM sym WHERE pre = ? AND local = ?`, `INSERT INTO sym (pre, local) VALUES (?, ?)`, p, local)
	w.syms[name], w.pres[id] = id, p
	return id, err
}

// element writes e, all but its content (see putText), and returns its id.
func (w *graphWriter) element(ctx context.Context, e Element) (id, file int64, err error) {
	if id, err = w.sym(ctx, e.QualifiedName); err != nil {
		return
	}
	if file, err = w.str(ctx, e.FilePath); err != nil {
		return
	}
	kind, ok := w.kinds[[2]string{e.ElementType, e.Language}]
	if !ok {
		if kind, err = w.id(ctx, `SELECT id FROM elem_kind WHERE element_type = ? AND language = ?`,
			`INSERT INTO elem_kind (element_type, language) VALUES (?, ?)`, e.ElementType, e.Language); err != nil {
			return
		}
		w.kinds[[2]string{e.ElementType, e.Language}] = kind
	}
	var parent, meta any
	if e.ParentQualified != "" {
		if parent, err = w.sym(ctx, e.ParentQualified); err != nil {
			return
		}
	}
	if len(e.Metadata) > 0 {
		meta = ValidText(encodeJSONObject(e.Metadata))
	}
	_, err = w.ExecContext(ctx, `INSERT INTO elem (id, pj, kind, file, name, line_start, line_end, parent, metadata)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET kind=excluded.kind, file=excluded.file, name=excluded.name,
			line_start=excluded.line_start, line_end=excluded.line_end, parent=excluded.parent, metadata=excluded.metadata`,
		id, w.pj, kind, file, e.Name, e.LineStart, e.LineEnd, parent, meta)
	return
}

// elemText is what one element says of its text.
type elemText struct {
	content string
	mark    *BlobMark // Element.Blob
}

// putText rewrites the text of a file: the new contents of els, by element, and
// the stored ones of the file's other elements. It is kept as a copy, or as the
// operations on the git blob that give it (blobtext.go).
func (w *graphWriter) putText(ctx context.Context, file int64, els map[int64]elemText) error {
	var data, oid []byte
	row, err := w.queryRow(ctx, `SELECT data, git FROM source_text WHERE file = ?`, file)
	if err != nil {
		return err
	}
	switch err := row.Scan(&data, &oid); {
	case errors.Is(err, sql.ErrNoRows):
		// A file keeps the form it has; a new one takes that of its elements.
		for _, e := range els {
			if e.mark != nil {
				if oid, err = hex.DecodeString(e.mark.blobID()); err != nil {
					return fmt.Errorf("store: blob id %q: %w", e.mark.blobID(), err)
				}
				break
			}
		}
	case err != nil:
		return err
	}
	old, err := inflate(data)
	if err != nil {
		return fmt.Errorf("store: text of file %d: %w", file, err)
	}
	blob := hex.EncodeToString(oid)
	rows, err := w.tx.QueryContext(ctx, `SELECT id, off, len FROM elem WHERE file = ? ORDER BY line_start, id`, file)
	if err != nil {
		return err
	}
	type span struct{ id, off, len int64 }
	var spans []span
	for rows.Next() {
		var s span
		if err := rows.Scan(&s.id, &s.off, &s.len); err != nil {
			rows.Close()
			return err
		}
		spans = append(spans, s)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var buf []byte
	var total int64 // the length of the text buf gives
	for _, s := range spans {
		e, fresh := els[s.id]
		var n int
		switch {
		case fresh && oid == nil:
			buf, n = append(buf, e.content...), len(e.content)
		case fresh && e.mark != nil && e.mark.blobID() == blob && opsLen(e.mark.ops()) == len(e.content):
			buf, n = append(buf, e.mark.ops()...), len(e.content)
		case fresh: // text of no place in the blob, kept whole
			buf, n = appendLiteral(buf, e.content), len(e.content)
		case oid != nil:
			kept := cutOps(old, int(s.off), int(s.len))
			buf, n = append(buf, kept...), opsLen(kept)
		case s.off+s.len <= int64(len(old)):
			buf, n = append(buf, old[s.off:s.off+s.len]...), int(s.len)
		}
		off := total
		if n == 0 {
			off = 0
		}
		total += int64(n)
		if off != s.off || int64(n) != s.len {
			if _, err := w.ExecContext(ctx, `UPDATE elem SET off = ?, len = ? WHERE id = ?`, off, n, s.id); err != nil {
				return err
			}
		}
	}
	switch {
	case total == 0:
		_, err = w.ExecContext(ctx, `DELETE FROM source_text WHERE file = ?`, file)
	case !bytes.Equal(buf, old):
		_, err = w.ExecContext(ctx, `INSERT OR REPLACE INTO source_text (file, data, git) VALUES (?, ?, ?)`, file, deflate(buf), oid)
	}
	return err
}

// edge puts one edge in the blob of its source's prefix, for flush to write. A
// second (source, target, rel_type) overwrites it.
func (w *graphWriter) edge(ctx context.Context, r Relationship) error {
	src, err := w.sym(ctx, r.Source)
	if err != nil {
		return err
	}
	dst, err := w.sym(ctx, r.Target)
	if err != nil {
		return err
	}
	rel, ok := w.rels[r.RelType]
	if !ok {
		if rel, err = w.id(ctx, `SELECT id FROM edge_rel WHERE rel_type = ?`, `INSERT INTO edge_rel (rel_type) VALUES (?)`, r.RelType); err != nil {
			return err
		}
		w.rels[r.RelType] = rel
	}
	meta, lines := packLines(r.Metadata)
	key := edgeAttr{r.Confidence, encodeJSONObject(meta)}
	attr, ok := w.attrs[key]
	if !ok {
		if attr, err = w.id(ctx, `SELECT id FROM edge_attr WHERE confidence = ? AND metadata = ?`,
			`INSERT INTO edge_attr (confidence, metadata) VALUES (?, ?)`, key.confidence, key.metadata); err != nil {
			return err
		}
		w.attrs[key] = attr
	}
	pre, err := w.preOf(ctx, src)
	if err != nil {
		return err
	}
	f, err := w.fileEdges(ctx, pre)
	if err != nil {
		return err
	}
	f.put(packedEdge{src, dst, rel, attr, lines})
	return nil
}

// The line numbers differ on almost every edge, so they are kept beside the
// edge as varints and the rest of the metadata is shared.
const (
	hasLine  = 1
	hasLines = 2
)

func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), n == math.Trunc(n)
	}
	return 0, false
}

func wholeNumbers(v any) ([]int64, bool) {
	switch l := v.(type) {
	case []int:
		out := make([]int64, len(l))
		for i, n := range l {
			out[i] = int64(n)
		}
		return out, true
	case []any:
		out := make([]int64, len(l))
		for i, e := range l {
			n, ok := wholeNumber(e)
			if !ok {
				return nil, false
			}
			out[i] = n
		}
		return out, true
	}
	return nil, false
}

// packLines takes "line" and "lines" out of m. It returns m itself when it
// holds neither, and never changes it.
func packLines(m map[string]any) (map[string]any, []byte) {
	line, one := wholeNumber(m["line"])
	if !one {
		line = 0
	}
	lines, many := wholeNumbers(m["lines"])
	if !one && !many {
		return m, nil
	}
	rest := make(map[string]any, len(m))
	for k, v := range m {
		rest[k] = v
	}
	out := []byte{0}
	if one {
		out[0] |= hasLine
		out = binary.AppendVarint(out, line)
		delete(rest, "line")
	}
	if many {
		out[0] |= hasLines
		out = binary.AppendUvarint(out, uint64(len(lines)))
		prev := line
		for _, n := range lines {
			out = binary.AppendVarint(out, n-prev)
			prev = n
		}
		delete(rest, "lines")
	}
	return rest, out
}

// unpackLines writes the packed numbers back into the JSON object meta.
func unpackLines(meta string, packed []byte) string {
	if len(packed) == 0 {
		return meta
	}
	flags, b := packed[0], packed[1:]
	varint := func() int64 {
		n, size := binary.Varint(b)
		b = b[max(size, 0):]
		return n
	}
	out := []byte{'{'}
	var prev int64
	if flags&hasLine != 0 {
		prev = varint()
		out = strconv.AppendInt(append(out, `"line":`...), prev, 10)
	}
	if flags&hasLines != 0 {
		if len(out) > 1 {
			out = append(out, ',')
		}
		n, size := binary.Uvarint(b)
		b = b[max(size, 0):]
		out = append(out, `"lines":[`...)
		for i := range n {
			if i > 0 {
				out = append(out, ',')
			}
			prev += varint()
			out = strconv.AppendInt(out, prev, 10)
		}
		out = append(out, ']')
	}
	if len(meta) > len("{}") {
		out = append(append(out, ','), meta[1:]...)
		return string(out)
	}
	return string(append(out, '}'))
}

var deflaters = sync.Pool{New: func() any { w, _ := flate.NewWriter(io.Discard, flate.DefaultCompression); return w }}

func deflate(b []byte) []byte {
	var out bytes.Buffer
	w := deflaters.Get().(*flate.Writer)
	defer deflaters.Put(w)
	w.Reset(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

func inflate(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	return io.ReadAll(flate.NewReader(bytes.NewReader(b)))
}

// inflated keeps the last few file texts: the elements of a file are read
// together.
var inflated struct {
	sync.Mutex
	in, out [8][]byte
	next    int
}

func fileText(data []byte) ([]byte, error) {
	inflated.Lock()
	defer inflated.Unlock()
	for i := range inflated.in {
		if bytes.Equal(inflated.in[i], data) {
			return inflated.out[i], nil
		}
	}
	out, err := inflate(data)
	if err != nil {
		return nil, err
	}
	inflated.in[inflated.next], inflated.out[inflated.next] = bytes.Clone(data), out
	inflated.next = (inflated.next + 1) % len(inflated.in)
	return out, nil
}

// The functions the view reads the content column with: leankg_source, and
// leankg_text in a store from before the git column.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("leankg_text", 3, elementText)
	sqlite.MustRegisterDeterministicScalarFunction("leankg_source", 4, elementText)
	sqlite.MustRegisterDeterministicScalarFunction("leankg_lower", 1, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) {
		s, _ := a[0].(string)
		return strings.ToLower(s), nil
	})
}

// elementText is the content of the element at off, len of the text of a file,
// kept in data: a copy of it, or with a fourth argument, the blob id, the
// operations on that blob, which the reader applies (blobread.go).
func elementText(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) {
	data, _ := a[0].([]byte)
	off, _ := a[1].(int64)
	n, _ := a[2].(int64)
	if len(data) == 0 {
		return "", nil
	}
	text, err := fileText(data)
	if err != nil {
		return "", err
	}
	if len(a) > 3 {
		if oid, _ := a[3].([]byte); oid != nil {
			return blobContent(oid, cutOps(text, int(off), int(n))), nil
		}
	}
	if off < 0 || off+n > int64(len(text)) {
		return "", nil
	}
	out := string(text[off : off+n])
	if strings.HasPrefix(out, blobMark) { // so that no reader takes it for the blob form
		return blobContent(nil, []byte(out)), nil
	}
	return out, nil
}
