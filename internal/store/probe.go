package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
)

// HoldsIndex reports whether the store of one project holds an index: code, a
// run that did not finish, or the record of one over a folder without code.
func HoldsIndex(ctx context.Context, st interface {
	KV
	ElementPresence(context.Context) (int, error)
}) (bool, error) {
	n, err := st.ElementPresence(ctx)
	if err != nil || n > 0 {
		return n > 0, err
	}
	if incomplete, err := IndexIncomplete(ctx, st); err != nil || incomplete {
		return incomplete, err
	}
	if _, ok, err := RecordedRoot(ctx, st); err != nil || ok {
		return ok, err
	}
	_, ok, err := Head(ctx, st)
	return ok, err
}

// Probe answers "has an index" for many project directories with one read-only
// handle per store file. It opens no project and writes nothing.
type Probe struct {
	engine string
	files  map[string]*Store // by path; nil: there is no store there
}

// NewProbe starts a round of questions to the stores of engine; Close ends it.
func NewProbe(engine string) *Probe { return &Probe{engine: engine, files: map[string]*Store{}} }

// Store is what a reader of projectDir opens, for reading only; nil when there
// is none. The projects of one file share its handle until Close; done releases
// what is projectDir's alone.
func (p *Probe) Store(ctx context.Context, projectDir, pgURL string) (st Backend, done func(), err error) {
	none := func() {}
	switch p.engine {
	case "", EngineSQLite:
	case EnginePostgres:
		pg, err := openPG(ctx, pgURL, projectDir, RO)
		if errors.Is(err, ErrSchemaMissing) {
			return nil, none, nil
		}
		if err != nil {
			return nil, none, err
		}
		return pg, func() { _ = pg.Close() }, nil
	default:
		return nil, none, fmt.Errorf("store: unknown engine %q", p.engine)
	}
	path := SQLitePath(projectDir)
	f, seen := p.files[path]
	if !seen {
		f, err = openSQLiteProject(ctx, path, RO, StandaloneProjectID)
		if errors.Is(err, errOlderLayout) {
			f, err = openOlderLayout(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, none, err
		}
		p.files[path] = f
	}
	if f == nil {
		return nil, none, nil
	}
	return &Store{db: f.db, mode: RO, project: ProjectID(projectDir)}, none, nil
}

// Indexed reports whether the store a reader of projectDir opens holds an index
// of it.
func (p *Probe) Indexed(ctx context.Context, projectDir, pgURL string) (bool, error) {
	st, done, err := p.Store(ctx, projectDir, pgURL)
	if err != nil || st == nil {
		return false, err
	}
	defer done()
	yes, err := HoldsIndex(ctx, st)
	if s, ok := st.(*Store); ok && isNoSuchTable(err) {
		return s.holdsOldRows(ctx)
	}
	return yes, err
}

// openOlderLayout reads a store that openSQLiteProject refuses to.
func openOlderLayout(path string) (*Store, error) {
	db, err := sql.Open(sqliteDriver, "file:"+path+"?_pragma=query_only(ON)")
	if err != nil {
		return nil, err
	}
	return &Store{db: db, mode: RO}, nil
}

// holdsOldRows is Indexed for a schema from before the compact graph, which
// only a run that writes may upgrade.
func (s *Store) holdsOldRows(ctx context.Context) (bool, error) {
	var yes bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM code_elements WHERE project_id IN (?, ''))`, s.project).Scan(&yes)
	if err != nil && strings.Contains(err.Error(), "no such column") { // older than the shared store
		err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM code_elements)`).Scan(&yes)
	}
	if isNoSuchTable(err) {
		return false, nil
	}
	return yes, err
}

// Close closes what the probe read.
func (p *Probe) Close() {
	for _, f := range p.files {
		if f != nil {
			_ = f.Close()
		}
	}
}
