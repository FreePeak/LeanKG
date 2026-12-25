package projects

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// TestStatusOfAnUnindexedProjectInASharedStoreIsCold pins that a registered
// project nobody indexed reports cold once another project has created the
// shared store.
//
// The defect: the store file exists, so the project was served, and status
// failed on its missing watermark row with a bare "sql: no rows in result set".
func TestStatusOfAnUnindexedProjectInASharedStoreIsCold(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv(store.StoreLayoutEnv, "")
	t.Setenv(store.StandalonePathEnv, "")
	indexed, unindexed := canonical(t.TempDir()), canonical(t.TempDir())
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: indexed, Engine: store.EngineSQLite, Mode: store.RW})
	if err != nil {
		t.Fatalf("open the shared store: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	r := NewRouter(indexed, Config{ExtraDirs: []string{unindexed}, Mode: store.RW, EngineName: store.EngineSQLite})
	defer func() { _ = r.Close() }()
	p, release, err := r.Open(ctx, unindexed)
	if err != nil {
		t.Fatalf("open the unindexed project: %v", err)
	}
	defer release()
	out, err := p.Engine.Status(ctx)
	if err != nil {
		t.Fatalf("status of an unindexed project: %v", err)
	}
	if out["freshness"] != "cold" || out["elements"] != 0 {
		t.Fatalf("status = freshness %v, elements %v (%T); want cold, 0", out["freshness"], out["elements"], out["elements"])
	}
}
