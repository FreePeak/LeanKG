package index

import (
	"errors"
	"io/fs"
	"log"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// Go module boundaries. An import path belongs to a module when it equals the
// module's path or starts with that path followed by "/"; the longest such path
// wins, so a nested module takes its own tree from its parent. The rest of the
// path is a directory under the module's directory, and it is linked only when
// that directory is an indexed package the same module owns (a nested module's
// tree is not the parent's). A local replace maps its module path to the
// replaced directory. Where two modules of the run have one path, the importing
// file decides (resolveFrom).
//
// The table comes from the go.mod files that cover the run's Go package
// directories: each directory's own go.mod and its ancestors' up to the root.
// go.mod is not an indexed file, so it is read from disk, or in git-snapshot
// mode from its HEAD blob through the run's blob reader. go.work needs no
// reading, since every module it uses has its own go.mod.
//
// When no go.mod covers a Go package, the table is nil and crosspkg.go resolves
// imports by longest suffix instead (the fallback for fixtures without modules).

const goModFile = "go.mod"

// goModule is one module of the run: its path and the module-relative directory
// it covers; replaced marks the mapping of a local replace, and in is the
// directory of the go.mod that declares it.
type goModule struct {
	path, dir string
	in        string
	replaced  bool
	unread    bool // the go.mod or go.work of dir is there and was not read
}

// goModules is the module table of a run. nil means no go.mod covers a Go
// package, so imports resolve by longest suffix.
type goModules []goModule

// loadGoModules reads the go.mod files that cover the directories pkgDirs and
// returns their modules, or nil when there are none. blobs and rd are set in
// git-snapshot mode; otherwise files are read from root on disk.
func loadGoModules(root string, pkgDirs map[string]bool, blobs []gitobj.Blob, rd *gitobj.Reader) (goModules, error) {
	mods, err := moduleFiles(root, pkgDirs, blobs, rd, goModFile)
	// Only LoadGoImportPaths says what a go.mod that was not read leaves open.
	mods = slices.DeleteFunc(mods, func(m goModule) bool { return m.unread })
	if len(mods) == 0 {
		return nil, err
	}
	return mods, err
}

// LoadGoImportPaths reads the go.mod and go.work files that cover the Go
// directories goDirs of the project at root. The result gives the import paths
// of the package in a directory: its module's and those a local replace maps to
// it. known is false when no go.mod names a module that holds the directory.
func LoadGoImportPaths(root string, goDirs map[string]bool) (func(dir string) (paths []string, known bool), error) {
	mods, err := moduleFiles(root, goDirs, nil, nil, goModFile, "go.work")
	if err != nil {
		return nil, err
	}
	return mods.importPaths, nil
}

func (ms goModules) importPaths(dir string) (paths []string, known bool) {
	unread := false
	for _, m := range ms {
		if !holdsDir(m.dir, dir) {
			continue
		}
		if m.unread {
			unread = true
			continue
		}
		rest := dir
		if m.dir != "." {
			rest = strings.TrimPrefix(strings.TrimPrefix(dir, m.dir), "/")
		}
		// The standard library is the module "std", imported without that prefix.
		base := m.path
		if base == "std" {
			base = ""
		}
		paths = append(paths, path.Join(base, rest))
		known = known || !m.replaced
	}
	return paths, known && !unread
}

// moduleFiles reads the files called names in pkgDirs and above them.
func moduleFiles(root string, pkgDirs map[string]bool, blobs []gitobj.Blob, rd *gitobj.Reader, names ...string) (goModules, error) {
	oids := make(map[string]string, len(blobs))
	for _, b := range blobs {
		oids[b.Path] = b.OID
	}
	seen := map[string]bool{}
	var mods goModules
	for _, d := range slices.Sorted(maps.Keys(pkgDirs)) {
		for {
			for _, name := range names {
				rel := path.Join(d, name)
				if seen[rel] {
					continue
				}
				seen[rel] = true
				src, found, err := readGoModFile(root, rel, oids, rd)
				if errors.Is(err, errNotTaken) {
					mods = append(mods, goModule{dir: d, unread: true})
					continue
				}
				if err != nil {
					return nil, err
				}
				if found {
					mods = append(mods, parseGoMod(src, d)...)
				}
			}
			if d == "." {
				break
			}
			d = path.Dir(d)
		}
	}
	return mods, nil
}

// readGoModFile reads the go.mod at the repo-relative path rel. found is false
// when the file does not exist.
func readGoModFile(root, rel string, oids map[string]string, rd *gitobj.Reader) (src []byte, found bool, err error) {
	if rd != nil {
		oid, ok := oids[rel]
		if !ok {
			return nil, false, nil
		}
		src, err = rd.Read(oid)
		if errors.Is(err, gitobj.ErrMissing) { // a partial clone: sizeCandidates counts it
			return nil, false, nil
		}
		return src, err == nil, err
	}
	// This is read at query time too, when the folder may have changed since it
	// was walked: a source file through no link, as the walk takes none, and a
	// configuration file through one only while it stays inside.
	read := pathguard.ReadInside
	if IsScriptSource(rel) || strings.HasSuffix(rel, ".go") {
		read = pathguard.ReadFile
	}
	src, err = read(root, rel, maxFileBytes(rel))
	switch {
	case err == nil:
		return src, true, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	}
	log.Printf("index: warning: %s skipped: %v", rel, err)
	return nil, false, errNotTaken
}

// errNotTaken marks a file that is there and is not read: what it says is not
// known.
var errNotTaken = errors.New("index: file not read")

// parseGoMod returns the module of a go.mod file in modDir (its module line) and
// the local replaces it declares. Other directives are ignored.
func parseGoMod(src []byte, modDir string) goModules {
	var mods goModules
	block := "" // the verb of the open "verb ( ... )" block
	for line := range strings.SplitSeq(string(src), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := goModFields(line)
		if len(f) == 0 {
			continue
		}
		if block != "" {
			if f[0] == ")" {
				block = ""
				continue
			}
			f = append([]string{block}, f...)
		} else if len(f) == 2 && f[1] == "(" {
			block = f[0]
			continue
		}
		switch {
		case f[0] == "module" && len(f) >= 2:
			mods = append(mods, goModule{path: f[1], dir: modDir})
		case f[0] == "replace":
			if m, ok := localReplace(f[1:], modDir); ok {
				mods = append(mods, m)
			}
		}
	}
	return mods
}

// goModFields splits a go.mod line into tokens, unquoting the quoted ones.
func goModFields(line string) []string {
	f := strings.Fields(line)
	for i, t := range f {
		if u, err := strconv.Unquote(t); err == nil {
			f[i] = u
		}
	}
	return f
}

// localReplace reads the arguments of a replace directive ("old [version] =>
// target [version]") and returns the module it maps to a directory of the
// repository. A target that is not a relative path names a module version and
// is not local; a target outside the indexed root is not indexed either.
func localReplace(args []string, modDir string) (goModule, bool) {
	at := slices.Index(args, "=>")
	if at < 1 || at+1 >= len(args) {
		return goModule{}, false
	}
	target := args[at+1]
	if !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") {
		return goModule{}, false
	}
	dir := path.Join(modDir, target)
	if dir == ".." || strings.HasPrefix(dir, "../") {
		return goModule{}, false
	}
	return goModule{path: args[0], dir: dir, in: modDir, replaced: true}, true
}

