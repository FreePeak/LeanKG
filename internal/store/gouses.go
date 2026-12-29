package store

// The Go uses of each file, stored by name, so that a query finds the sites of
// a name without reading the sources. SQLite only: a backend without these
// methods is answered from the files.

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/binary"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// goUsesDDL is the table of migration 23; migration 26 moves its rows into
// use_base, which holds the uses of each name by file, and use_new, which holds
// the files read since (relations.go has the tables).
const goUsesDDL = `CREATE TABLE IF NOT EXISTS go_uses (
	project_id TEXT NOT NULL,
	name       TEXT NOT NULL,
	file       INTEGER NOT NULL,
	data       BLOB NOT NULL,
	PRIMARY KEY (project_id, name, file)
) WITHOUT ROWID`

// embedPrefix starts the name of a row that lists the structs embedding a type
// of that name. No Go identifier holds a colon.
const embedPrefix = "embed:"

// StoresBareUses reports whether the unqualified uses of name are stored. Those
// of a predeclared name (int, nil, len) are a seventh of the table and matter
// only to a function that shadows it, whose callers are read from the sources.
func StoresBareUses(name string) bool { return types.Universe.Lookup(name) == nil }

// GoUse is one use of a name that needs resolving: a bare identifier, an
// imported alias.Name (Import is its path) or an x.Name on a value (Method).
type GoUse struct {
	Name   string
	Import string
	Method bool
	Call   bool // a call site, not a value use
	Line   int
	// The rest is read from the source only and is not stored.
	//
	// Dynamic is a call through a value the declaration holds (a local, a
	// parameter, a returned function): no name to resolve.
	Dynamic bool
	// RecvImport and RecvType name the type of a method's receiver when the
	// source states it with a package: "net/http" and "Client".
	RecvImport, RecvType string
}

// GoEmbed says that the struct type Struct embeds Embedded, "T" or "pkg.T".
type GoEmbed struct{ Struct, Embedded string }

// GoFileUses is what one parsed Go file says, under the content hash of its
// file record.
type GoFileUses struct {
	Path, Hash string
	Uses       []GoUse
	Embeds     []GoEmbed
}

// GoEmbedding is one struct that embeds a type of the asked name, with the
// package qualifier it was written with ("" for the struct's own package).
type GoEmbedding struct{ File, Struct, Qualifier string }

// GoUseStore is the stored Go uses of a project.
type GoUseStore interface {
	// ReplaceGoUses swaps the rows of each file for what it now says.
	ReplaceGoUses(ctx context.Context, files []GoFileUses) error
	// GoUseMarks is the content hash each recorded file was read under.
	GoUseMarks(ctx context.Context) (map[string]string, error)
	// EachGoUse calls visit with every stored use of the names. Nothing is
	// kept, as a common name has many.
	EachGoUse(ctx context.Context, names []string, visit func(file string, u GoUse)) error
	// GoEmbeddings is the structs that embed a type called name.
	GoEmbeddings(ctx context.Context, name string) ([]GoEmbedding, error)
}

