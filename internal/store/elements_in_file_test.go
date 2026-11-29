package store

import (
	"context"
	"testing"
)

// TestElementsInFile pins the per-file read on both engines (eachEngine skips
// the PostgreSQL leg without LEANKG_TEST_PG_URL): only the named file's
// elements come back, ordered by line_start then qualified_name, and a path
// with no elements is an empty non-nil slice with no error.
func TestElementsInFile(t *testing.T) {
	eachEngine(t, func(t *testing.T, b Backend) {
		ctx := context.Background()
		if err := b.UpsertElements(ctx, []Element{
			{QualifiedName: "a.go::Late", ElementType: "function", Name: "Late", FilePath: "a.go", LineStart: 30, LineEnd: 35, Language: "go"},
			{QualifiedName: "a.go::Zed", ElementType: "function", Name: "Zed", FilePath: "a.go", LineStart: 10, LineEnd: 12, Language: "go"},
			{QualifiedName: "a.go::Alpha", ElementType: "function", Name: "Alpha", FilePath: "a.go", LineStart: 10, LineEnd: 11, Language: "go"},
			{QualifiedName: "b.go::Other", ElementType: "function", Name: "Other", FilePath: "b.go", LineStart: 1, LineEnd: 2, Language: "go"},
		}); err != nil {
			t.Fatalf("UpsertElements: %v", err)
		}

		got, err := b.ElementsInFile(ctx, "a.go")
		if err != nil {
			t.Fatalf("ElementsInFile(a.go): %v", err)
		}
		want := []string{"a.go::Alpha", "a.go::Zed", "a.go::Late"}
		if len(got) != len(want) {
			t.Fatalf("ElementsInFile(a.go) = %d elements; want %d", len(got), len(want))
		}
		for i, qn := range want {
			if got[i].QualifiedName != qn {
				t.Errorf("ElementsInFile(a.go)[%d] = %q; want %q", i, got[i].QualifiedName, qn)
			}
		}

		none, err := b.ElementsInFile(ctx, "missing.go")
		if err != nil || none == nil || len(none) != 0 {
			t.Fatalf("ElementsInFile(missing.go) = %v, %v; want empty non-nil slice and nil error", none, err)
		}
	})
}
