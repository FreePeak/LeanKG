package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
)

func fileProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func getFileAs(h http.Handler, path string, ac *auth.AuthContext) (int, string) {
	r := httptest.NewRequest(http.MethodGet, "/api/file?path="+path, nil)
	if ac != nil {
		r = r.WithContext(auth.WithAuth(r.Context(), *ac))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestFileRefusesSecretFiles(t *testing.T) {
	t.Setenv("LEANKG_PROJECT_DIRS", "")
	dir := fileProject(t, map[string]string{".env": "PASSWORD=canary-pass\n", ".golangci.yml": "run: {}\n"})
	if err := os.Symlink(".env", filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	h := APIHandler(nil, nil, WithProjectDir(dir))
	for _, path := range []string{".env", "./.env", filepath.Join(dir, ".env"), "notes.md"} {
		if code, body := getFileAs(h, path, nil); code != http.StatusForbidden || strings.Contains(body, "canary-pass") {
			t.Errorf("GET /api/file %q: %d %s, want 403", path, code, body)
		}
	}
	if code, body := getFileAs(h, ".golangci.yml", nil); code != http.StatusOK {
		t.Fatalf("an ordinary dot file must stay readable: %d %s", code, body)
	}
}