// ReplaceGoUses implements GoUseStore.
func (s *Store) ReplaceGoUses(ctx context.Context, files []GoFileUses) error {
	if len(files) == 0 {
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
	for _, f := range files {
		if err := w.putUses(ctx, f); err != nil {
			return err
		}
	}
	if err := s.commit(ctx, w); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// putUses keeps what one file now uses, until a fold takes it into the lists by
// name, and marks the content it was read from.
func (w *graphWriter) putUses(ctx context.Context, f GoFileUses) error {
	file, err := w.str(ctx, f.Path)
	if err != nil {
		return err
	}
	data := encodeByName(goUseRows(f))
	w.used += len(data)
	if _, err := w.ExecContext(ctx, `INSERT INTO use_new (file, pj, data) VALUES (?,?,?)
		ON CONFLICT(file) DO UPDATE SET data = excluded.data`, file, w.pj, data); err != nil {
		return err
	}
	_, err = w.ExecContext(ctx, `INSERT INTO rel_file (id, pj, hash) VALUES (?,?,?)
		ON CONFLICT(id) DO UPDATE SET hash = excluded.hash`, file, w.pj, f.Hash)
	return err
}

// dropUses forgets the uses of one file: its folded ones no longer count.
func (w *graphWriter) dropUses(ctx context.Context, project, path string) error {
	for _, statement := range []string{
		`INSERT INTO use_new (file, pj, data) SELECT id, pj, x'' FROM rel_file WHERE id = ` + fileByPathSQL + ` AND hash IS NOT NULL
			ON CONFLICT(file) DO UPDATE SET data = x''`,
		`UPDATE rel_file SET hash = NULL WHERE id = ` + fileByPathSQL,
		`DELETE FROM rel_file WHERE id = ` + fileByPathSQL + ` AND hash IS NULL AND edges IS NULL`,
	} {
		if _, err := w.ExecContext(ctx, statement, project, path); err != nil {
			return err
		}
	}
	return nil
}

// foldUses moves the uses read since the last fold into the lists by name.
func foldUses(ctx context.Context, w *graphWriter) error {
	type named struct {
		pj   int64
		name string
	}
	read := map[int64]bool{}              // the files whose folded uses no longer count
	added := map[named]map[int64][]byte{} // and what they say now
	err := eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var file, pj int64
		var blob []byte
		if err := rows.Scan(&file, &pj, &blob); err != nil {
			return err
		}
		read[file] = true
		byName, err := decodeByName(blob)
		for name, data := range byName {
			k := named{pj, name}
			if added[k] == nil {
				added[k] = map[int64][]byte{}
			}
			added[k][file] = data
		}
		return err
	}, `SELECT file, pj, data FROM use_new`)
	if err != nil || len(read) == 0 {
		return err
	}
	changed := map[named]map[int64][]byte{}
	err = eachRow(ctx, w.tx.QueryContext, func(rows *sql.Rows) error {
		var k named
		var blob []byte
		if err := rows.Scan(&k.pj, &k.name, &blob); err != nil {
			return err
		}
		byFile, err := decodeByFile(blob)
		if err != nil {
			return err
		}
		n := len(byFile)
		maps.DeleteFunc(byFile, func(file int64, _ []byte) bool { return read[file] })
		if now, ok := added[k]; ok {
			maps.Copy(byFile, now)
			delete(added, k)
		} else if n == len(byFile) {
			return nil
		}
		changed[k] = byFile
		return nil
	}, `SELECT pj, name, data FROM use_base`)
	if err != nil {
		return err
	}
	maps.Copy(changed, added)
	keys := slices.SortedFunc(maps.Keys(changed), func(a, b named) int {
		return cmp.Or(cmp.Compare(a.pj, b.pj), cmp.Compare(a.name, b.name))
	})
	for _, k := range keys {
		if len(changed[k]) == 0 {
			_, err = w.ExecContext(ctx, `DELETE FROM use_base WHERE pj = ? AND name = ?`, k.pj, k.name)
		} else {
			_, err = w.ExecContext(ctx, `INSERT OR REPLACE INTO use_base (pj, name, data) VALUES (?,?,?)`, k.pj, k.name, encodeByFile(changed[k]))
		}
		if err != nil {
			return err
		}
	}
	_, err = w.ExecContext(ctx, `DELETE FROM use_new`)
	return err
}

// Flags of one stored use.
const (
	useMethod = 1 << iota
	useCall
	useImport
)

// goUseRows encodes a file's uses and embeddings as one blob per name. A use is
// its line as a step from the one before, its flags and, when it is qualified,
// the import path. An embedding is a "qualifier struct" line.
func goUseRows(f GoFileUses) map[string][]byte {
	byName := map[string][]GoUse{}
	for _, u := range f.Uses {
		if !u.Dynamic && (u.Method || u.Import != "" || StoresBareUses(u.Name)) {
			byName[u.Name] = append(byName[u.Name], u)
		}
	}
	rows := make(map[string][]byte, len(byName))
	for name, uses := range byName {
		slices.SortFunc(uses, func(a, b GoUse) int {
			if a.Line != b.Line {
				return a.Line - b.Line
			}
			if c := strings.Compare(a.Import, b.Import); c != 0 {
				return c
			}
			return int(useFlags(a)) - int(useFlags(b))
		})
		var data []byte
		last := 0
		for _, u := range slices.CompactFunc(uses, func(a, b GoUse) bool {
			return a.Line == b.Line && a.Import == b.Import && useFlags(a) == useFlags(b)
		}) {
			flags := useFlags(u)
			data = binary.AppendUvarint(data, uint64(u.Line-last))
			data = append(data, flags)
			last = u.Line
			if flags&useImport != 0 {
				data = binary.AppendUvarint(data, uint64(len(u.Import)))
				data = append(data, u.Import...)
			}
		}
		rows[name] = data
	}
	for _, e := range f.Embeds {
		qualifier, name, ok := strings.Cut(e.Embedded, ".")
		if !ok {
			qualifier, name = "", e.Embedded
		}
		key := embedPrefix + name
		rows[key] = append(rows[key], qualifier+" "+e.Struct+"\n"...)
	}
	return rows
}

