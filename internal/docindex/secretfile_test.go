package docindex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// `import docs` stores a file's text, so it takes no secret-bearing file.
func TestIndexDocsSkipsSecretFiles(t *testing.T) {
	dir, st := setupStore(t)
	for name, body := range map[string]string{"guide.md": "# Guide\n\ntext\n", ".env.local.md": "# Env\n\ncanary-pass\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexDocs(t, st, dir)
	files, err := st.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "guide.md" {
		t.Fatalf("indexed files = %+v, want guide.md only", files)
	}
}
