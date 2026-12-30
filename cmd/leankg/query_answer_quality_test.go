package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles writes files (repo-relative path -> content) under a fresh dir.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// answerFixture is a small module; every test of the answer shapes reads it.
func answerFixture(t *testing.T) string {
	t.Helper()
	dir := writeFiles(t, map[string]string{
		"go.mod": "module ex\n",
		"cart/cart.go": "package cart\n\n// Total adds the prices of the basket.\nfunc Total(prices []int) int {\n" +
			"\tsum := 0\n\tfor _, p := range prices {\n\t\tsum += round(p)\n\t}\n\treturn sum\n}\n\n" +
			"func round(p int) int { return p }\n",
		"cart/checkout.go":  "package cart\n\nfunc checkout() int { return Total(nil) }\n\nfunc handle() int { return checkout() }\n",
		"cart/cart_test.go": "package cart\n\nimport \"testing\"\n\nfunc TestTotal(t *testing.T) { Total(nil) }\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	return dir
}

// queryOK runs query on dir and returns stdout.
func queryOK(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, stderr, code := runCLI(t, append(append([]string{"query"}, args...), "--project", dir)...)
	if code != 0 {
		t.Fatalf("query %v exit %d: %s", args, code, stderr)
	}
	return out
}

func TestCompactSearchPrintsOneLinePerHit(t *testing.T) {
	dir := answerFixture(t)
	const want = "cart/cart.go:4 Total | func Total(prices []int) int {\n  calls: round\n"
	for _, args := range [][]string{
		{"basket prices", "--action", "search", "--compress"},
		{"Total", "--action", "exact", "--compress"},
		{"Total", "--compress"},
	} {
		if got := queryOK(t, dir, args...); got != want {
			t.Fatalf("query %v = %q, want %q", args, got, want)
		}
	}
}

// openFixture holds the uses that once made no edge and no "possible" line while
// the answer still said complete.
func openFixture(t *testing.T) string {
	t.Helper()
	dir := writeFiles(t, map[string]string{
		"go.mod": "module ex\n",
		"shop/shop.go": `package shop

type A struct{}

func (A) Run() {}

func Helper() {}

func Expr() { A.Run(A{}) }

func PtrExpr() { (*A).Run(&A{}) }

func ExprValue() func(A) { return A.Run }

func Send(a A, ch chan func()) { ch <- a.Run }

var _ = Helper

type Base struct{}

func (Base) Close() {}

type Closer interface {
	Close()
	Name() string
}

type Embeds struct{ Base }

func (Embeds) Name() string { return "" }

func Shut(c Closer) { c.Close() }
`,
		"app/app.go": "package app\n\nimport \"ex/shop\"\n\nvar _ = func() int {\n\tshop.Helper()\n\treturn 0\n}()\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	return dir
}

func TestCompactCallersSeesMethodExpressionsAndValues(t *testing.T) {
	out := queryOK(t, openFixture(t), "shop.A.Run", "--action", "callers", "--compress")
	for _, want := range []string{" Expr calls ", " PtrExpr calls ", " ExprValue references ", " Send references ", ": 4, complete"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}

func TestCompactCallersListsUsesInBlankDeclarations(t *testing.T) {
	out := queryOK(t, openFixture(t), "shop.Helper", "--action", "callers", "--compress")
	for _, want := range []string{"app/app.go:6 possible", "shop/shop.go:17 possible | var _ = Helper", "possible=2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}

func TestCompactCallersListsImplementersByEmbedding(t *testing.T) {
	dir := openFixture(t)
	out := queryOK(t, dir, "shop.Closer", "--action", "callers", "--compress")
	if !strings.Contains(out, " Embeds implements ") {
		t.Fatalf("Embeds gets Close from Base: %q", out)
	}
	out = queryOK(t, dir, "shop.Closer.Close", "--action", "callers", "--compress")
	if !strings.Contains(out, " Base.Close implements ") || !strings.Contains(out, " Shut calls ") {
		t.Fatalf("Base.Close implements Closer.Close through Embeds: %q", out)
	}
	// The call through the interface may reach Base.Close.
	out = queryOK(t, dir, "shop.Base.Close", "--action", "callers", "--compress")
	if !strings.Contains(out, "shop/shop.go:") || strings.Contains(out, "0, complete") {
		t.Fatalf("a call through Closer may reach Base.Close: %q", out)
	}
}

func TestRelationAnswersCarryTheCallSiteLine(t *testing.T) {
	dir := answerFixture(t)
	out := queryOK(t, dir, "cart.round", "--action", "callers", "--compress")
	if want := "cart/cart.go:7 Total calls d1 | sum += round(p)\n"; !strings.HasPrefix(out, want) {
		t.Fatalf("compact = %q, want %q", out, want)
	}
	out = queryOK(t, dir, "cart.round", "--action", "callers")
	if !strings.Contains(out, `cart/cart.go::Total 0.5 | sum += round(p)"`) {
		t.Fatalf("envelope site lines carry the source: %s", out)
	}
}

func TestCallersDepthWalksCallersByLevel(t *testing.T) {
	dir := answerFixture(t)
	out := queryOK(t, dir, "cart.round", "--action", "callers", "--depth", "3", "--compress")
	for _, want := range []string{" Total calls d1 ", " checkout calls d2 ", " handle calls d3 ", " TestTotal calls d2 ", "(depth 3): 4 (1 in tests), complete"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
	out = queryOK(t, dir, "cart.round", "--action", "callers", "--depth", "3", "--scope", "prod", "--compress")
	if strings.Contains(out, "TestTotal") || !strings.Contains(out, "(depth 3, tests left out): 3, complete") {
		t.Fatalf("--scope prod = %q", out)
	}
	out = queryOK(t, dir, "cart.Total", "--action", "callers")
	if !strings.Contains(out, `"total_sites": 2`) || !strings.Contains(out, `"test_sites": 1`) {
		t.Fatalf("test sites are counted apart: %s", out)
	}
	out = queryOK(t, dir, "cart.round", "--action", "callers", "--depth", "2", "--scope", "prod")
	if !strings.Contains(out, `cart/checkout.go:3 cart/checkout.go::checkout d2 | func checkout() int { return Total(nil) }`) || strings.Contains(out, "TestTotal") {
		t.Fatalf("envelope transitive callers = %s", out)
	}
	for _, args := range [][]string{{"--compress"}, nil} {
		_, stderr, code := runCLI(t, append([]string{"query", "cart.Total", "--action", "callees", "--depth", "2", "--project", dir}, args...)...)
		if code == 0 || !strings.Contains(stderr, "direct calls only") {
			t.Fatalf("callees --depth %v: exit %d %q", args, code, stderr)
		}
	}
}

func TestCompactRelationsListsMoreThanThreeCandidates(t *testing.T) {
	src := "package p\n"
	for _, typ := range []string{"A", "B", "C", "D"} {
		src += "\ntype " + typ + " struct{}\n\nfunc (" + typ + ") Close() {}\n"
	}
	dir := writeFiles(t, map[string]string{"go.mod": "module ex\n", "p.go": src})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	out := queryOK(t, dir, "Close", "--action", "callers", "--compress")
	if !strings.HasPrefix(out, "ambiguous: 4 symbols match Close; run one:\n") {
		t.Fatalf("output = %q", out)
	}
}

func TestPathFollowsCallsAndSaysWhenOnlyTheReverseExists(t *testing.T) {
	dir := answerFixture(t)
	out := queryOK(t, dir, "cart.checkout", "--action", "path", "--to", "cart.round")
	if !strings.Contains(out, `"reachable": true`) {
		t.Fatalf("checkout reaches round: %s", out)
	}
	out = queryOK(t, dir, "cart.round", "--action", "path", "--to", "cart.checkout")
	if !strings.Contains(out, `"reachable": false`) || !strings.Contains(out, "only the reverse exists") || !strings.Contains(out, `"reverse_path"`) {
		t.Fatalf("round does not call checkout: %s", out)
	}
}

// An agent types the relation word first; that is the relation, not a search.
func TestQueryReadsALeadingRelationWord(t *testing.T) {
	dir := answerFixture(t)
	for _, q := range []string{"callers round", "Callers cart.round"} {
		out := queryOK(t, dir, q, "--compress")
		if !strings.HasPrefix(out, "cart/cart.go:7 Total calls d1 | sum += round(p)\n") {
			t.Fatalf("%q = %q", q, out)
		}
	}
	for _, q := range []string{"implementers round", "implements round"} {
		if out := queryOK(t, dir, q, "--compress"); !strings.Contains(out, "-- implementers of cart/cart.go::round: 0, ") {
			t.Fatalf("%q = %q", q, out)
		}
	}
	if out := queryOK(t, dir, "path checkout round"); !strings.Contains(out, `"reachable": true`) {
		t.Fatalf("path words = %q", out)
	}
	if out := queryOK(t, dir, "path round", "--compress"); !strings.HasPrefix(out, "for a call path run: leankg query round --action path --to <target>") {
		t.Fatalf("path with one end = %q", out)
	}
	// An unknown rest is an ordinary search.
	if out := queryOK(t, dir, "callers nosuchthing", "--compress"); strings.Contains(out, "callers of") {
		t.Fatalf("unknown symbol = %q", out)
	}
}

// A package not named like its directory is called through a name the import
// path does not give: the call is listed, never dropped under "complete".
func TestCompactCallersListsCallsOfARenamedPackage(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":            "module ex\n",
		"go-tools/tools.go": "package tools\n\nfunc Ping() {}\n",
		"app/app.go":        "package app\n\nimport \"ex/go-tools\"\n\nfunc Use() { tools.Ping() }\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	out := queryOK(t, dir, "Ping", "--action", "callers", "--compress")
	if !strings.Contains(out, "app/app.go:5 Use possible | func Use() { tools.Ping() }") || strings.Contains(out, "complete") {
		t.Fatalf("output = %q", out)
	}
}