func useFlags(u GoUse) (flags byte) {
	if u.Method {
		flags |= useMethod
	}
	if u.Call {
		flags |= useCall
	}
	if u.Import != "" {
		flags |= useImport
	}
	return flags
}

func decodeGoUses(name string, data []byte) []GoUse {
	var out []GoUse
	line := 0
	for len(data) > 0 {
		step, n := binary.Uvarint(data)
		if n <= 0 || n >= len(data) {
			break
		}
		flags := data[n]
		data = data[n+1:]
		line += int(step)
		u := GoUse{Name: name, Line: line, Method: flags&useMethod != 0, Call: flags&useCall != 0}
		if flags&useImport != 0 {
			size, m := binary.Uvarint(data)
			if m <= 0 || uint64(len(data)-m) < size {
				break
			}
			u.Import = string(data[m : m+int(size)])
			data = data[m+int(size):]
		}
		out = append(out, u)
	}
	return out
}

// storedRead runs a read of the stored uses. A store that has not been
// migrated has no table, which reads as no rows.
func (s *Store) storedRead(ctx context.Context, visit func(*sql.Rows) error, query string, args ...any) error {
	err := eachRow(ctx, s.read, visit, query, args...)
	if isNoSuchTable(err) {
		return nil
	}
	return err
}

// newUses is the files read since the last fold, each with its uses by name.
func (s *Store) newUses(ctx context.Context) (map[int64]map[string][]byte, error) {
	out := map[int64]map[string][]byte{}
	err := s.storedRead(ctx, func(rows *sql.Rows) error {
		var file int64
		var blob []byte
		if err := rows.Scan(&file, &blob); err != nil {
			return err
		}
		byName, err := decodeByName(blob)
		out[file] = byName
		return err
	}, `SELECT file, data FROM use_new WHERE pj = `+projectSQL, s.project)
	return out, err
}

// usesNamed calls visit with the stored blob of name of every file, by path;
// newer is newUses.
func (s *Store) usesNamed(ctx context.Context, name string, newer map[int64]map[string][]byte, visit func(file string, data []byte)) error {
	byFile := map[int64][]byte{}
	err := s.storedRead(ctx, func(rows *sql.Rows) error {
		var blob sql.RawBytes
		if err := rows.Scan(&blob); err != nil {
			return err
		}
		folded, err := decodeByFile(bytes.Clone(blob))
		for file, data := range folded {
			if _, read := newer[file]; !read {
				byFile[file] = data
			}
		}
		return err
	}, `SELECT data FROM use_base WHERE pj = `+projectSQL+` AND name = ?`, s.project, name)
	if err != nil {
		return err
	}
	for file, byName := range newer {
		if data, ok := byName[name]; ok {
			byFile[file] = data
		}
	}
	if len(byFile) == 0 {
		return nil
	}
	ids := slices.Sorted(maps.Keys(byFile))
	return s.storedRead(ctx, func(rows *sql.Rows) error {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			return err
		}
		visit(path, byFile[id])
		return nil
	}, `SELECT p.id, p.text FROM json_each(?) j CROSS JOIN str p ON p.id = j.value`, idList(ids))
}

// GoUseMarks implements GoUseStore.
func (s *Store) GoUseMarks(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := s.storedRead(ctx, func(rows *sql.Rows) error {
		var path, hash string
		err := rows.Scan(&path, &hash)
		out[path] = hash
		return err
	}, `SELECT p.text, f.hash FROM rel_file f JOIN str p ON p.id = f.id WHERE f.pj = `+projectSQL+` AND f.hash IS NOT NULL`, s.project)
	return out, err
}

// EachGoUse implements GoUseStore.
func (s *Store) EachGoUse(ctx context.Context, names []string, visit func(file string, u GoUse)) error {
	newer, err := s.newUses(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := s.usesNamed(ctx, name, newer, func(file string, data []byte) {
			for _, u := range decodeGoUses(name, data) {
				visit(file, u)
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

// GoEmbeddings implements GoUseStore.
func (s *Store) GoEmbeddings(ctx context.Context, name string) ([]GoEmbedding, error) {
	newer, err := s.newUses(ctx)
	if err != nil {
		return nil, err
	}
	var out []GoEmbedding
	err = s.usesNamed(ctx, embedPrefix+name, newer, func(file string, data []byte) {
		for line := range strings.Lines(string(data)) {
			qualifier, st, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			out = append(out, GoEmbedding{File: file, Struct: st, Qualifier: qualifier})
		}
	})
	return out, err
}
