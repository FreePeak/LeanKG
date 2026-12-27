package ccmemory

import (
	"maps"
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// This file is what internal/harnessdocs shares with agent memory: the bank
// names, the exclude list and the one-line field rule.

// HarnessBankPrefix prefixes the banks of the harness index. It sits under
// memory.ReservedBankPrefix and under neither CentralBankPrefix nor
// IsolatedBankPrefix, so memory sync, migrate, restore and recall leave these
// banks alone and no caller can address one by name.
const HarnessBankPrefix = memory.ReservedBankPrefix + "h-"

// harnessGlobal prefixes the banks of the user-level harness files. There are
// sixteen, by the last character of the document id: deleting a row rewrites
// and reindexes its whole bank, so one edit must not rewrite every row.
const harnessGlobal = HarnessBankPrefix + "global-"

const harnessShards = "0123456789abcdef"

// HarnessGlobalBank is the user-level bank of the row with this hex document id.
func HarnessGlobalBank(docID string) string {
	return harnessGlobal + docID[len(docID)-1:]
}

// HarnessGlobalBanks lists the user-level banks.
func HarnessGlobalBanks() []string {
	banks := make([]string, len(harnessShards))
	for i, c := range harnessShards {
		banks[i] = harnessGlobal + string(c)
	}
	return banks
}

// HarnessProjectBank is the bank of the harness files of the project at dir.
func HarnessProjectBank(dir string) string {
	return HarnessBankPrefix + "p-" + shortHex(claudecode.Slug(dir), 16)
}

// Exclusions answers the exclude list and the isolated projects for paths.
type Exclusions struct {
	ex       excludeList
	registry map[string]bool
}

// LoadExclusions reads the exclude list and the isolated registry under the
// memory root central. A list that cannot be read is an error: the caller must
// not index or answer without it.
func LoadExclusions(central string) (Exclusions, error) {
	ex, err := loadExcludeList()
	if err != nil {
		return Exclusions{}, err
	}
	registry, err := readIsolatedRegistry(central)
	if err != nil {
		return Exclusions{}, err
	}
	return Exclusions{ex: ex, registry: maps.Clone(registry)}, nil
}

// Excluded reports whether dir, or the main repository of dir, is excluded.
func (x Exclusions) Excluded(dir string) bool {
	if len(x.ex.prefixes) == 0 {
		return false
	}
	dirs := []string{dir}
	if root, ok := mainRoot(dir); ok {
		dirs = append(dirs, root)
	}
	for _, d := range dirs {
		for _, slug := range slugForms(d) {
			if x.ex.excludes(slug) || x.ex.excludes(memory.Redact(slug)) {
				return true
			}
		}
	}
	return false
}

// Private reports whether path lies in an excluded or an isolated project.
func (x Exclusions) Private(path string) bool {
	if len(x.ex.prefixes) == 0 && len(x.ex.isolated) == 0 && len(x.registry) == 0 {
		return false
	}
	dir := filepath.Dir(path)
	if x.Excluded(dir) {
		return true
	}
	for _, slug := range slugForms(dir) {
		if x.ex.isolates(slug) || x.registry[memory.Redact(slug)] {
			return true
		}
	}
	return false
}

// WorktreeRoot returns the nearest directory at or above dir that holds .git:
// the checkout whose files a session in dir reads.
func WorktreeRoot(dir string) (string, bool) {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", false
		}
		d = parent
	}
}

// OneLine folds s to one line without control characters, cut to max
// characters.
func OneLine(s string, max int) string { return truncate(oneLine(s), max) }
