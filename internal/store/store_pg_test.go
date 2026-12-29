// Tests for the PostgreSQL+pgvector backend. Skipped unless LEANKG_TEST_PG_URL
// is set (e.g. postgres://postgres:postgres@localhost:5433/leankg?sslmode=disable
// against a pgvector image). Each test uses its own project dir, and therefore
// its own schema, dropped on cleanup.
package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Compile-time proof: PGStore implements the full Backend contract.
var _ Backend = (*PGStore)(nil)

const pgTestURLEnv = "LEANKG_TEST_PG_URL"

// openPGTest opens a migrated RW store under a unique temp project dir.
func openPGTest(t *testing.T) *PGStore {
	t.Helper()
	return openPGAt(t, t.TempDir())
}

func openPGAt(t *testing.T, dir string) *PGStore {
	t.Helper()
	url := os.Getenv(pgTestURLEnv)
	if url == "" {
		t.Skipf("%s not set; skipping PostgreSQL backend tests", pgTestURLEnv)
	}
	b, err := openPG(context.Background(), url, dir, RW)
	if err != nil {
		t.Fatalf("openPG: %v", err)
	}
	s := b.(*PGStore)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+s.schema+` CASCADE`)
		_ = s.Close()
	})
	return s
}

func TestPGSchemaIsolation(t *testing.T) {
	a := openPGAt(t, t.TempDir())
	b := openPGAt(t, t.TempDir())

	if err := a.UpsertElements(context.Background(), []Element{{
		QualifiedName: "pkg.Alpha", ElementType: "function", Name: "Alpha",
		FilePath: "a.go", Language: "go",
	}}); err != nil {
		t.Fatal(err)
	}

	if n, err := b.ElementCount(context.Background()); err != nil || n != 0 {
		t.Fatalf("b.ElementCount() = %d, %v; want 0", n, err)
	}
	if hits, err := b.FindExact(context.Background(), "Alpha"); err != nil || len(hits) != 0 {
		t.Fatalf("b.FindExact(Alpha) = %d hits, %v; want 0", len(hits), err)
	}
}

