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
	els, err := s.sweeper.ElementsInFile(ctx, path)
	if err != nil {
		return err
	}
	s.names[path] = true
	for _, e := range els {
		s.names[e.QualifiedName] = true
	}
	return s.Store.DeleteByFile(ctx, path)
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
