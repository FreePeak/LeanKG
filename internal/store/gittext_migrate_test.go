package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// previousStore is a store as the version before migration 27 left it: a copy of
// the text of every file, and the keyword index with the text last. a.go and
// b.go are recorded under their blobs, plain.go under a hash of its bytes.
func previousStore(t *testing.T) (s *Store, root string, els []Element) {
	t.Helper()
	gittest.SkipWithoutGit(t)
	ctx := context.Background()
	root = t.TempDir()
	files := map[string]string{
		"a.go":     "package a\n\n// Alpha opens the gate.\nfunc Alpha() {\n\topenGate()\n}\n",
		"b.go":     "package a\n\nfunc Beta() {}\n",
		"plain.go": "package a\n\nfunc Plain() {}\n",
	}
	for name, body := range files {
		gittest.WriteFile(t, root, name, body)
	}
	gittest.Git(t, root, "init", "-q")
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-qm", "files")
	s = openTestStore(t)
	els = []Element{
		{QualifiedName: "a.go::Alpha", ElementType: "function", Name: "Alpha", FilePath: "a.go", Language: "go", LineStart: 4, LineEnd: 6,
			Content: "// Alpha opens the gate.\nfunc Alpha() {\n\topenGate()\n}"},
		{QualifiedName: "a.go::odd", ElementType: "function", Name: "odd", FilePath: "a.go", Language: "go", LineStart: 1, LineEnd: 1,
			Content: "not in the file: gate"},
		{QualifiedName: "b.go::Beta", ElementType: "function", Name: "Beta", FilePath: "b.go", Language: "go", LineStart: 3, LineEnd: 3,
			Content: "func Beta() {}"},
		{QualifiedName: "plain.go::Plain", ElementType: "function", Name: "Plain", FilePath: "plain.go", Language: "go", LineStart: 3, LineEnd: 3,
			Content: "func Plain() {}"},
	}
	if err := s.UpsertElements(ctx, els); err != nil {
		t.Fatal(err)
	}
	record := func(path, hash string) FileRecord { return FileRecord{Path: path, ContentHash: hash} }
	oid := func(path string) string { return GitKeyPrefix + gittest.Git(t, root, "rev-parse", "HEAD:"+path) }
	if err := s.UpsertFiles(ctx, []FileRecord{record("a.go", oid("a.go")), record("b.go", oid("b.go")), record("plain.go", "0123")}); err != nil {
		t.Fatal(err)
	}
	if err := s.KVSet(ctx, IndexKVNamespace, RootKVKey, root); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP TABLE elements_fts`,
		`CREATE VIRTUAL TABLE elements_fts USING fts5(name, qualified_name, content, content='', contentless_delete=1)`,
		`DROP VIEW code_elements`,
		elementsView(`leankg_text((SELECT data FROM source_text t WHERE t.file = e.file), e.off, e.len)`),
		`ALTER TABLE source_text DROP COLUMN git`,
		`DELETE FROM schema_migrations WHERE version = 27`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := reindexFTS(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s, root, els
}

// answers is what the store says: every element, and the ranked hits.
func answers(t *testing.T, s *Store) ([]Element, []FuzzyMatch) {
	t.Helper()
	ctx := context.Background()
	els, err := s.Elements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hits, _, err := s.FindFuzzy(ctx, "gate", 10)
	if err != nil || len(hits) != 2 {
		t.Fatalf("FindFuzzy: %v, %d hits", err, len(hits))
	}
	var inFile []Element
	for _, f := range []string{"a.go", "b.go", "plain.go"} {
		got, err := s.ElementsInFile(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		inFile = append(inFile, got...)
	}
	for _, e := range inFile {
		if e.Content == "" {
			t.Fatalf("ElementsInFile: %s is empty", e.QualifiedName)
		}
	}
	return els, hits
}

func queryStrings(t *testing.T, s *Store, q string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

const (
	ftsColumns  = `SELECT name FROM pragma_table_info('elements_fts')`
	textColumns = `SELECT name FROM pragma_table_info('source_text')`
	gitFiles    = `SELECT f.text FROM source_text t JOIN str f ON f.id = t.file WHERE t.git IS NOT NULL ORDER BY 1`
)

func TestMigratingAPreviousStoreKeepsEveryAnswer(t *testing.T) {
	ctx := context.Background()
	s, _, _ := previousStore(t)
	els, hits := answers(t, s) // as a read-only handle of the new binary reads it
	// Pages already free and much other data: what the upgrade frees is a small
	// part of the file, and it is given back all the same.
	for _, q := range []string{
		`CREATE TABLE ballast AS SELECT zeroblob(8 << 20) AS x`,
		`CREATE TABLE dropped AS SELECT zeroblob(1 << 20) AS x`,
		`DROP TABLE dropped`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var free int
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free); err != nil {
		t.Fatal(err)
	}
	if free != 0 {
		t.Fatalf("%d pages of the old layout stay in the file", free)
	}
	if got := queryStrings(t, s, ftsColumns); got[0] != "content" {
		t.Fatalf("keyword columns %v", got)
	}
	if got := queryStrings(t, s, gitFiles); !slices.Equal(got, []string{"a.go", "b.go"}) {
		t.Fatalf("files read from git: %v", got)
	}
	gotEls, gotHits := answers(t, s)
	if !reflect.DeepEqual(gotEls, els) || !reflect.DeepEqual(gotHits, hits) {
		t.Fatalf("answers changed:\n%+v\n%+v\n%+v\n%+v", els, gotEls, hits, gotHits)
	}
}

func TestMigratingKeepsTheTextGitCannotGive(t *testing.T) {
	ctx := context.Background()
	s, root, _ := previousStore(t)
	els, _ := answers(t, s)
	oid := gittest.Git(t, root, "rev-parse", "HEAD:b.go")
	gittest.WriteFile(t, root, "b.go", "package a\n")
	if err := os.Remove(filepath.Join(root, ".git", "objects", oid[:2], oid[2:])); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := queryStrings(t, s, gitFiles); !slices.Equal(got, []string{"a.go"}) {
		t.Fatalf("files read from git: %v", got)
	}
	if got, _ := answers(t, s); !reflect.DeepEqual(got, els) {
		t.Fatalf("answers changed: %+v", got)
	}
}

func TestInterruptedTextMigrationLeavesThePreviousStore(t *testing.T) {
	for name, interrupt := range map[string]func(cancel context.CancelFunc) error{
		"fails at its end": func(context.CancelFunc) error { return errors.New("killed") },
		"cancelled":        func(cancel context.CancelFunc) error { cancel(); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := previousStore(t)
			els, _ := answers(t, s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			apply := migrationAppliers[gitTextVersion]
			migrationAppliers[gitTextVersion] = func(ctx context.Context, tx migrationConn) error {
				if err := interrupt(cancel); err != nil {
					if aerr := apply(ctx, tx); aerr != nil {
						return aerr
					}
					return err
				}
				return apply(ctx, tx)
			}
			defer func() { migrationAppliers[gitTextVersion] = apply }()
			if err := s.Migrate(ctx); err == nil {
				t.Fatal("the interrupted migration reported success")
			}
			migrationAppliers[gitTextVersion] = apply
			if got := queryStrings(t, s, textColumns); slices.Contains(got, "git") {
				t.Fatalf("source_text columns %v", got)
			}
			if got := queryStrings(t, s, ftsColumns); !strings.HasPrefix(got[0], "name") {
				t.Fatalf("keyword columns %v", got)
			}
			if got, _ := answers(t, s); !reflect.DeepEqual(got, els) {
				t.Fatalf("answers changed: %+v", got)
			}
			if err := s.Migrate(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got, _ := answers(t, s); !reflect.DeepEqual(got, els) {
				t.Fatalf("answers changed after the retry: %+v", got)
			}
		})
	}
}
