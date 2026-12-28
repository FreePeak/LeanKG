package index

import (
	"fmt"
	"strings"
	"testing"
)

// Projects that reference each other form a graph with many paths; each
// configuration is read once, and the first one that matches still wins.
func TestTSConfigReferencesAreFollowedOnce(t *testing.T) {
	const n = 14
	files := map[string]string{"p13/lib/x.ts": "", "p5/lib/x.ts": "", "p0/a.ts": ""}
	for i := range n {
		var refs []string
		for j := range n { // to every other one, so with cycles
			if j != i {
				refs = append(refs, fmt.Sprintf(`{"path":"../p%d"}`, j))
			}
		}
		paths := ""
		if i == 13 || i == 5 {
			paths = `"compilerOptions":{"paths":{"@lib/*":["./lib/*"]}},`
		}
		files[fmt.Sprintf("p%d/tsconfig.json", i)] = fmt.Sprintf(`{%s"references":[%s]}`, paths, strings.Join(refs, ","))
	}
	reads := map[string]int{}
	total := 0
	p := newTSProject(func(rel string) ([]byte, bool) {
		if total++; total > 100000 {
			t.Fatal("the configurations are read again on every path between them")
		}
		src, ok := files[rel]
		if ok && strings.HasSuffix(rel, ".json") {
			reads[rel]++
		}
		return []byte(src), ok
	}, map[string]string{"p13/lib/x.ts": "typescript", "p5/lib/x.ts": "typescript", "p0/a.ts": "typescript"})
	if file, ok := p.alias("p0/a.ts", "@lib/x"); file != "p5/lib/x.ts" || !ok {
		t.Fatalf("alias = %q, %v; want p5/lib/x.ts", file, ok)
	}
	for i := range n {
		p.alias(fmt.Sprintf("p%d/a.ts", i), "@none/x")
	}
	for rel, k := range reads {
		if k > 2 { // once to find it, once to parse it
			t.Errorf("%s was read %d times", rel, k)
		}
	}
}
