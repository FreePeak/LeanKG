package index

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The per-file edge ceiling guards the word heuristic. Go call sites are exact:
// a long file must not lose the calls of its later functions.
func TestGoCallsAreNotCutByThePerFileCeiling(t *testing.T) {
	var src strings.Builder
	src.WriteString("package p\n\nfunc last() {}\n\nfunc busy() {\n")
	var decls strings.Builder
	for i := range maxEdgesPerFile + 1 {
		fmt.Fprintf(&src, "\tf%d()\n", i)
		fmt.Fprintf(&decls, "func f%d() {}\n", i)
	}
	src.WriteString("}\n\nfunc after() { last() }\n")
	st := newParityStore(t)
	index(t, st, writeTree(t, map[string]string{"busy.go": src.String(), "many.go": "package p\n\n" + decls.String()}))

	in, err := st.Incoming(context.Background(), "busy.go::last")
	if err != nil {
		t.Fatal(err)
	}
	if len(in) != 1 {
		t.Fatalf("incoming = %v, want the call from after", in)
	}
}
