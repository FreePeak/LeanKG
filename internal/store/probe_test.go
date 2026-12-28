package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The probe answers for each project of one shared store, for a store of an
// older schema, and for no store at all, without creating or changing one.
func TestProbeSaysWhichProjectsHaveAnIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	t.Setenv(StandalonePathEnv, path)
	dirs := map[string]string{"code": t.TempDir(), "stopped": t.TempDir(), "registered": t.TempDir()}
	has := func(name string) bool {
		t.Helper()
		p := NewProbe("")
		defer p.Close()
		yes, err := p.Indexed(ctx, dirs[name], "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return yes
	}
	if has("code") {
		t.Fatal("a store that is not there holds an index")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the probe created the store: %v", err)
	}
	for name, dir := range dirs {
		s, err := openSQLiteProject(ctx, path, RW, ProjectID(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		switch name {
		case "code":
			err = s.UpsertElements(ctx, []Element{{QualifiedName: "a.go::A", ElementType: "function", Name: "A", FilePath: "a.go", Language: "go", LineStart: 1, LineEnd: 1}})
		case "stopped":
			err = s.KVSet(ctx, IndexKVNamespace, IncompleteKVKey, "1")
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"code": true, "stopped": true, "registered": false} {
		if got := has(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	// Stores written before the compact schema: an index there is not lost.
	for name, ddl := range map[string]string{
		"with projects":    `CREATE TABLE code_elements (project_id TEXT); INSERT INTO code_elements VALUES ('')`,
		"before projects":  `CREATE TABLE code_elements (name TEXT); INSERT INTO code_elements VALUES ('a')`,
		"holding no table": `CREATE TABLE other (x TEXT)`,
	} {
		path = filepath.Join(t.TempDir(), "old.db")
		t.Setenv(StandalonePathEnv, path)
		db, err := sql.Open(sqliteDriver, path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if got := has("code"); got != (name != "holding no table") {
			t.Errorf("%s: %v", name, got)
		}
	}
}
