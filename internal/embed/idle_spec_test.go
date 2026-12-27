package embed

import (
	"os"
	"path/filepath"
	"testing"
)

// A model replaced under the same path changes the spec, also when the path is
// given as --flag=path.
func TestSidecarSpecSeesModelInFlagValue(t *testing.T) {
	model := filepath.Join(t.TempDir(), "model.gguf")
	write := func(body string) string {
		if err := os.WriteFile(model, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return sidecarSpec(SidecarConfig{Command: "llama-server", Args: []string{"--model=" + model}})
	}
	if before, after := write("a"), write("replaced"); before == after {
		t.Errorf("spec unchanged after the model was replaced: %s", after)
	}
}
