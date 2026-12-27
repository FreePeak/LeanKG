package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/web"
)

// shopProject indexes a synthetic Go project and returns its code API.
func shopProject(t *testing.T) (*core.Engine, http.Handler, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	var fan strings.Builder
	fan.WriteString("package orders\n\nfunc Hub() {}\n")
	for i := range 80 {
		fmt.Fprintf(&fan, "\nfunc C%02d() { Hub() }\n", i)
	}
	files := map[string]string{
		"go.mod":                 "module demo/shop\n\ngo 1.22\n",
		"orders/parse.go":        "package orders\n\n// ParseOrder reads a synthetic order.\nfunc ParseOrder(b []byte) string { return decode(b) }\n\nfunc decode(b []byte) string { return string(b) }\n",
		"orders/handler.go":      "package orders\n\n// Create calls ParseOrder.\nfunc Create(b []byte) string { return ParseOrder(b) }\n",
		"orders/handler_test.go": "package orders\n\nimport \"testing\"\n\nfunc TestParse(t *testing.T) { ParseOrder(nil) }\n",
		"orders/fan.go":          fan.String(),
		"cmd/shop/main.go":       "package main\n\nimport \"demo/shop/orders\"\n\nfunc main() { orders.Create(nil) }\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	eng := core.New(st, core.Options{ProjectDir: dir})
	return eng, web.APIHandler(eng, nil, web.WithProjectDir(dir)), dir
}

// envelopeData GETs a code API route and returns its data.
func envelopeData(t *testing.T, h http.Handler, path string, want int) (map[string]any, any) {
	t.Helper()
	rec := do(t, h, http.MethodGet, path, nil, "")
	if rec.Code != want {
		t.Fatalf("%s: %d, want %d: %s", path, rec.Code, want, rec.Body.String())
	}
	var env map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	return env, env["data"]
}

func TestSearchListsUsableHits(t *testing.T) {
	_, h, _ := shopProject(t)
	env, data := envelopeData(t, h, "/api/search?q=ParseOrder", http.StatusOK)
	sameShape(t, "search", contract(t, "search"), any(env))
	first := data.([]any)[0].(map[string]any)
	if first["id"] != "orders/parse.go::ParseOrder" || first["path"] != "orders/parse.go" || first["line"].(float64) != 4 || first["kind"] != "function" {
		t.Errorf("first hit %v", first)
	}
	if _, part := envelopeData(t, h, "/api/search?q=Pars", http.StatusOK); !strings.Contains(fmt.Sprint(part), "ParseOrder") {
		t.Errorf("a partial name finds nothing: %v", part)
	}
	if _, none := envelopeData(t, h, "/api/search?q=", http.StatusOK); len(none.([]any)) != 0 {
		t.Errorf("an empty question lists %v", none)
	}
}

func TestGraphMap(t *testing.T) {
	_, h, _ := shopProject(t)
	const route = "/api/graph/map?symbol="
	focus := url.QueryEscape("orders/parse.go::ParseOrder")
	env, data := envelopeData(t, h, route+focus+"&depth=2", http.StatusOK)
	sameShape(t, "graph_map", contract(t, "graph_map"), any(env))
	m := data.(map[string]any)
	levels := func(m map[string]any) map[string]int {
		out := map[string]int{}
		for _, n := range m["nodes"].([]any) {
			e := n.(map[string]any)
			out[e["name"].(string)] = int(e["level"].(float64))
		}
		return out
	}
	want := map[string]int{"ParseOrder": 0, "Create": -1, "main": -2, "decode": 1}
	if got := levels(m); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("levels %v, want %v", got, want)
	}
	if num(m, "reach", "functions") != 2 || num(m, "reach", "entry_points") != 1 || num(m, "tests_hidden") != 1 {
		t.Errorf("reach %v, tests hidden %v", m["reach"], m["tests_hidden"])
	}
	_, withTests := envelopeData(t, h, route+focus+"&tests=1", http.StatusOK)
	if got := levels(withTests.(map[string]any)); got["TestParse"] != -1 || got["main"] != 0 {
		t.Errorf("one step with tests: %v", got)
	}
	_, hub := envelopeData(t, h, route+"Hub", http.StatusOK)
	fold := hub.(map[string]any)
	if n := len(fold["nodes"].([]any)); n != 60 {
		t.Errorf("nodes = %d, want 60", n)
	}
	folded := fold["folded"].([]any)
	if len(folded) != 1 || num(folded[0], "level") != -1 || num(folded[0], "hidden") != 21 || num(fold, "reach", "functions") != 80 {
		t.Errorf("folded %v reach %v", folded, fold["reach"])
	}
	envelopeData(t, h, route+"NoSuchSymbol", http.StatusNotFound)
	envelopeData(t, h, route+focus+"&depth=4", http.StatusBadRequest)
}

// The file view asks what depends on a file: the callers of its functions.
func TestGraphFile(t *testing.T) {
	_, h, _ := shopProject(t)
	env, data := envelopeData(t, h, "/api/graph/file?path=orders/parse.go", http.StatusOK)
	sameShape(t, "graph_file", contract(t, "graph_file"), any(env))
	got := map[string]int{}
	for _, it := range data.(map[string]any)["impact"].([]any) {
		m := it.(map[string]any)
		got[m["qualified_name"].(string)] = int(m["depth"].(float64))
	}
	want := map[string]int{"orders/handler.go::Create": 1, "cmd/shop/main.go::main": 2}
	if fmt.Sprint(got) != fmt.Sprint(want) || num(data, "tests_hidden") != 1 {
		t.Errorf("impact %v (tests hidden %v), want %v", got, data.(map[string]any)["tests_hidden"], want)
	}
	envelopeData(t, h, "/api/graph/file?path=orders/nope.go", http.StatusNotFound)
	envelopeData(t, h, "/api/graph/file", http.StatusBadRequest)
}
