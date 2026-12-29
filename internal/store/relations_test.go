package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// The relations of a store are kept by the file that states them, and who
// points at a name in lists an edit does not rewrite. Every read must answer as
// if each edge were a row, before and after the lists are folded together.
func TestRelationsAreReadBackThroughEditsAndFolds(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	call := func(from, to string, line int) Relationship {
		return Relationship{Source: from, Target: to, RelType: "calls", Confidence: 1, Metadata: map[string]any{"line": line}}
	}
	callers := func(to string) []string {
		t.Helper()
		rels, err := s.Incoming(ctx, to)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rels {
			out = append(out, fmt.Sprintf("%s>%s:%v", r.Source, r.Target, r.Metadata["line"]))
		}
		return out
	}
	want := func(step, to string, rows ...string) {
		t.Helper()
		if got := callers(to); !slices.Equal(got, append([]string{}, rows...)) {
			t.Fatalf("%s: callers of %s = %v, want %v", step, to, got, rows)
		}
	}
	for _, path := range []string{"a.go", "b.go", "c.go"} {
		if err := s.UpsertElements(ctx, []Element{{QualifiedName: path + "::f", ElementType: "function", Name: "f", FilePath: path, Language: "go"}}); err != nil {
			t.Fatal(err)
		}
	}
	upsert := func(rels ...Relationship) {
		t.Helper()
		if err := s.UpsertRelationships(ctx, rels); err != nil {
			t.Fatal(err)
		}
	}
	upsert(call("b.go::f", "a.go::f", 3), call("c.go::f", "a.go::f", 4), call("c.go::f", "b.go::f", 5))
	want("written", "a.go::f", "b.go::f>a.go::f:3", "c.go::f>a.go::f:4")
	fold := func(step string) {
		t.Helper()
		if err := s.foldAll(ctx); err != nil {
			t.Fatal(step, err)
		}
		var left int
		if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM rel_new) + (SELECT COUNT(*) FROM use_new)`).Scan(&left); err != nil || left != 0 {
			t.Fatalf("%s: %d overlay rows left, %v", step, left, err)
		}
	}
	fold("first fold")
	want("folded", "a.go::f", "b.go::f>a.go::f:3", "c.go::f>a.go::f:4")

	// An edit of c.go moves one call and drops the other: the list of who
	// points at b.go::f still names c.go, and the answer must not.
	if err := s.ReplaceFileRelationships(ctx, "c.go", []string{"calls"}, []Relationship{call("c.go::f", "a.go::f", 9)}); err != nil {
		t.Fatal(err)
	}
	want("edited", "a.go::f", "b.go::f>a.go::f:3", "c.go::f>a.go::f:9")
	want("edited", "b.go::f")
	out, err := s.Outgoing(ctx, "c.go::f")
	if err != nil || len(out) != 1 || out[0].Target != "a.go::f" {
		t.Fatalf("callees of c.go::f = %v, %v", out, err)
	}
	upsert(call("a.go::f", "b.go::f", 1)) // a new pair: the overlay holds it
	want("new pair", "b.go::f", "a.go::f>b.go::f:1")
	fold("second fold")
	want("folded again", "b.go::f", "a.go::f>b.go::f:1")

	if n, err := s.RelationshipCount(ctx); err != nil || n != 3 {
		t.Fatalf("count = %d, %v, want 3", n, err)
	}
	if err := s.DeleteByFile(ctx, "c.go"); err != nil {
		t.Fatal(err)
	}
	want("deleted", "a.go::f", "b.go::f>a.go::f:3")
	all, err := s.RelationshipsAll(ctx, 1)
	if err != nil || len(all) != 1 || all[0].Source != "a.go::f" {
		t.Fatalf("first of all = %v, %v", all, err)
	}
}

// The Go uses of a name come from the folded list, except for a file read again
// or deleted since.
func TestGoUsesAreReadBackThroughEditsAndFolds(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	file := func(path, hash string, lines ...int) GoFileUses {
		f := GoFileUses{Path: path, Hash: hash, Embeds: []GoEmbed{{Struct: "S" + hash, Embedded: "io.Ping"}}}
		for _, l := range lines {
			f.Uses = append(f.Uses, GoUse{Name: "Ping", Method: true, Call: true, Line: l})
		}
		return f
	}
	replace := func(files ...GoFileUses) {
		t.Helper()
		if err := s.ReplaceGoUses(ctx, files); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step string, uses, embeds []string, marks int) {
		t.Helper()
		got := []string{}
		if err := s.EachGoUse(ctx, []string{"Ping", "Absent"}, func(f string, u GoUse) { got = append(got, fmt.Sprintf("%s:%d", f, u.Line)) }); err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		by, err := s.GoEmbeddings(ctx, "Ping")
		if err != nil {
			t.Fatal(err)
		}
		structs := []string{}
		for _, e := range by {
			structs = append(structs, e.File+" "+e.Qualifier+"."+e.Struct)
		}
		slices.Sort(structs)
		m, err := s.GoUseMarks(ctx)
		if err != nil || len(m) != marks || !slices.Equal(got, uses) || !slices.Equal(structs, embeds) {
			t.Fatalf("%s: uses %v, embeddings %v, marks %v (%v)", step, got, structs, m, err)
		}
	}
	replace(file("a.go", "1", 3, 4), file("b.go", "1", 7))
	want("written", []string{"a.go:3", "a.go:4", "b.go:7"}, []string{"a.go io.S1", "b.go io.S1"}, 2)
	if err := s.foldAll(ctx); err != nil {
		t.Fatal(err)
	}
	want("folded", []string{"a.go:3", "a.go:4", "b.go:7"}, []string{"a.go io.S1", "b.go io.S1"}, 2)
	replace(file("a.go", "2", 9))
	want("edited", []string{"a.go:9", "b.go:7"}, []string{"a.go io.S2", "b.go io.S1"}, 2)
	if err := s.DeleteByFile(ctx, "b.go"); err != nil {
		t.Fatal(err)
	}
	want("deleted", []string{"a.go:9"}, []string{"a.go io.S2"}, 1)
	if err := s.foldAll(ctx); err != nil {
		t.Fatal(err)
	}
	want("folded again", []string{"a.go:9"}, []string{"a.go io.S2"}, 1)
}

// ReplaceFiles is DeleteByFile and the upserts of one file in one transaction.
func TestReplaceFileSwapsAllAFileSays(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	says := func(hash, caller, target string, line int) FileWrite {
		q := "a.go::" + caller
		return FileWrite{
			Record:        FileRecord{Path: "a.go", ContentHash: hash},
			Elements:      []Element{{QualifiedName: q, ElementType: "function", Name: caller, FilePath: "a.go", Language: "go", Content: "func " + caller}},
			Relationships: []Relationship{{Source: q, Target: target, RelType: "calls", Confidence: 1, Metadata: map[string]any{"line": line}}},
			Uses:          &GoFileUses{Path: "a.go", Hash: hash, Uses: []GoUse{{Name: "Ping", Method: true, Call: true, Line: line}}},
		}
	}
	for i, f := range []FileWrite{says("h1", "old", "b.go::f", 3), says("h2", "new", "b.go::g", 5)} {
		if err := s.ReplaceFiles(ctx, []FileWrite{f}); err != nil {
			t.Fatal(i, err)
		}
	}
	els, err := s.ElementsInFile(ctx, "a.go")
	if err != nil || len(els) != 1 || els[0].Content != "func new" {
		t.Fatalf("elements = %+v, %v", els, err)
	}
	for target, want := range map[string]int{"b.go::f": 0, "b.go::g": 1} {
		if in, err := s.Incoming(ctx, target); err != nil || len(in) != want {
			t.Fatalf("callers of %s = %+v, %v; want %d", target, in, err, want)
		}
	}
	files, err := s.Files(ctx)
	marks, merr := s.GoUseMarks(ctx)
	if err != nil || merr != nil || len(files) != 1 || files[0].ContentHash != "h2" || marks["a.go"] != "h2" {
		t.Fatalf("records = %+v, marks = %v, %v %v", files, marks, err, merr)
	}
	var lines []int
	if err := s.EachGoUse(ctx, []string{"Ping"}, func(_ string, u GoUse) { lines = append(lines, u.Line) }); err != nil || !slices.Equal(lines, []int{5}) {
		t.Fatalf("uses = %v, %v", lines, err)
	}
}

// A store of the build before kept edges and Go uses as rows: migrating it
// moves them, without an index run.
func TestMigratingEdgeAndUseRowsKeepsThem(t *testing.T) {
	ctx := context.Background()
	all := migrations
	migrations = slices.DeleteFunc(slices.Clone(all), func(m migration) bool { return m.version >= relationsVersion })
	defer func() { migrations = all }()
	s := openTestStore(t)
	if err := s.UpsertElements(ctx, []Element{{QualifiedName: "a.go::f", ElementType: "function", Name: "f", FilePath: "a.go", Language: "go"}}); err != nil {
		t.Fatal(err)
	}
	// The tables as that build had them, with one edge and one use.
	if _, err := s.db.Exec(`
		CREATE TABLE edge (src INTEGER NOT NULL, dst INTEGER NOT NULL, rel INTEGER NOT NULL, pj INTEGER NOT NULL,
			attr INTEGER NOT NULL, lines BLOB, PRIMARY KEY (src, dst, rel)) WITHOUT ROWID;
		INSERT INTO edge_rel (id, rel_type) VALUES (1, 'calls');
		INSERT INTO edge_attr (id, confidence, metadata) VALUES (1, 0.5, '{}');
		INSERT INTO edge SELECT id, id, 1, pj, 1, NULL FROM elem;`); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"": []byte("h1\na.go\nPing"), "Ping": goUseRows(GoFileUses{Uses: []GoUse{{Name: "Ping", Method: true, Line: 7}}})["Ping"]} {
		if _, err := s.db.Exec(`INSERT INTO go_uses (project_id, name, file, data) VALUES (?,?,42,?)`, s.project, name, data); err != nil {
			t.Fatal(err)
		}
	}
	if ro, err := openSQLiteProject(ctx, s.Path(), RO, s.project); err == nil {
		ro.Close()
		t.Error("a read-only open of the row layout answered")
	}
	migrations = all
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	in, err := s.Incoming(ctx, "a.go::f")
	if err != nil || len(in) != 1 || in[0].Source != "a.go::f" || in[0].Confidence != 0.5 {
		t.Fatalf("edges = %+v, %v", in, err)
	}
	var lines []int
	if err := s.EachGoUse(ctx, []string{"Ping"}, func(f string, u GoUse) {
		if f == "a.go" {
			lines = append(lines, u.Line)
		}
	}); err != nil || !slices.Equal(lines, []int{7}) {
		t.Fatalf("uses = %v, %v", lines, err)
	}
	marks, err := s.GoUseMarks(ctx)
	if err != nil || marks["a.go"] != "h1" {
		t.Fatalf("marks = %v, %v", marks, err)
	}
}

// A kill between the conversion and its VACUUM leaves the pages to a later open.
func TestAReclaimCutShortIsDoneByALaterOpen(t *testing.T) {
	ctx := context.Background()
	all := migrations
	migrations = slices.DeleteFunc(slices.Clone(all), func(m migration) bool { return m.version >= relationsVersion })
	defer func() { migrations = all }()
	s := openTestStore(t)
	// Pages the conversion's dropped tables would leave free.
	for _, q := range []string{`CREATE TABLE zz (b BLOB)`, `INSERT INTO zz VALUES (zeroblob(4194304))`, `DROP TABLE zz`} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	// The migration commits and the process ends before it gives pages back.
	for _, m := range migrations {
		if err := s.applyMigration(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	later, err := openSQLiteProject(ctx, s.Path(), RW, s.project)
	if err != nil {
		t.Fatal(err)
	}
	defer later.Close()
	if err := later.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var free, due int
	if err := later.db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
		t.Fatal(err)
	}
	if err := later.db.QueryRow(`PRAGMA user_version`).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if free != 0 || due != 0 {
		t.Fatalf("free pages = %d, reclaim due = %d; want both 0", free, due)
	}
}
