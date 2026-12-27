package store

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestEdgeLinesArePackedAndReadBack(t *testing.T) {
	for _, m := range []map[string]any{
		nil,
		{"line": 12},
		{"line": 12, "lines": []int{12, 9, 400}, "resolution": "name", "test_only": true},
		{"lines": []any{float64(3)}},
		{"line": 1.5, "lines": []any{"x"}},
	} {
		rest, packed := packLines(m)
		got := decodeJSONObject(unpackLines(encodeJSONObject(rest), packed))
		if want := decodeJSONObject(encodeJSONObject(m)); !reflect.DeepEqual(got, want) {
			t.Errorf("%v read back as %v", m, got)
		}
	}
}

// The text of a file is one blob: writing one of its elements again, moving one
// to another file and deleting must leave the others' content as it was.
func TestElementContentSurvivesRewritesOfItsFile(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	el := func(name, file, content string) Element {
		return Element{QualifiedName: "a.go::" + name, ElementType: "function", Name: name, FilePath: file, Language: "go", Content: content}
	}
	write := func(els ...Element) {
		t.Helper()
		if err := s.UpsertElements(ctx, els); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want map[string]string) {
		t.Helper()
		els, err := s.Elements(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, e := range els {
			got[e.QualifiedName] = e.Content
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("contents = %q, want %q", got, want)
		}
	}
	write(el("f", "a.go", "func f() {}"), el("g", "a.go", "func g() {}"), el("e", "a.go", ""))
	write(el("f", "a.go", "func f() { longer() }"))
	check(map[string]string{"a.go::f": "func f() { longer() }", "a.go::g": "func g() {}", "a.go::e": ""})
	write(el("g", "b.go", "func g() {}"))
	write(el("f", "a.go", "func f() {}"))
	check(map[string]string{"a.go::f": "func f() {}", "a.go::g": "func g() {}", "a.go::e": ""})
	if err := s.DeleteByFile(ctx, "a.go"); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{"a.go::g": "func g() {}"})
}

// openOldStore builds a store as the version before the compact graph left it.
func openOldStore(t *testing.T) (string, *Store) {
	t.Helper()
	all := migrations
	migrations = slices.DeleteFunc(slices.Clone(all), func(m migration) bool { return m.version >= 25 })
	defer func() { migrations = all }()
	path := filepath.Join(t.TempDir(), "s.db")
	st, err := openSQLiteProject(context.Background(), path, RW, "p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`
		INSERT INTO code_elements (project_id, qualified_name, element_type, name, file_path, line_start, line_end, language, content, metadata) VALUES
			('p','a.go::f','function','f','a.go',1,2,'go','func f() {}','{}'),
			('p','pkg','package','pkg','pkg',0,0,'go','','{}'),
			('p','a.go::fed','function','fed','a.go',1,2,'go','','{"federation_source":"x"}'),
			('p','doc.md::Intro','doc','Intro','doc.md',1,2,'markdown','# Intro','{}'),
			('p','prd::R1','requirement','R1','prd://x.md',0,0,'markdown','must','{"k":"v"}'),
			('p','git:commit:1','commit','1','',0,0,'','subject','{}');
		INSERT INTO relationships (project_id, source_qualified, target_qualified, rel_type, confidence, metadata) VALUES
			('p','a.go::f','a.go::g','calls',1,'{"line":2}'),
			('p','a.go','dep','imports',1,'{}'),
			('p','prd::R1','a.go::f','implemented_by',0.5,'{"line":7,"why":"said"}');
		INSERT INTO code_files (project_id, path, size, mtime_ns, content_hash, indexed_at) VALUES
			('p','a.go',1,1,'h',''), ('p','doc.md',1,1,'doc:h','');
		INSERT INTO kv (project_id, key, value) VALUES ('p', 'go-lookups' || char(31) || '.', 'q:x'), ('p', 'mine' || char(31) || 'k', 'v');
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		INSERT INTO code_elements (project_id, qualified_name, element_type, name, file_path, line_start, line_end, language, content)
		SELECT 'p', 'b.go::f' || i, 'function', 'f', 'b.go', i, i, 'go', printf('%.200c', 'x') FROM n;
		INSERT INTO code_files (project_id, path, size, mtime_ns, content_hash, indexed_at) VALUES ('p','b.go',1,1,'h','');
	`); err != nil {
		t.Fatal(err)
	}
	if err := st.KnowledgeEntryUpsert(context.Background(), KnowledgeEntry{ID: "k1", Title: "kept", Content: "note"}); err != nil {
		t.Fatal(err)
	}
	return path, st
}

func TestUpgradeToTheCompactGraphKeepsWhatIndexingCannotRebuild(t *testing.T) {
	ctx := context.Background()
	path, st := openOldStore(t)
	if ro, err := openSQLiteProject(ctx, path, RO, "p"); err == nil {
		ro.Close()
		t.Error("a read-only open of the old layout answered")
	}
	// A migration that stops after it has moved the old tables aside leaves
	// the store as it was.
	if _, err := st.db.Exec(`CREATE TABLE edge (blocker)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err == nil {
		t.Fatal("the blocked migration succeeded")
	}
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM code_elements`).Scan(&n); err != nil || n != 3006 {
		t.Fatalf("after an interrupted migration: %d elements, %v", n, err)
	}
	if _, err := st.db.Exec(`DROP TABLE edge`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	els, err := st.Elements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range els {
		got = append(got, e.QualifiedName+"|"+e.Content)
	}
	want := []string{"a.go::fed|", "doc.md::Intro|# Intro", "git:commit:1|subject", "prd::R1|must"}
	if !slices.Equal(got, want) {
		t.Errorf("elements = %q, want %q", got, want)
	}
	rels, err := st.Outgoing(ctx, "prd::R1")
	if err != nil || len(rels) != 1 || rels[0].Target != "a.go::f" || rels[0].Confidence != 0.5 ||
		rels[0].Metadata["line"] != float64(7) || rels[0].Metadata["why"] != "said" {
		t.Errorf("the requirement's edge = %+v, %v", rels, err)
	}
	if n, err := st.RelationshipCount(ctx); err != nil || n != 1 {
		t.Errorf("edges = %d, %v, want the requirement's alone", n, err)
	}
	if hits, _, err := st.FindFuzzy(ctx, "must", 5); err != nil || len(hits) != 1 {
		t.Errorf("keyword hits = %d, %v", len(hits), err)
	}
	files, err := st.Files(ctx)
	if err != nil || len(files) != 1 || files[0].Path != "doc.md" {
		t.Errorf("file records = %+v, %v", files, err)
	}
	if v, ok, err := st.KVGet(ctx, "mine", "k"); err != nil || !ok || v != "v" {
		t.Errorf("own record = %q %v %v", v, ok, err)
	}
	if rebuilding, err := IndexRebuilding(ctx, st); err != nil || !rebuilding {
		t.Errorf("rebuilding = %v, %v", rebuilding, err)
	}
	var free, pages int
	if err := st.db.QueryRow(`SELECT f.freelist_count, p.page_count FROM pragma_freelist_count f, pragma_page_count p`).Scan(&free, &pages); err != nil || free*10 > pages {
		t.Errorf("the upgrade left %d of %d pages free, %v", free, pages, err)
	}
	if entry, ok, err := st.KnowledgeEntryByID(ctx, "k1"); err != nil || !ok || entry.Content != "note" {
		t.Errorf("knowledge entry = %+v, %v", entry, err)
	}
}
