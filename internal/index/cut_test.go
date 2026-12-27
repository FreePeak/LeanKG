package index

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// An edge cap drops calls, so the files it cut are listed, and only those.
func TestFilesCutAtAnEdgeCapAreListed(t *testing.T) {
	ctx := context.Background()
	st, dir := openIndexStore(t), t.TempDir()
	calls := func(name string, n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "def %s():\n", name)
		for i := range n {
			fmt.Fprintf(&b, "    target%d()\n", i)
		}
		return b.String() + "\n"
	}
	var many, long strings.Builder
	for i := range maxEdgesPerElement + 1 {
		fmt.Fprintf(&many, "def target%d():\n    pass\n\n", i)
	}
	for i := range maxEdgesPerFile/maxEdgesPerElement + 2 {
		long.WriteString(calls(fmt.Sprintf("long%d", i), maxEdgesPerElement))
	}
	putFiles(t, dir, map[string]string{
		"many.py":  many.String(),
		"busy.py":  calls("busy", maxEdgesPerElement+1),
		"exact.py": calls("exact", maxEdgesPerElement),
		"long.py":  long.String(),
	})
	check := func(step string, want ...string) {
		t.Helper()
		indexTree(t, st, dir)
		got, err := Cut(ctx, st)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: cut = %v, want %v", step, got, want)
		}
	}
	check("first run", "busy.py", "long.py")
	// One row a file: a list in one value was rewritten for every file cut.
	for file, want := range map[string]string{"busy.py": "1", "long.py": "1", "exact.py": ""} {
		if v, _, err := st.KVGet(ctx, "cut", file); err != nil || v != want {
			t.Errorf("row of %s = %q, %v; want %q", file, v, err, want)
		}
	}
	putFiles(t, dir, map[string]string{"busy.py": calls("busy", 2)})
	check("repaired", "long.py")
	// An unchanged sibling is linked again, and can then be cut or whole.
	putFiles(t, dir, map[string]string{"many.py": "def target0():\n    pass\n"})
	check("targets gone")
}
