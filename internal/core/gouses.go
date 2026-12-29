package core

// The uses the index stored for each Go file stand for the sources as long as
// the file on disk, or the file record, is what the index read. Every other
// file is read, so a store without them answers from the sources alone.

import (
	"cmp"
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// storedFiles are the files a scan takes from the index.
type storedFiles struct {
	files int // how many the index stands for
	// each calls visit with every stored use of the asked names in them.
	each func(visit func(file string, u index.GoUse)) error
}

// embedders answers, for a type ("dir name"), which types have a struct that
// embeds it.
type embedders func(key string) ([]string, error)

// storedUses splits records into the files whose stored uses of names stand for
// them and the files that have to be read, which are all of them when sources,
// and those of must.
func (e *Engine) storedUses(ctx context.Context, records []store.FileRecord, names []string, sources bool, must map[string]bool) (stored storedFiles, read []string, err error) {
	st, ok := e.st.(store.GoUseStore)
	var marks map[string]string
	if ok && !sources {
		if marks, err = st.GoUseMarks(ctx); err != nil {
			return stored, nil, err
		}
	}
	var unchanged func(store.FileRecord) bool
	if len(marks) > 0 {
		unchanged = e.unchanged(ctx)
	}
	covered := map[string]bool{}
	for _, f := range records {
		if mark, ok := marks[f.Path]; ok && mark == f.ContentHash && !must[f.Path] && unchanged(f) {
			covered[f.Path] = true
		} else {
			read = append(read, f.Path)
		}
	}
	slices.Sort(read)
	if len(covered) == 0 {
		return stored, read, nil
	}
	stored.files = len(covered)
	stored.each = func(visit func(string, index.GoUse)) error {
		return st.EachGoUse(ctx, names, func(file string, u index.GoUse) {
			if covered[file] {
				visit(file, u)
			}
		})
	}
	return stored, read, nil
}

// unchanged says whether a file on disk still holds what its record was read
// from. A record of a walk carries the size and time the index trusts itself. A
// record of a commit holds when git says the file is as HEAD has it and HEAD has
// the recorded blob; when git cannot say, no such record holds.
func (e *Engine) unchanged(ctx context.Context) func(store.FileRecord) bool {
	disk := func(f store.FileRecord) bool {
		if e.projectDir == "" || !filepath.IsLocal(filepath.FromSlash(f.Path)) {
			return false
		}
		info, err := os.Lstat(filepath.Join(e.projectDir, filepath.FromSlash(f.Path)))
		return err == nil && info.Size() == f.Size && info.ModTime().UnixNano() == f.MtimeNS
	}
	committed := e.committed(ctx)
	return func(f store.FileRecord) bool {
		if index.IsGitKeyed(f.ContentHash) {
			return committed(f)
		}
		return disk(f)
	}
}

// committed is unchanged for the records read from git. It asks git when the
// first such record is met.
func (e *Engine) committed(ctx context.Context) func(store.FileRecord) bool {
	var asked, known bool
	var dirty []string
	var blobs map[string]string // nil when HEAD is the indexed commit
	ask := func() bool {
		_, root, ok := store.GitSource(ctx, e.st)
		if !ok || e.projectDir == "" || index.CanonicalRoot(e.projectDir) != index.CanonicalRoot(root) {
			return false
		}
		if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
			return false
		}
		tree := e.worktreeState(ctx)
		if tree.unchecked != "" {
			return false
		}
		dirty = tree.files
		incomplete, err := store.IndexIncomplete(ctx, e.st)
		if err != nil {
			return false
		}
		if !incomplete && store.HeadSync(ctx, e.st) == store.HeadSyncMatch {
			return true
		}
		// Behind HEAD: only the files whose blob differs have changed.
		_, list, fromGit, err := gitobj.HeadSnapshot(ctx, root)
		if err != nil || !fromGit {
			return false
		}
		blobs = make(map[string]string, len(list))
		for _, b := range list {
			blobs[b.Path] = b.OID
		}
		return true
	}
	return func(f store.FileRecord) bool {
		if !asked {
			asked, known = true, ask()
		}
		if !known {
			return false
		}
		if _, changed := slices.BinarySearch(dirty, f.Path); changed {
			return false
		}
		return blobs == nil || index.GitKey(blobs[f.Path]) == f.ContentHash
	}
}

// sourceLines reads line n of a listed file, each file once.
func (e *Engine) sourceLines() func(file string, n int) (string, error) {
	read := map[string][]string{}
	return func(file string, n int) (string, error) {
		lines, ok := read[file]
		if !ok {
			src, err := e.readFile(file)
			if err != nil {
				return "", err
			}
			lines = strings.Split(string(src), "\n")
			read[file] = lines
		}
		if n < 1 || n > len(lines) {
			return "", nil
		}
		return cutSource(lines[n-1]), nil
	}
}

// embedders reads embedding from the stored uses when every indexed Go file has
// them, else from the stored type declarations.
func (e *Engine) embedders(ctx context.Context) (embedders, error) {
	if st, ok := e.st.(store.GoUseStore); ok {
		recorded, err := e.allRecorded(ctx, st)
		if err != nil {
			return nil, err
		}
		if recorded {
			return storedEmbedders(ctx, st), nil
		}
	}
	types, err := e.st.GoTypes(ctx)
	if err != nil {
		return nil, err
	}
	return typeEmbedders(types), nil
}

// allRecorded reports whether every Go file of the index has its uses stored.
func (e *Engine) allRecorded(ctx context.Context, st store.GoUseStore) (bool, error) {
	marks, err := st.GoUseMarks(ctx)
	if err != nil || len(marks) == 0 {
		return false, err
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return false, err
	}
	for _, f := range records {
		if path.Ext(f.Path) == ".go" && strings.TrimPrefix(marks[f.Path], "!") != f.ContentHash {
			return false, nil
		}
	}
	return true, nil
}

// storedEmbedders is typeEmbedders over the stored embeddings.
func storedEmbedders(ctx context.Context, st store.GoUseStore) embedders {
	byName := map[string][]store.GoEmbedding{}
	return func(key string) ([]string, error) {
		wantDir, name, _ := strings.Cut(key, " ")
		all, ok := byName[name]
		if !ok {
			var err error
			if all, err = st.GoEmbeddings(ctx, name); err != nil {
				return nil, err
			}
			// The order of the declarations by qualified name.
			slices.SortFunc(all, func(a, b store.GoEmbedding) int {
				return cmp.Compare(a.File+"::"+a.Struct, b.File+"::"+b.Struct)
			})
			byName[name] = all
		}
		var out []string
		for _, s := range all {
			dir := path.Dir(s.File)
			if s.Qualifier == "" && dir == wantDir || s.Qualifier != "" && s.Qualifier == path.Base(wantDir) {
				out = append(out, dir+" "+s.Struct)
			}
		}
		return out, nil
	}
}