func TestPGElementOps(t *testing.T) {
	s := openPGTest(t)

	els := []Element{
		{QualifiedName: "pkg.MyFunc", ElementType: "function", Name: "MyFunc", FilePath: "a.go",
			LineStart: 1, LineEnd: 10, Language: "go", Content: "func MyFunc()", Metadata: map[string]any{"kind": "fn"}},
		{QualifiedName: "pkg.Helper", ElementType: "function", Name: "Helper", FilePath: "a.go",
			LineStart: 12, LineEnd: 20, Language: "go"},
	}
	if err := s.UpsertElements(context.Background(), els); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertRelationships(context.Background(), []Relationship{
		{Source: "pkg.MyFunc", Target: "pkg.Helper", RelType: "calls", Confidence: 0.9, Metadata: map[string]any{"line": 5}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertFiles(context.Background(), []FileRecord{{Path: "a.go", Size: 100, MtimeNS: 5, ContentHash: "h1"}}); err != nil {
		t.Fatal(err)
	}

	// Upsert overwrite: same qualified name is replaced, not duplicated.
	if err := s.UpsertElements(context.Background(), []Element{{
		QualifiedName: "pkg.MyFunc", ElementType: "function", Name: "MyFunc", FilePath: "a.go",
		LineStart: 1, LineEnd: 10, Language: "go", Content: "v2",
	}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ElementCount(context.Background()); err != nil || n != 2 {
		t.Fatalf("ElementCount() = %d, %v; want 2", n, err)
	}

	// FindExact: case-insensitive on name and qualified name.
	hits, err := s.FindExact(context.Background(), "myfunc")
	if err != nil || len(hits) != 1 || hits[0].QualifiedName != "pkg.MyFunc" || hits[0].Content != "v2" {
		t.Fatalf("FindExact(myfunc) = %+v, %v", hits, err)
	}
	hits, err = s.FindExact(context.Background(), "PKG.HELPER")
	if err != nil || len(hits) != 1 || hits[0].Name != "Helper" {
		t.Fatalf("FindExact(PKG.HELPER) = %+v, %v", hits, err)
	}

	// findElementsILIKE (the substring arm behind FindFuzzy): substring over
	// name/qualified_name, shortest name first.
	fz, err := s.findElementsILIKE(context.Background(), "help", 10, ElementFilter{})
	if err != nil || len(fz) != 1 || fz[0].Element.QualifiedName != "pkg.Helper" {
		t.Fatalf("findElementsILIKE(help) = %+v, %v", fz, err)
	}
	if fz[0].Score >= 0 {
		t.Fatalf("findElementsILIKE Score = %v; want negative (divergent -length ranking)", fz[0].Score)
	}
	// FindFuzzy serves the keyword arm and names the arm that answered.
	kw, arm, err := s.FindFuzzy(context.Background(), "help", 10)
	if err != nil || len(kw) != 1 || kw[0].Element.QualifiedName != "pkg.Helper" || arm == "" {
		t.Fatalf("FindFuzzy(help) = %+v, arm %q, %v", kw, arm, err)
	}

	// Relationship reads.
	rels, err := s.Outgoing(context.Background(), "pkg.MyFunc")
	if err != nil || len(rels) != 1 || rels[0].Target != "pkg.Helper" || rels[0].Confidence != 0.9 {
		t.Fatalf("Outgoing = %+v, %v", rels, err)
	}
	rels, err = s.Incoming(context.Background(), "pkg.Helper")
	if err != nil || len(rels) != 1 {
		t.Fatalf("Incoming = %+v, %v", rels, err)
	}
	rels, err = s.RelationshipsAll(context.Background(), 10)
	if err != nil || len(rels) != 1 {
		t.Fatalf("RelationshipsAll = %+v, %v", rels, err)
	}
	if n, err := s.FileCount(context.Background()); err != nil || n != 1 {
		t.Fatalf("FileCount() = %d, %v; want 1", n, err)
	}
	byType, err := s.ElementsByType(context.Background())
	if err != nil || byType["function"] != 2 {
		t.Fatalf("ElementsByType = %+v, %v", byType, err)
	}

	// DeleteByFile removes elements + relationships; the file record stays.
	if err := s.DeleteByFile(context.Background(), "a.go"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ElementCount(context.Background()); n != 0 {
		t.Fatalf("ElementCount after DeleteByFile = %d; want 0", n)
	}
	if n, _ := s.RelationshipCount(context.Background()); n != 0 {
		t.Fatalf("RelationshipCount after DeleteByFile = %d; want 0", n)
	}
	if n, _ := s.FileCount(context.Background()); n != 1 {
		t.Fatalf("FileCount after DeleteByFile = %d; want 1", n)
	}

	// DeleteFileRecord removes the code_files row.
	if err := s.DeleteFileRecord(context.Background(), "a.go"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.FileCount(context.Background()); n != 0 {
		t.Fatalf("FileCount after DeleteFileRecord = %d; want 0", n)
	}
}

// TestPGFileSourcedEdgeSurvivesOrphanPurge mirrors the SQLite test: a file
// path is a live endpoint while its code_files row exists (gated on
// LEANKG_TEST_PG_URL).
func TestPGFileSourcedEdgeSurvivesOrphanPurge(t *testing.T) {
	s := openPGTest(t)
	ctx := context.Background()
	if err := s.UpsertElements(ctx, []Element{
		{QualifiedName: "Sync.kt::WorkManager:SyncWorker", ElementType: "workmanager_worker", Name: "SyncWorker", FilePath: "Sync.kt", Language: "kotlin"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertFiles(ctx, []FileRecord{{Path: "Sync.kt", Size: 1, MtimeNS: 1, ContentHash: "h"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertRelationships(ctx, []Relationship{
		{Source: "Sync.kt", Target: "Sync.kt::WorkManager:SyncWorker", RelType: "workmanager_works_on"},
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteOrphanRelationships(ctx); err != nil || n != 0 {
		t.Fatalf("gc with the file present purged %d edges (err %v), want 0", n, err)
	}
	if err := s.DeleteFileRecord(ctx, "Sync.kt"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteOrphanRelationships(ctx); err != nil || n != 1 {
		t.Fatalf("gc after the file record went purged %d edges (err %v), want 1", n, err)
	}
}

// TestPGOrphanPurges exercises both gc purges against the real PostgreSQL
// backend (gated on LEANKG_TEST_PG_URL): the DeleteOrphanRelationships that
// #409 merged without a PG mirror, and the new per-model DeleteOrphanVectors.
func TestPGOrphanPurges(t *testing.T) {
	s := openPGTest(t)
	if err := s.UpsertElements(context.Background(), []Element{
		{QualifiedName: "a.A", ElementType: "function", Name: "A", FilePath: "a.go", Language: "go"},
		{QualifiedName: "b.B", ElementType: "function", Name: "B", FilePath: "b.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertRelationships(context.Background(), []Relationship{
		{Source: "b.B", Target: "a.A", RelType: "calls"}, // into a.go: dangles after delete
		{Source: "b.B", Target: "b.B", RelType: "uses"},  // fully live: survives
	}); err != nil {
		t.Fatal(err)
	}
	st := ModelStamp{ModelID: "pg-purge-model", Revision: "r", Dimensions: 4, Distance: "cosine", Provider: "unit"}
	if err := s.WriteStamp(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertVectors(context.Background(), st.ModelID, []VectorRow{
		{QualifiedName: "a.A", Vec: []float32{1, 0, 0, 0}},
		{QualifiedName: "b.B", Vec: []float32{0, 1, 0, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByFile(context.Background(), "a.go"); err != nil {
		t.Fatal(err) // drops a.A + its edges; b.B->a.A and a.A's vector dangle
	}

	ne, err := s.DeleteOrphanRelationships(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ne != 1 {
		t.Fatalf("orphan edges purged = %d, want 1", ne)
	}
	nv, err := s.DeleteOrphanVectors(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if nv != 1 {
		t.Fatalf("orphan vectors purged = %d, want 1", nv)
	}
	// The live survivor rows are untouched.
	if n, _ := s.VectorCount(context.Background(), st.ModelID); n != 1 {
		t.Fatalf("VectorCount after purge = %d, want 1 (live b.B kept)", n)
	}
	if rels, _ := s.Outgoing(context.Background(), "b.B"); len(rels) != 1 || rels[0].Target != "b.B" {
		t.Fatalf("live edge lost: %+v", rels)
	}
	// Idempotent: a second pass finds nothing.
	if n, _ := s.DeleteOrphanVectors(context.Background()); n != 0 {
		t.Fatalf("second vector purge = %d, want 0", n)
	}
}

func TestPGWatermarkBumps(t *testing.T) {
	s := openPGTest(t)

	seq0, at0, err := s.Watermark(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if seq0 != 0 || at0 != 0 {
		t.Fatalf("fresh watermark = (%d, %d); want (0, 0)", seq0, at0)
	}
	if err := s.UpsertElements(context.Background(), []Element{{
		QualifiedName: "pkg.X", ElementType: "function", Name: "X", FilePath: "x.go", Language: "go",
	}}); err != nil {
		t.Fatal(err)
	}
	seq1, _, err := s.Watermark(context.Background())
	if err != nil || seq1 != seq0+1 {
		t.Fatalf("seq after UpsertElements = %d, %v; want %d", seq1, err, seq0+1)
	}
	if err := s.KVSet(context.Background(), "ns", "k", "v"); err != nil {
		t.Fatal(err)
	}
	seq2, _, err := s.Watermark(context.Background())
	if err != nil || seq2 != seq1+1 {
		t.Fatalf("seq after KVSet = %d, %v; want %d", seq2, err, seq1+1)
	}
}

func TestPGDeleteRows(t *testing.T) {
	checkDeleteRows(t, openPGTest(t))
}

func TestPGReplaceFileRelationships(t *testing.T) {
	checkReplaceFileRelationships(t, openPGTest(t))
}

func TestPGStampsAndVectors(t *testing.T) {
	s := openPGTest(t)

	if err := s.UpsertElements(context.Background(), []Element{
		{QualifiedName: "pkg.Alpha", ElementType: "function", Name: "Alpha", FilePath: "a.go", Language: "go"},
		{QualifiedName: "pkg.Beta", ElementType: "function", Name: "Beta", FilePath: "b.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}

	st := ModelStamp{ModelID: "test-model-7B", Revision: "abc123", Dimensions: 4, Distance: "cosine", Provider: "unit"}
	if err := s.WriteStamp(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	got, err := s.Stamp(context.Background(), "test-model-7B")
	if err != nil || got == nil || *got != st {
		t.Fatalf("Stamp() = %+v, %v; want %+v", got, err, st)
	}
	stamps, err := s.Stamps(context.Background())
	if err != nil || len(stamps) != 1 || stamps[0] != st {
		t.Fatalf("Stamps() = %+v, %v", stamps, err)
	}

	// Per-model tables physically exist.
	san := sanitizeModelID(st.ModelID)
	var reg *string
	if err := s.pool.QueryRow(context.Background(),
		`SELECT to_regclass($1)::text`, s.schema+".embedding_vectors_"+san).Scan(&reg); err != nil {
		t.Fatal(err)
	}
	if reg == nil {
		t.Fatalf("per-model vector table was not created (to_regclass nil for %s)", san)
	}

	// Alpha's vector ≡ query → similarity 1; Beta orthogonal; one orphan.
	if err := s.UpsertVectors(context.Background(), st.ModelID, []VectorRow{
		{QualifiedName: "pkg.Alpha", Vec: []float32{1, 0, 0, 0}},
		{QualifiedName: "pkg.Beta", Vec: []float32{0, 1, 0, 0}},
		{QualifiedName: "doc/blob", Vec: []float32{0.9, 0.1, 0, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.VectorCount(context.Background(), st.ModelID); err != nil || n != 3 {
		t.Fatalf("VectorCount = %d, %v; want 3", n, err)
	}

	hits, err := s.SearchVectors(context.Background(), VectorQuery{ModelID: st.ModelID, Vec: []float32{1, 0, 0, 0}, K: 1})
	if err != nil || len(hits) != 1 {
		t.Fatalf("SearchVectors = %+v, %v", hits, err)
	}
	if hits[0].Element.QualifiedName != "pkg.Alpha" || hits[0].Similarity < 0.999 {
		t.Fatalf("top hit = %+v; want pkg.Alpha with sim≈1", hits[0])
	}
	if hits[0].Element.ElementType != "function" || hits[0].Element.Name != "Alpha" {
		t.Fatalf("hydration failed: %+v", hits[0].Element)
	}

	covered, orphans, err := s.VectorCoverage(context.Background(), st.ModelID)
	if err != nil || covered != 2 || orphans != 1 {
		t.Fatalf("VectorCoverage = (%d, %d), %v; want (2, 1)", covered, orphans, err)
	}

	if err := s.SetEmbeddingStates(context.Background(), st.ModelID, map[string]string{"pkg.Alpha": "h1"}); err != nil {
		t.Fatal(err)
	}
	states, err := s.EmbeddingStateMap(context.Background(), st.ModelID)
	if err != nil || states["pkg.Alpha"] != "h1" {
		t.Fatalf("EmbeddingStateMap = %+v, %v", states, err)
	}

	if err := s.ClearVectors(context.Background(), st.ModelID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.VectorCount(context.Background(), st.ModelID); n != 0 {
		t.Fatalf("VectorCount after ClearVectors = %d; want 0", n)
	}
	if states, _ := s.EmbeddingStateMap(context.Background(), st.ModelID); len(states) != 0 {
		t.Fatalf("EmbeddingStateMap after ClearVectors = %+v; want empty", states)
	}
	covered, orphans, _ = s.VectorCoverage(context.Background(), st.ModelID)
	if covered != 0 || orphans != 0 {
		t.Fatalf("VectorCoverage after ClearVectors = (%d, %d); want (0, 0)", covered, orphans)
	}
}

func TestPGKVAndInventory(t *testing.T) {
	s := openPGTest(t)

	if err := s.KVSet(context.Background(), "ontology", "cat", "a"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := s.KVGet(context.Background(), "ontology", "cat"); err != nil || !ok || v != "a" {
		t.Fatalf("KVGet = (%q, %v, %v)", v, ok, err)
	}
	// Namespaces are independent.
	if _, ok, err := s.KVGet(context.Background(), "other", "cat"); err != nil || ok {
		t.Fatalf("KVGet(other, cat) = (_, %v, %v); want not-found", ok, err)
	}
	if err := s.KVSet(context.Background(), "ontology", "cat", "b"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := s.KVGet(context.Background(), "ontology", "cat"); v != "b" {
		t.Fatalf("KVGet after overwrite = %q; want b", v)
	}
	if _, ok, _ := s.KVGet(context.Background(), "ontology", "missing"); ok {
		t.Fatal("KVGet(missing) reported found")
	}

	// Inventory round-trip: pins the watermark seq at compute time.
	if _, err := s.LoadInventory(context.Background()); err != nil {
		t.Fatal(err)
	}
	seq, _, _ := s.Watermark(context.Background())
	if err := s.UpsertElements(context.Background(), []Element{{
		QualifiedName: "pkg.X", ElementType: "function", Name: "X", FilePath: "x.go", Language: "go",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveInventory(context.Background(), Inventory{TotalElements: 1, TotalFiles: 0, TotalRelationships: 0,
		ElementsByType: map[string]int{"function": 1}}); err != nil {
		t.Fatal(err)
	}
	inv, err := s.LoadInventory(context.Background())
	if err != nil || inv == nil {
		t.Fatalf("LoadInventory = %+v, %v", inv, err)
	}
	if inv.TotalElements != 1 || inv.ElementsByType["function"] != 1 {
		t.Fatalf("inventory payload mismatch: %+v", inv)
	}
	wantSeq, _, _ := s.Watermark(context.Background())
	if inv.LastInventorySeq != wantSeq {
		t.Fatalf("LastInventorySeq = %d; want current watermark %d", inv.LastInventorySeq, wantSeq)
	}
	if inv.ComputedAt == 0 || inv.LastInventorySeq == seq {
		t.Fatalf("inventory not taken after the write: %+v (pre-write seq %d)", inv, seq)
	}
}

func TestPGAudit(t *testing.T) {
	s := openPGTest(t)

	prev := ""
	for i := 1; i <= 3; i++ {
		e := &AuditEntry{Actor: "test", Action: "index", Target: "proj", Details: map[string]any{"files": i}}
		if err := s.AppendAudit(context.Background(), e); err != nil {
			t.Fatal(err)
		}
		if e.Seq != int64(i) || e.Hash == "" || e.PrevHash != prev {
			t.Fatalf("entry %d: seq=%d hash=%q prev=%q wantPrev=%q", i, e.Seq, e.Hash, e.PrevHash, prev)
		}
		prev = e.Hash
	}

	tail, err := s.AuditTail(context.Background(), 2)
	if err != nil || len(tail) != 2 {
		t.Fatalf("AuditTail(2) = %+v, %v", tail, err)
	}
	if tail[0].Seq != 2 || tail[1].Seq != 3 {
		t.Fatalf("AuditTail order = [%d, %d]; want ascending [2, 3]", tail[0].Seq, tail[1].Seq)
	}
	if tail[1].Details["files"] != float64(3) {
		t.Fatalf("details not round-tripped: %+v", tail[1].Details)
	}

	ok, brokenAt, err := s.VerifyAuditChain(context.Background())
	if err != nil || !ok || brokenAt != 0 {
		t.Fatalf("VerifyAuditChain = (%v, %d, %v); want (true, 0, nil)", ok, brokenAt, err)
	}

	// Tamper with the middle record → chain verification breaks exactly there.
	if _, err := s.pool.Exec(context.Background(), `UPDATE audit_ledger SET target = 'evil' WHERE seq = 2`); err != nil {
		t.Fatal(err)
	}
	ok, brokenAt, err = s.VerifyAuditChain(context.Background())
	if err != nil || ok || brokenAt != 2 {
		t.Fatalf("VerifyAuditChain after tamper = (%v, %d, %v); want (false, 2, nil)", ok, brokenAt, err)
	}
}

func TestPGReadOnly(t *testing.T) {
	url := os.Getenv(pgTestURLEnv)
	if url == "" {
		t.Skipf("%s not set; skipping PostgreSQL backend tests", pgTestURLEnv)
	}
	dir := t.TempDir()
	rw, err := openPG(context.Background(), url, dir, RW)
	if err != nil {
		t.Fatal(err)
	}
	rwS := rw.(*PGStore)
	if err := rw.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := rw.KVSet(context.Background(), "t", "ro", "1"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = rwS.pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+rwS.schema+` CASCADE`)
		_ = rw.Close()
	})

	roB, err := openPG(context.Background(), url, dir, RO)
	if err != nil {
		t.Fatalf("RO open of existing store: %v", err)
	}
	ro := roB.(*PGStore)
	defer ro.Close()

	// Migrate in RO errors (sqlite parity).
	if err := ro.Migrate(context.Background()); err == nil {
		t.Fatal("Migrate in RO mode succeeded; want error")
	}

	// Writes are rejected by the server (default_transaction_read_only).
	if err := ro.KVSet(context.Background(), "t", "x", "y"); err == nil {
		t.Fatal("KVSet in RO succeeded; want error")
	}
	if err := ro.UpsertElements(context.Background(), []Element{{
		QualifiedName: "pkg.R", ElementType: "function", Name: "R", FilePath: "r.go", Language: "go",
	}}); err == nil {
		t.Fatal("UpsertElements in RO succeeded; want error")
	}
	if err := ro.AppendAudit(context.Background(), &AuditEntry{Actor: "ro", Action: "nope"}); err == nil {
		t.Fatal("AppendAudit in RO succeeded; want error")
	}

	// Reads work; bump is a silent no-op (sqlite parity).
	if err := ro.BumpWatermark(context.Background()); err != nil {
		t.Fatalf("BumpWatermark in RO: %v", err)
	}
	seq, _, err := ro.Watermark(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rwSeq, _, err := rw.Watermark(context.Background())
	if err != nil || rwSeq != seq {
		t.Fatalf("RO watermark %d vs RW %d, %v", seq, rwSeq, err)
	}

	// RO open of a missing schema errors (sqlite missing-store parity).
	if _, err := openPG(context.Background(), url, t.TempDir(), RO); err == nil {
		t.Fatal("RO open of missing schema succeeded; want error")
	}
}

func TestPGMigrateIdempotent(t *testing.T) {
	s := openPGTest(t)

	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(pgMigrations) {
		t.Fatalf("schema_migrations rows = %d; want %d", n, len(pgMigrations))
	}
}

func TestPGEmbedRuns(t *testing.T) {
	s := openPGTest(t)

	if r, err := s.LastEmbedRunAny(context.Background()); err != nil || r != nil {
		t.Fatalf("LastEmbedRunAny on empty store = %+v, %v; want nil", r, err)
	}
	if r, err := s.LastEmbedRun(context.Background(), "m1"); err != nil || r != nil {
		t.Fatalf("LastEmbedRun on empty store = %+v, %v; want nil", r, err)
	}

	id, err := s.StartEmbedRun(context.Background(), "m1", "full", 5)
	if err != nil || id == 0 {
		t.Fatalf("StartEmbedRun = %d, %v", id, err)
	}
	if err := s.FinishEmbedRun(context.Background(), id, "done", 4, 1, 0, 2, 3); err != nil {
		t.Fatal(err)
	}

	r, err := s.LastEmbedRunAny(context.Background())
	if err != nil || r == nil {
		t.Fatalf("LastEmbedRunAny = %+v, %v", r, err)
	}
	if r.ID != id || r.ModelID != "m1" || r.Mode != "full" || r.Status != "done" ||
		r.Dirty != 5 || r.Embedded != 4 || r.Skipped != 1 || r.Truncations != 2 || r.Orphans != 3 {
		t.Fatalf("run record mismatch: %+v", r)
	}
	if r.StartedAt == "" || r.FinishedAt == nil || *r.FinishedAt == "" {
		t.Fatalf("timestamps not recorded: started=%q finished=%v", r.StartedAt, r.FinishedAt)
	}
	if r2, err := s.LastEmbedRun(context.Background(), "m1"); err != nil || r2 == nil || r2.ID != id {
		t.Fatalf("LastEmbedRun = %+v, %v", r2, err)
	}
	if r3, err := s.LastEmbedRun(context.Background(), "other"); err != nil || r3 != nil {
		t.Fatalf("LastEmbedRun(other) = %+v, %v; want nil", r3, err)
	}
}

// Guards against accidental regressions in error semantics: pgx.ErrNoRows
// must never leak out of the nil-able readers.
func TestPGNilReadersUseSentinel(t *testing.T) {
	s := openPGTest(t)

	if _, _, err := s.Watermark(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stamp(context.Background(), "none"); err != nil {
		t.Fatal(err)
	}
	// Vector ops on a never-stamped model produce a missing-table error (the
	// sqlite twin would return empty instead) — this is the documented PG
	// divergence: per-model tables only exist after WriteStamp.
	_, err := s.VectorCount(context.Background(), "never-stamped")
	if err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("VectorCount on missing model tables = %v; want a defined-table error", err)
	}
}

// TestPGStampTextCapRoundTrip mirrors TestStampTextCapRoundTrip onto
// PostgreSQL (migration 017): the recorded cap persists, an upsert replaces
// it, and a legacy row that never wrote the column reads back as 0.
func TestPGStampTextCapRoundTrip(t *testing.T) {
	s := openPGTest(t)
	want := ModelStamp{
		ModelID: "pg-cap-model", Revision: "r1", Dimensions: 4, Distance: "cosine",
		Provider: "local", TextCap: 8000,
	}
	if err := s.WriteStamp(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Stamp(context.Background(), want.ModelID)
	if err != nil || got == nil || got.TextCap != 8000 {
		t.Fatalf("Stamp() = %+v, %v; want TextCap 8000", got, err)
	}

	want.TextCap = 4000
	if err := s.WriteStamp(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if got, err = s.Stamp(context.Background(), want.ModelID); err != nil || got == nil || got.TextCap != 4000 {
		t.Fatalf("upsert must replace TextCap: %+v, %v; want 4000", got, err)
	}

	if _, err := s.pool.Exec(context.Background(), `INSERT INTO emb_stamp (model_id, revision, dimensions, distance, provider)
		VALUES ('pg-cap-legacy', 'old', 8, 'cosine', 'local')`); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.Stamp(context.Background(), "pg-cap-legacy")
	if err != nil || legacy == nil || legacy.TextCap != 0 {
		t.Fatalf("legacy stamp = %+v, %v; want TextCap 0 (not recorded)", legacy, err)
	}
}

// TestPGStampIdentityAndPerFileReplace mirrors the sqlite pins onto the
// PostgreSQL backend (issue #279): the chunker version and prefix pair
// round-trip through emb_stamp, and ReplaceFileVectors commits one file's
// vectors and embedding_state rows in a single transaction — a failed batch
// must leave NEITHER half behind.
func TestPGStampIdentityAndPerFileReplace(t *testing.T) {
	s := openPGTest(t)
	if err := s.UpsertElements(context.Background(), []Element{
		{QualifiedName: "unit/a.go::f1", ElementType: "function", Name: "f1", FilePath: "unit/a.go", Language: "go"},
		{QualifiedName: "unit/a.go::f2", ElementType: "function", Name: "f2", FilePath: "unit/a.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}
	want := ModelStamp{
		ModelID: "unit-model", Revision: "deadbeef", Dimensions: 4, Distance: "cosine",
		Provider: "openai", ChunkerVersion: 2, QueryPrefix: "q: ", DocumentPrefix: "d: ",
	}
	if err := s.WriteStamp(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Stamp(context.Background(), want.ModelID)
	if err != nil || got == nil || *got != want {
		t.Fatalf("Stamp() = %+v, %v; want %+v", got, err, want)
	}

	rows := []VectorRow{
		{QualifiedName: "unit/a.go::f1", Vec: []float32{1, 0, 0, 0}},
		{QualifiedName: "unit/a.go::f2", Vec: []float32{0, 1, 0, 0}},
	}
	if err := s.ReplaceFileVectors(context.Background(), want.ModelID, rows, map[string]string{
		"unit/a.go::f1": "h1", "unit/a.go::f2": "h2",
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.VectorCount(context.Background(), want.ModelID); err != nil || n != 2 {
		t.Fatalf("VectorCount = %d, %v; want 2", n, err)
	}
	if st, err := s.EmbeddingStateMap(context.Background(), want.ModelID); err != nil || st["unit/a.go::f1"] != "h1" || st["unit/a.go::f2"] != "h2" {
		t.Fatalf("state map = %+v, %v", st, err)
	}

	// Replace one element: same count, new vector wins, state re-stamped.
	if err := s.ReplaceFileVectors(context.Background(), want.ModelID,
		[]VectorRow{{QualifiedName: "unit/a.go::f1", Vec: []float32{0, 0, 0, 1}}},
		map[string]string{"unit/a.go::f1": "h1b"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.VectorCount(context.Background(), want.ModelID); n != 2 {
		t.Fatalf("VectorCount after replace = %d, want 2 (no duplicate)", n)
	}
	hits, err := s.SearchVectors(context.Background(), VectorQuery{ModelID: want.ModelID, Vec: []float32{0, 0, 0, 1}, K: 1})
	if err != nil || len(hits) != 1 || hits[0].Element.QualifiedName != "unit/a.go::f1" {
		t.Fatalf("replaced vector not searchable: %+v, %v", hits, err)
	}
	if st, _ := s.EmbeddingStateMap(context.Background(), want.ModelID); st["unit/a.go::f1"] != "h1b" {
		t.Fatalf("state after replace = %+v", st)
	}
	if err := s.ReplaceFileVectors(context.Background(), want.ModelID, nil, nil); err == nil {
		t.Fatal("empty vector set must be refused")
	}
}

// TestPGNoOrphanHitsAndIdentifierTerms pins RS-05 and RS-13 on PostgreSQL:
// a vector whose element was deleted is never an L3 hit (before gc), and a
// camelCase name is found by its words through the tsvector arm.
func TestPGNoOrphanHitsAndIdentifierTerms(t *testing.T) {
	s := openPGTest(t)
	if err := s.UpsertElements(context.Background(), []Element{
		{QualifiedName: "a.go::RotateStagingCredentials", ElementType: "function", Name: "RotateStagingCredentials", FilePath: "a.go", Language: "go", Content: "func RotateStagingCredentials() {}"},
		{QualifiedName: "b.go::Keep", ElementType: "function", Name: "Keep", FilePath: "b.go", Language: "go", Content: "func Keep() {}"},
	}); err != nil {
		t.Fatal(err)
	}
	hits, arm, err := s.FindFuzzy(context.Background(), "rotate staging credentials", 5)
	if err != nil || len(hits) == 0 || hits[0].Element.Name != "RotateStagingCredentials" {
		t.Fatalf("identifier terms via %s: %v %+v", arm, err, hits)
	}
	st := ModelStamp{ModelID: "pg-ghost-model", Revision: "r", Dimensions: 4, Distance: "cosine", Provider: "unit"}
	if err := s.WriteStamp(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertVectors(context.Background(), st.ModelID, []VectorRow{
		{QualifiedName: "a.go::RotateStagingCredentials", Vec: []float32{1, 0, 0, 0}},
		{QualifiedName: "b.go::Keep", Vec: []float32{0, 1, 0, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByFile(context.Background(), "a.go"); err != nil {
		t.Fatal(err)
	}
	vh, err := s.SearchVectors(context.Background(), VectorQuery{ModelID: st.ModelID, Vec: []float32{1, 0, 0, 0}, K: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range vh {
		if h.Element.QualifiedName == "a.go::RotateStagingCredentials" {
			t.Fatalf("deleted element served as a vector hit: %+v", h)
		}
	}
}

// Migration 1 creates the vector extension while search_path is pinned to the
// first project's schema, so the extension lands inside that schema. A second
// project must still resolve the vector type, which needs the extension in
// public, and dropping the first project's schema must not take it away.
func TestPGVectorExtensionSharedAcrossProjects(t *testing.T) {
	ctx := context.Background()
	a := openPGAt(t, t.TempDir())

	// Force the broken state: the extension inside project A's schema.
	var installed int
	if err := a.pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_extension WHERE extname = 'vector'`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	stmt := `ALTER EXTENSION vector SET SCHEMA ` + a.schema
	if installed == 0 {
		stmt = `CREATE EXTENSION vector SCHEMA ` + a.schema
	}
	if _, err := a.pool.Exec(ctx, stmt); err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
	// Registered after openPGAt's DROP SCHEMA, so it runs first (LIFO): the
	// extension leaves A's schema before A is dropped.
	t.Cleanup(func() {
		_, _ = a.pool.Exec(context.Background(), `ALTER EXTENSION vector SET SCHEMA public`)
	})

	b := openPGAt(t, t.TempDir())
	if err := b.WriteStamp(ctx, ModelStamp{ModelID: "shared-vector", Revision: "r", Dimensions: 4, Distance: "cosine", Provider: "unit"}); err != nil {
		t.Fatalf("second project WriteStamp: %v", err)
	}

	var schema string
	if err := b.pool.QueryRow(ctx, `SELECT n.nspname FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'vector'`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if schema != "public" {
		t.Fatalf("vector extension schema = %q; want public", schema)
	}
}

// TestPGFindExactRanksDeterministically pins the PostgreSQL L1 order to the
// SQLite one: an exact-case match first, then the shorter qualified name, then
// file_path and qualified_name ascending, whatever order the rows were written.
func TestPGFindExactRanksDeterministically(t *testing.T) {
	ctx := context.Background()
	// The exact-case match has the LONGER qualified name, so a length-only
	// ORDER BY ranks the case-variant first and fails this test.
	exact := Element{QualifiedName: "pkg.sub.Helper", ElementType: "function", Name: "Helper", FilePath: "b.go", Language: "go"}
	variant := Element{QualifiedName: "pkg.helper", ElementType: "function", Name: "helper", FilePath: "a.go", Language: "go"}
	for _, order := range [][]Element{{exact, variant}, {variant, exact}} {
		s := openPGTest(t)
		if err := s.UpsertElements(ctx, order); err != nil {
			t.Fatal(err)
		}
		got, err := s.FindExact(ctx, "Helper")
		if err != nil || len(got) != 2 {
			t.Fatalf("FindExact(Helper) = %d hits, %v; want 2", len(got), err)
		}
		if got[0].QualifiedName != exact.QualifiedName {
			t.Errorf("order %s first, FindExact(Helper)[0] = %q; want %q",
				order[0].QualifiedName, got[0].QualifiedName, exact.QualifiedName)
		}
	}

	// Two exact-case matches of the same length tie on every key but the path,
	// which orders them ascending.
	s := openPGTest(t)
	if err := s.UpsertElements(ctx, []Element{
		{QualifiedName: "b.go::Tie", ElementType: "function", Name: "Tie", FilePath: "b.go", Language: "go"},
		{QualifiedName: "a.go::Tie", ElementType: "function", Name: "Tie", FilePath: "a.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.FindExact(ctx, "Tie")
	if err != nil || len(got) != 2 {
		t.Fatalf("FindExact(Tie) = %d hits, %v; want 2", len(got), err)
	}
	if got[0].QualifiedName != "a.go::Tie" {
		t.Errorf("FindExact(Tie)[0] = %q; want a.go::Tie (path ascending)", got[0].QualifiedName)
	}
}

// The PostgreSQL half of TestFindExactOrdersPathsByBinaryCollation. The path
// tie-break is COLLATE "C", as SQLite's BINARY is. Under an en_US-style
// database collation a.go sorts before B.go, so this test is red without the
// COLLATE clause; under a C collation it passes with or without it.
func TestPGFindExactOrdersPathsByBinaryCollation(t *testing.T) {
	s := openPGTest(t)
	if err := s.UpsertElements(context.Background(), []Element{
		{QualifiedName: "a.go::Helper", ElementType: "function", Name: "Helper", FilePath: "a.go", Language: "go"},
		{QualifiedName: "B.go::Helper", ElementType: "function", Name: "Helper", FilePath: "B.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.FindExact(context.Background(), "Helper")
	if err != nil || len(got) != 2 {
		t.Fatalf("FindExact = %d hits, err %v; want 2", len(got), err)
	}
	if got[0].QualifiedName != "B.go::Helper" {
		t.Errorf("FindExact(Helper)[0] = %q; want B.go::Helper (binary path order)", got[0].QualifiedName)
	}
}

// TestPGOrphanPurgeByType mirrors TestDeleteOrphanRelationshipsByType against the
// PostgreSQL backend (gated on LEANKG_TEST_PG_URL).
func TestPGOrphanPurgeByType(t *testing.T) {
	s := openPGTest(t)
	ctx := context.Background()
	if err := s.UpsertElements(ctx, []Element{
		{QualifiedName: "a.A", ElementType: "function", Name: "A", FilePath: "a.go", Language: "go"},
		{QualifiedName: "b.B", ElementType: "function", Name: "B", FilePath: "b.go", Language: "go"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertRelationships(ctx, []Relationship{
		{Source: "b.B", Target: "a.A", RelType: "calls"},
		{Source: "b.B", Target: "__type__X", RelType: "hilt_injected"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByFile(ctx, "a.go"); err != nil {
		t.Fatal(err)
	}

	if n, err := s.DeleteOrphanRelationships(ctx, "calls", "references", "contains", "imports"); err != nil || n != 1 {
		t.Fatalf("typed sweep purged %d edges (err %v), want 1 (the calls edge)", n, err)
	}
	rels, err := s.RelationshipsAll(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 1 || rels[0].RelType != "hilt_injected" {
		t.Fatalf("typed sweep removed a specialist edge: %+v", rels)
	}
	if n, err := s.DeleteOrphanRelationships(ctx); err != nil || n != 1 {
		t.Fatalf("untyped sweep purged %d edges (err %v), want 1 (the hilt edge)", n, err)
	}
}
