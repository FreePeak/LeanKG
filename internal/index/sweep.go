package index

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/store"
)

// scopedSweeper is the store that can sweep the orphan edges of some names only.
type scopedSweeper interface {
	ElementsInFile(ctx context.Context, path string) ([]store.Element, error)
	DeleteOrphanRelationshipsAmong(ctx context.Context, names []string, relTypes ...string) (int, error)
}

// sweepScope records every name that can have an orphan edge after an
// incremental run: what it removed, and both ends of every edge it wrote. A
// sweep of the whole store read every edge for a one-file change.
type sweepScope struct {
	Store
	sweeper scopedSweeper
	names   map[string]bool
}

func (s *sweepScope) UpsertRelationships(ctx context.Context, rels []store.Relationship) error {
	s.addEnds(rels)
	return s.Store.UpsertRelationships(ctx, rels)
}

func (s *sweepScope) ReplaceFileRelationships(ctx context.Context, path string, relTypes []string, rels []store.Relationship) error {
	s.addEnds(rels)
	return s.Store.ReplaceFileRelationships(ctx, path, relTypes, rels)
}

func (s *sweepScope) DeleteByFile(ctx context.Context, path string) error {
	if err := s.addRemoved(ctx, path); err != nil {
		return err
	}
	return s.Store.DeleteByFile(ctx, path)
}

// addRemoved records what removing a file's rows takes away.
func (s *sweepScope) addRemoved(ctx context.Context, path string) error {
	els, err := s.sweeper.ElementsInFile(ctx, path)
	if err != nil {
		return err
	}
	s.names[path] = true
	for _, e := range els {
		s.names[e.QualifiedName] = true
	}
	return nil
}

func (s *sweepScope) DeleteFileRecord(ctx context.Context, path string) error {
	s.names[path] = true
	return s.Store.DeleteFileRecord(ctx, path)
}

func (s *sweepScope) addEnds(rels []store.Relationship) {
	for _, r := range rels {
		s.names[r.Source], s.names[r.Target] = true, true
	}
}

// writeFile swaps what st holds for a file for f: in one transaction where the
// store has one, so that an edit writes each of its rows once. Without it the
// uses are left to the caller, and done is false.
func writeFile(ctx context.Context, st Store, f store.FileWrite) (done bool, err error) {
	inner := st
	scope, scoped := st.(*sweepScope)
	if scoped {
		inner = scope.Store
	}
	if r, ok := inner.(store.FileReplacer); ok {
		if scoped {
			if err := scope.addRemoved(ctx, f.Record.Path); err != nil {
				return false, err
			}
			scope.addEnds(f.Relationships)
		}
		return true, r.ReplaceFiles(ctx, []store.FileWrite{f})
	}
	if err := st.DeleteByFile(ctx, f.Record.Path); err != nil {
		return false, err
	}
	if err := st.UpsertElements(ctx, f.Elements); err != nil {
		return false, err
	}
	if err := st.UpsertRelationships(ctx, f.Relationships); err != nil {
		return false, err
	}
	return false, st.UpsertFiles(ctx, []store.FileRecord{f.Record})
}