// resolve maps an import path to the directory of a package of the run that the
// module table places it in, or "" when it places none. known is the set of the
// run's package directories.
func (ms goModules) resolve(imp string, known map[string]bool) string {
	var best *goModule
	for i := range ms {
		m := &ms[i]
		if (imp == m.path || strings.HasPrefix(imp, m.path+"/")) && (best == nil || len(m.path) > len(best.path)) {
			best = m
		}
	}
	var rest string
	switch {
	case best != nil:
		rest = strings.TrimPrefix(strings.TrimPrefix(imp, best.path), "/")
	default:
		// The standard library is the module "std", imported without that prefix.
		i := slices.IndexFunc(ms, func(m goModule) bool { return m.path == "std" })
		if first, _, _ := strings.Cut(imp, "/"); i < 0 || strings.Contains(first, ".") {
			return ""
		}
		best, rest = &ms[i], imp
	}
	dir := path.Join(best.dir, rest)
	if !known[dir] || ms.owner(dir) != best.dir {
		return ""
	}
	return dir
}

// resolveFrom is resolve for an import written in a file of the directory from,
// as the go.mod above that file reads it: its replace of the path decides, else
// of two modules of one path the module of from has it. From outside both, the
// path names the package of each, and all of them are returned.
func (ms goModules) resolveFrom(imp, from string, known map[string]bool) (dirs []string) {
	best := ""
	for _, m := range ms {
		if (imp == m.path || strings.HasPrefix(imp, m.path+"/")) && len(m.path) > len(best) {
			best = m.path
		}
	}
	if best == "" { // the standard library, or not of the project
		if dir := ms.resolve(imp, known); dir != "" {
			return []string{dir}
		}
		return nil
	}
	own, rest := ms.owner(from), strings.TrimPrefix(strings.TrimPrefix(imp, best), "/")
	mine := func(m goModule) bool { return m.path == best && m.replaced && m.in == own }
	if !slices.ContainsFunc(ms, mine) {
		mine = func(m goModule) bool { return m.dir == own }
	}
	for _, m := range ms {
		if m.path != best {
			continue
		}
		dir := path.Join(m.dir, rest)
		found := known[dir] && ms.owner(dir) == m.dir
		switch {
		case mine(m) && found:
			return []string{dir}
		case mine(m):
			return nil
		case found && !slices.Contains(dirs, dir):
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// other reports that imp, written in a file of the directory from, is the
// package of another module of a path that the module of dir declares too.
func (ms goModules) other(imp, from, dir string, known map[string]bool) bool {
	named := ms.resolveFrom(imp, from, known)
	if len(named) == 0 || slices.Contains(named, dir) {
		return false
	}
	declares := func(d string) bool {
		own := ms.owner(d)
		return slices.ContainsFunc(ms, func(m goModule) bool {
			return !m.replaced && m.dir == own && (imp == m.path || strings.HasPrefix(imp, m.path+"/"))
		})
	}
	return declares(dir) && declares(named[0])
}

// owner is the directory of the module that owns dir: the longest module
// directory that holds it.
func (ms goModules) owner(dir string) string {
	owner := ""
	for _, m := range ms {
		if holdsDir(m.dir, dir) && len(m.dir) > len(owner) {
			owner = m.dir
		}
	}
	return owner
}

// holdsDir reports whether dir is root or sits below it, with "." holding every
// directory.
func holdsDir(root, dir string) bool {
	return root == "." || dir == root || strings.HasPrefix(dir, root+"/")
}
