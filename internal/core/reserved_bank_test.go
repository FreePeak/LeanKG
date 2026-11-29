package core

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
)

const reservedBankCanary = "CANARY-isolated-7f3a-do-not-leak"

// memoryTreeSnapshot maps every file under the memory root to its bytes, so a
// test can prove a refused call touched nothing.
func memoryTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		out[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// seedBankFile writes a bank file under the memory root with a canary row and
// returns its path.
func seedBankFile(t *testing.T, mem *memory.Memory, bank string) string {
	t.Helper()
	dir := filepath.Join(mem.Root(), "banks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, bank+".jsonl")
	row := `{"id":"canary","text":"` + reservedBankCanary + `"}` + "\n"
	if err := os.WriteFile(path, []byte(row), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestReservedBankRefusedByMemoryVerbs pins that every memory verb taking
// args.bank refuses a reserved (isolated) bank named raw, before any file is
// touched, in any letter case.
func TestReservedBankRefusedByMemoryVerbs(t *testing.T) {
	ctx := context.Background()
	verbs := map[string]func(e *Engine, bank string) error{
		"query session_recall": func(e *Engine, bank string) error {
			_, err := e.Query(ctx, QueryRequest{Action: "memory", Query: "canary", Args: map[string]any{"command": "session_recall", "bank": bank}})
			return err
		},
		"query memories": func(e *Engine, bank string) error {
			_, err := e.Query(ctx, QueryRequest{Action: "memory", Query: "canary", Args: map[string]any{"command": "memories", "bank": bank}})
			return err
		},
		"import session_retain": func(e *Engine, bank string) error {
			_, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "session_retain", Args: map[string]any{
				"session_id": "s-isolated", "turns": []any{"a turn"}, "bank": bank,
			}})
			return err
		},
		"import delete_document": func(e *Engine, bank string) error {
			_, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "delete_document", Args: map[string]any{
				"document_id": "doc-isolated", "bank": bank,
			}})
			return err
		},
	}
	names := []string{"cci-p-isolated", "CCI-P-ISOLATED", "Cci-P-Isolated"}

	for verb, run := range verbs {
		for _, name := range names {
			t.Run(verb+"/"+name, func(t *testing.T) {
				e, mem := newEngine(t)
				path := seedBankFile(t, mem, name)
				wantBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				wantTree := memoryTreeSnapshot(t, mem.Root())

				err = run(e, name)
				if err == nil {
					t.Fatalf("%s on reserved bank %q: want an error, got nil", verb, name)
				}
				msg := err.Error()
				if strings.Contains(strings.ToLower(msg), strings.ToLower(name)) || strings.Contains(msg, reservedBankCanary) {
					t.Fatalf("error leaks the bank name or canary: %q", msg)
				}

				gotBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(gotBytes, wantBytes) {
					t.Fatalf("reserved bank file changed:\nwant %q\ngot  %q", wantBytes, gotBytes)
				}
				gotTree := memoryTreeSnapshot(t, mem.Root())
				if len(gotTree) != len(wantTree) {
					t.Fatalf("memory root gained or lost files: before %d, after %d", len(wantTree), len(gotTree))
				}
				for p, want := range wantTree {
					if got, ok := gotTree[p]; !ok || got != want {
						t.Fatalf("memory root file %s changed or vanished", p)
					}
				}
			})
		}
	}
}

// TestReservedBankRefusedByCoreReads calls SessionMemoryRead directly, below the
// action layer, so the refusal holds for every caller of the shared read entry
// point. Known callers outside this package that pass a bank taken from a
// request body or path straight to the memory package (not through core) are
// NOT covered by this guard: rest.go:288 (SessionRetain, body.Bank),
// rest.go:311 (SessionRecall, body.Bank) and hindsight.go:179 (DeleteDocument,
// path bank). Those need a guard in internal/memory.
func TestReservedBankRefusedByCoreReads(t *testing.T) {
	ctx := context.Background()
	names := []string{"cci-p-isolated", "CCI-P-ISOLATED", "Cci-P-Isolated"}
	for _, command := range []string{"session_recall", "memories"} {
		for _, name := range names {
			t.Run(command+"/"+name, func(t *testing.T) {
				e, mem := newEngine(t)
				path := seedBankFile(t, mem, name)
				wantBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				wantTree := memoryTreeSnapshot(t, mem.Root())

				_, err = e.SessionMemoryRead(ctx, command, "canary", 5, "", "", name)
				if err == nil {
					t.Fatalf("SessionMemoryRead %s on reserved bank %q: want an error, got nil", command, name)
				}
				msg := err.Error()
				if strings.Contains(strings.ToLower(msg), strings.ToLower(name)) || strings.Contains(msg, reservedBankCanary) {
					t.Fatalf("error leaks the bank name or canary: %q", msg)
				}

				gotBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(gotBytes, wantBytes) {
					t.Fatalf("reserved bank file changed:\nwant %q\ngot  %q", wantBytes, gotBytes)
				}
				gotTree := memoryTreeSnapshot(t, mem.Root())
				if len(gotTree) != len(wantTree) {
					t.Fatalf("memory root gained or lost files: before %d, after %d", len(wantTree), len(gotTree))
				}
			})
		}
	}
}

// TestOrdinaryBanksStillWork pins that a non-reserved bank, including the
// cc- prefix, keeps the behaviour it had before the reserved-bank refusal.
func TestOrdinaryBanksStillWork(t *testing.T) {
	ctx := context.Background()
	for _, bank := range []string{"cc-global", "my-notes"} {
		t.Run(bank, func(t *testing.T) {
			e, mem := newEngine(t)
			out, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "session_retain", Args: map[string]any{
				"session_id": "s-ordinary", "turns": []any{"an ordinary turn"}, "bank": bank,
			}})
			if err != nil {
				t.Fatalf("session_retain on %q: %v", bank, err)
			}
			if ok, _ := out["ok"].(bool); !ok {
				t.Fatalf("session_retain on %q not ok: %#v", bank, out)
			}
			if _, err := os.Stat(filepath.Join(mem.Root(), "banks", bank+".jsonl")); err != nil {
				t.Fatalf("session_retain did not write the bank file: %v", err)
			}
			if _, err := e.Query(ctx, QueryRequest{Action: "memory", Query: "ordinary", Args: map[string]any{"command": "session_recall", "bank": bank}}); err != nil {
				t.Fatalf("session_recall on %q: %v", bank, err)
			}
			if _, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "delete_document", Args: map[string]any{
				"document_id": "doc-missing", "bank": bank,
			}}); err != nil {
				t.Fatalf("delete_document on %q: %v", bank, err)
			}
		})
	}
}
