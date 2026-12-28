package index

import (
	"os"
	"path/filepath"
	"testing"
)

// A file a scan parses only to resolve an import keeps what it declares, not
// what it uses: a large project's imports lead to most of its files.
func TestScanDropsTheUsesOfAnImportedFile(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"pot.ts": "export function brew() {}\nexport function fill() { brew() }\n",
		"one.ts": "import { brew } from './pot'\nexport function one() { brew() }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewTSScan(dir, []string{"one.ts", "pot.ts"})
	uses, ok := s.Uses("one.ts")
	if !ok || len(uses) != 1 || uses[0].Target != "pot.ts::brew" {
		t.Fatalf("uses of one.ts: %+v ok %v", uses, ok)
	}
	if n := len(s.p.mods["pot.ts"].file.Refs); n != 0 {
		t.Errorf("the imported file holds %d uses", n)
	}
	// Asked for, they are read again.
	if uses, ok = s.Uses("pot.ts"); !ok || len(uses) != 1 || uses[0].Target != "pot.ts::brew" {
		t.Errorf("uses of pot.ts: %+v ok %v", uses, ok)
	}
}
