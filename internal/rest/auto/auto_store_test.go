package auto

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/refresh"
	"github.com/FreePeak/LeanKG/internal/store"
)

type leased struct {
	eng      *core.Engine
	released *atomic.Int32
}

func (l leased) EngineFor(context.Context, string) (*core.Engine, func(), error) {
	return l.eng, func() { l.released.Add(1) }, nil
}
func (leased) MultiProject() bool { return true }

// A pull that names another store does not move what the auto-config refresh of
// a running server writes, and the job keeps its project's store open.
func TestAutoEmbedKeepsTheStoreOfItsServer(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	t.Setenv(store.StandalonePathEnv, "")
	ctx := context.Background()
	dir, other := t.TempDir(), filepath.Join(t.TempDir(), "other.db")
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"docs/a.md": "# Deploy\n\ntext\n", "leankg.yaml": "db:\n  standalone_db_path: " + other + "\n"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	eng := core.New(st, core.Options{ProjectDir: dir})
	defer eng.Close()

	released := new(atomic.Int32)
	orig := embedDebounce
	t.Cleanup(func() { embedDebounce = orig })
	heldInJob := false
	embedDebounce = func(context.Context, time.Duration) bool {
		time.Sleep(50 * time.Millisecond) // the handler has returned
		heldInJob = released.Load() == 0
		return true
	}
	jobs := NewJobs(ctx)
	h := gatedAutoConfig(http.NotFoundHandler(), eng, WithRouter(leased{eng, released}), WithJobs(jobs),
		WithEmbedStart(func(context.Context) (embed.Provider, func(), error) { return nil, func() {}, errors.New("none") }, refresh.EmbedPolicy{}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/auto-config", strings.NewReader(`{"embed_enabled":true}`)))
	jobs.Wait()

	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("the refresh opened the store the repository named: %v (%d %s)", err, w.Code, w.Body)
	}
	if n, err := st.ElementCount(ctx); err != nil || n == 0 {
		t.Errorf("the docs are not in the server's store: %d, %v", n, err)
	}
	if !heldInJob || released.Load() != 1 {
		t.Errorf("lease: held in the job %t, released %d times", heldInJob, released.Load())
	}
}
