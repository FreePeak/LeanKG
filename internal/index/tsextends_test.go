package index

import (
	"fmt"
	"testing"
)

func TestExtendsChainIsLinear(t *testing.T) {
	assertLinear(t, 4000, func(n int) func() {
		files := map[string]string{}
		for i := range n {
			files[fmt.Sprintf("c%d.json", i)] = fmt.Sprintf(`{"extends":"./c%d.json","compilerOptions":{"paths":{"@%d/*":["./*"]}}}`, i+1, i)
		}
		p := tsFixture(files)
		p.config("c0.json", map[string]bool{}) // read the files
		return func() {
			if got := p.config("c0.json", map[string]bool{}); len(got) != n {
				t.Fatalf("%d configurations, want %d", len(got), n)
			}
		}
	})
}
