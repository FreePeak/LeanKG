package store

import (
	"context"
	"slices"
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

// TestElementsInFileOrNameContaining pins the dashboard's find on both engines
// (its name matches the PostgreSQL gate's -run): a part of a name or of a path,
// ignoring case, shortest name first, narrowed and capped. "%" and "_" are
// ordinary characters.
func TestElementsInFileOrNameContaining(t *testing.T) {
	eachEngine(t, func(t *testing.T, b Backend) {
		ctx := context.Background()
		el := func(path, name, kind string) Element {
			return Element{QualifiedName: path + "::" + name, ElementType: kind, Name: name, FilePath: path, LineStart: 1, LineEnd: 2, Language: "go", Content: "text"}
		}
		if err := b.UpsertElements(ctx, []Element{
			el("a/one.go", "saveOrder", "function"),
			el("b/two.go", "SaveOrder", "method"),
			el("a/one.go", "save", "type"),
			el("Orders/main.go", "run", "function"),
			el("c/x.go", "ÉtatCivil", "function"),
			el("c/x.go", "a_b", "function"),
			el("c/x.go", "axb", "function"),
			el("c/x.go", "100%done", "function"),
			el("c/x.go", "1000done", "function"),
		}); err != nil {
			t.Fatalf("UpsertElements: %v", err)
		}
		for _, c := range []struct {
			text, kind, path string
			limit            int
			want             []string
		}{
			{"SAVE", "", "", 10, []string{"save", "saveOrder", "SaveOrder"}},
			{"order", "", "", 10, []string{"run", "saveOrder", "SaveOrder"}},
			{"save", "method", "", 10, []string{"SaveOrder"}},
			{"save", "", "a/", 10, []string{"save", "saveOrder"}},
			{"save", "", "", 2, []string{"save", "saveOrder"}},
			{"état", "", "", 10, []string{"ÉtatCivil"}},
			{"a_b", "", "", 10, []string{"a_b"}},
			{"0%d", "", "", 10, []string{"100%done"}},
			{"save", "", "A/", 10, []string{}},
			{"nothing", "", "", 10, []string{}},
		} {
			got, err := b.ElementsContaining(ctx, c.text, c.kind, c.path, c.limit)
			if err != nil {
				t.Fatalf("%q: %v", c.text, err)
			}
			names := []string{}
			for _, e := range got {
				names = append(names, e.Name)
				if e.Content != "" {
					t.Errorf("%q: %s came with its source text", c.text, e.Name)
				}
			}
			if !slices.Equal(names, c.want) {
				t.Errorf("%q type %q path %q limit %d: %q, want %q", c.text, c.kind, c.path, c.limit, names, c.want)
			}
		}
	})
}
