package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The refusal of a half-made store keeps its reason where only the coded error
// is read, as when an engine scrubs the errors of the stores it opens.
func TestARefusedStoreKeepsItsReasonThroughScrubbing(t *testing.T) {
	o := store.OpenOptions{ProjectDir: t.TempDir(), DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RO}
	store.StopNoterAt(o)("why-it-stopped")
	_, err := store.OpenBackend(context.Background(), o)
	if err == nil {
		t.Fatal("opened")
	}
	got := (&Engine{projectDir: o.ProjectDir}).scrubPaths(fmt.Errorf("open: %w", err))
	var coded *errs.Error
	if !errors.As(got, &coded) || !strings.Contains(coded.Error(), "why-it-stopped") {
		t.Errorf("the reason is lost: %v", got)
	}
}
