package store

// The Go uses of each file, stored by name, so that a query finds the sites of
// a name without reading the sources. SQLite only: a backend without these
// methods is answered from the files.

import (
	"context"
	"database/sql"
	"encoding/binary"
	"slices"
	"strings"
)

// goUsesDDL holds one row per (name, file). The row of the empty name marks a
// file as recorded: it keeps the file's content hash and the names it has rows
// for, so that the file's rows go without an index by file.
const goUsesDDL = `CREATE TABLE IF NOT EXISTS go_uses (
	project_id TEXT NOT NULL,
	name       TEXT NOT NULL,
	file       TEXT NOT NULL,
	data       BLOB NOT NULL,
	PRIMARY KEY (project_id, name, file)
) WITHOUT ROWID`

// embedPrefix starts the name of a row that lists the structs embedding a type
// of that name. No Go identifier holds a colon.
const embedPrefix = "embed:"

// GoUse is one use of a name that needs resolving: a bare identifier, an
// imported alias.Name (Import is its path) or an x.Name on a value (Method).
type GoUse struct {
	Name   string
	Import string
	Method bool
	Call   bool // a call site, not a value use
	Line   int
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
	// GoUsesNamed is the uses of the names, by file.
	GoUsesNamed(ctx context.Context, names []string) (map[string][]GoUse, error)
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
	insert, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO go_uses (project_id, name, file, data) VALUES (?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insert.Close()
	for _, f := range files {
		if err := deleteGoUses(ctx, tx, s.project, f.Path); err != nil {
			return err
		}
		rows := goUseRows(f)
		names := make([]string, 0, len(rows))
		for name := range rows {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if _, err := insert.ExecContext(ctx, s.project, name, f.Path, rows[name]); err != nil {
				return err
			}
		}
		mark := strings.Join(append([]string{f.Hash}, names...), "\n")
		if _, err := insert.ExecContext(ctx, s.project, "", f.Path, []byte(mark)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.BumpWatermark(context.WithoutCancel(ctx))
}

// deleteGoUses removes the rows of one file, found through its mark.
func deleteGoUses(ctx context.Context, tx *sql.Tx, project, path string) error {
	var mark []byte
	err := tx.QueryRowContext(ctx, `SELECT data FROM go_uses WHERE project_id = ? AND name = '' AND file = ?`, project, path).Scan(&mark)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	names := strings.Split(string(mark), "\n")
	names[0] = "" // the hash: the mark itself goes under the empty name
	for _, name := range names {
		if _, err := tx.ExecContext(ctx, `DELETE FROM go_uses WHERE project_id = ? AND name = ? AND file = ?`, project, name, path); err != nil {
			return err
		}
	}
	return nil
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
		byName[u.Name] = append(byName[u.Name], u)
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
		for _, u := range slices.Compact(uses) {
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

// goUseRowsNamed runs visit over the rows of one name. A store that has not
// been migrated has no table, which reads as no rows.
func (s *Store) goUseRowsNamed(ctx context.Context, name string, visit func(file string, data []byte)) error {
	rows, err := s.db.QueryContext(ctx, `SELECT file, data FROM go_uses WHERE project_id = ? AND name = ?`, s.project, name)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil
		}
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var file string
		var data []byte
		if err := rows.Scan(&file, &data); err != nil {
			return err
		}
		visit(file, data)
	}
	return rows.Err()
}

// GoUseMarks implements GoUseStore.
func (s *Store) GoUseMarks(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := s.goUseRowsNamed(ctx, "", func(file string, data []byte) {
		hash, _, _ := strings.Cut(string(data), "\n")
		out[file] = strings.Clone(hash)
	})
	return out, err
}

// GoUsesNamed implements GoUseStore.
func (s *Store) GoUsesNamed(ctx context.Context, names []string) (map[string][]GoUse, error) {
	out := map[string][]GoUse{}
	for _, name := range names {
		if err := s.goUseRowsNamed(ctx, name, func(file string, data []byte) {
			out[file] = append(out[file], decodeGoUses(name, data)...)
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GoEmbeddings implements GoUseStore.
func (s *Store) GoEmbeddings(ctx context.Context, name string) ([]GoEmbedding, error) {
	var out []GoEmbedding
	err := s.goUseRowsNamed(ctx, embedPrefix+name, func(file string, data []byte) {
		for line := range strings.Lines(string(data)) {
			qualifier, st, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			out = append(out, GoEmbedding{File: file, Struct: st, Qualifier: qualifier})
		}
	})
	return out, err
}
