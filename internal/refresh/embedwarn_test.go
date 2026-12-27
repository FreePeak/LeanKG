package refresh

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed"
)

// An ignored "embed": false is reported by the stage that embeds again, once.
func TestEmbedStageWarnsOnceAboutIgnoredEmbedFalse(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".leankg", "config.json"), []byte(`{"setup":"auto","embed":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	start := func(context.Context) (embed.Provider, func(), error) { return nil, nil, context.Canceled }
	for range 2 {
		if _, _, err := EmbedStage(context.Background(), nil, dir, start, "incremental", EmbedPolicy{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Count(logged.String(), `ignoring "embed": false`); got != 1 {
		t.Errorf("warnings = %d, want 1:\n%s", got, logged.String())
	}
}
