package main

import (
	"strings"
	"testing"
)

func externalFixture(t *testing.T) string {
	t.Helper()
	dir := writeFiles(t, map[string]string{
		"go.mod": "module ex\n\nrequire example.com/lib v1.0.0\n",
		"main.go": `package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"example.com/lib"
)

type server struct{}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {}

type names []string

func (n names) Len() int           { return len(n) }
func (n names) Less(i, j int) bool { return n[i] < n[j] }
func (n names) Swap(i, j int)      { n[i], n[j] = n[j], n[i] }

func main() {
	lib.Greet("a")
	fmt.Println(strings.ToUpper("a"), len("a"), string([]byte("a")))
	f := func() {}
	f()
	sort.Sort(names{})
}

func dial(c *lib.Client) {
	c.Do()
}
`,
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	return dir
}

// "complete" needs every call site resolved or listed: those that leave the
// repository are named, the standard library's counted.
func TestCalleesNameTheCallsThatLeaveTheRepository(t *testing.T) {
	dir := externalFixture(t)
	out := queryOK(t, dir, "main.go::main", "--action", "callees", "--compress")
	note := "external: example.com/lib.Greet (main.go:23); 3 stdlib calls; 1 call through a value (main.go:26)\n"
	if !strings.Contains(out, note) || !strings.Contains(out, ", complete;") {
		t.Fatalf("callees of main = %q, want the line %q", out, note)
	}
	if len(note) > 160 {
		t.Fatalf("the note costs more than 40 tokens: %d bytes", len(note))
	}
	out = queryOK(t, dir, "main.go::dial", "--action", "callees", "--compress")
	if !strings.Contains(out, "external: example.com/lib.Client.Do (main.go:31)\n") {
		t.Fatalf("callees of dial = %q", out)
	}
	out = queryOK(t, dir, "main.go::main", "--action", "callees")
	if !strings.Contains(out, `"external": "external: example.com/lib.Greet (main.go:23)`) {
		t.Fatalf("envelope = %s", out)
	}
}

func TestCallersSayAMethodMayBeCalledFromOutside(t *testing.T) {
	dir := externalFixture(t)
	for seed, iface := range map[string]string{"server.ServeHTTP": "http.Handler", "names.Less": "sort.Interface"} {
		for _, action := range []string{"callers", "impact"} {
			out := queryOK(t, dir, seed, "--action", action, "--compress")
			if want := "may be called from outside the repository: " + iface + "\n"; !strings.Contains(out, want) {
				t.Fatalf("%s %s = %q, want %q", action, seed, out, want)
			}
		}
	}
	if out := queryOK(t, dir, "main.go::main", "--action", "callers", "--compress"); strings.Contains(out, "outside") {
		t.Fatalf("a function satisfies no interface: %q", out)
	}
}

// A file too large to index is not searched, so an answer about a name it holds
// is not complete and says which file.
func TestCallersNameTheFilesTooLargeToIndex(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":   "module ex\n",
		"a/a.go":   "package a\n\nfunc Inverse() {}\n\nfunc Lonely() {}\n",
		"a/gen.go": "package a\n\n// " + strings.Repeat("x", 8<<20) + "\nfunc init() { Inverse() }\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	for _, action := range []string{"callers", "impact"} {
		out := queryOK(t, dir, "a/a.go::Inverse", "--action", action, "--compress")
		if !strings.Contains(out, "not searched, too large to index: a/gen.go\n") || strings.Contains(out, ", complete") {
			t.Fatalf("%s Inverse = %q", action, out)
		}
		out = queryOK(t, dir, "a/a.go::Lonely", "--action", action, "--compress")
		if strings.Contains(out, "not searched") || !strings.Contains(out, ", complete") {
			t.Fatalf("%s Lonely = %q", action, out)
		}
	}
	if out := queryOK(t, dir, "a/a.go::Inverse", "--action", "callers"); !strings.Contains(out, `"not_searched"`) {
		t.Fatalf("envelope = %s", out)
	}
}
