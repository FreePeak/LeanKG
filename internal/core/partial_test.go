package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestCallersNotCompleteForPartlyReadFile: a file indexed in part stays doubtful
// for the names it holds, even after its text parses again and until it is
// indexed again; status names it.
func TestCallersNotCompleteForPartlyReadFile(t *testing.T) {
	dir := writeProject(t)
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "half.go"), []byte("package p\n\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("func Target() {}\n")
	if err := os.WriteFile(filepath.Join(dir, "use.go"), []byte("package p\n\nfunc Use() { Target() }\n\nfunc Broken( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := engineAt(t, dir)
	ctx := context.Background()
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	status, err := e.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := status["partial_files"].(map[string]any); got["count"] != 1 {
		t.Fatalf("partial_files = %v, want use.go", status["partial_files"])
	}
	// The working tree is fixed, the index is not.
	if err := os.WriteFile(filepath.Join(dir, "use.go"), []byte("package p\n\nfunc Use() { Target() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := e.Relations(ctx, "callers", "Target", 1, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Unverified {
		t.Fatalf("answer over a partly indexed caller file is not unverified: %+v", res)
	}
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	if res, err = e.Relations(ctx, "callers", "Target", 1, 10, ""); err != nil || res.Unverified {
		t.Fatalf("after reindex: err = %v, unverified = %v", err, res.Unverified)
	}
	if status, err = e.Status(ctx); err != nil || status["partial_files"] != nil {
		t.Fatalf("after reindex: err = %v, partial_files = %v", err, status["partial_files"])
	}
}
