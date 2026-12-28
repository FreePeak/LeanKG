package store

import (
	"context"
	"errors"
	"testing"
)

func TestAFailedVacuumLeavesTheUpgradedStoreOpen(t *testing.T) {
	ctx := context.Background()
	s, _, _ := previousStore(t)
	tries := 0
	full := errors.New("database or disk is full")
	defer func(f func(context.Context, *Store) error) { reclaimVacuum = f }(reclaimVacuum)
	reclaimVacuum = func(context.Context, *Store) error { tries++; return full }
	for range 2 {
		if err := s.Migrate(ctx); err != nil {
			t.Fatalf("open: %v", err)
		}
	}
	if tries != 1 {
		t.Fatalf("%d tries by two opens, want 1", tries)
	}
	answers(t, s)
	if err := s.ReclaimDeferred(ctx); err != nil || tries != 2 {
		t.Fatalf("index run: %v, %d tries", err, tries)
	}
	full = nil
	if err := s.ReclaimDeferred(ctx); err != nil || tries != 3 {
		t.Fatalf("next index run: %v, %d tries", err, tries)
	}
	if err := s.ReclaimDeferred(ctx); err != nil || tries != 3 {
		t.Fatalf("nothing is left to do: %v, %d tries", err, tries)
	}
}
