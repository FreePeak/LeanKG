package core

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
)

// A name that many script files spell is not looked for in all of them: the
// files nearest the asked symbols are read, a count of them that does not depend
// on the machine or its load, and the rest is only counted.

// nearFiles is how many files of a name one round of a question reads. A name
// that fewer files spell is looked for in all of them. Measured on a project of
// 16,000 script files, 100 answer most questions within a second or two, and
// 200 found hardly more of the listed sites at twice the parses.
const nearFiles = 100

// bestUnread is how many unread files are named when nothing else is found.
const bestUnread = 5

type fullScanKey struct{}

// withFullScan makes the questions asked under ctx read every file.
func withFullScan(ctx context.Context) context.Context {
	return context.WithValue(ctx, fullScanKey{}, true)
}

// unreadFiles is what a bounded question left out.
type unreadFiles struct {
	names []string // the asked names
	count int      // other files that may hold one, an upper bound
	best  []string // the nearest of them
}

// nearness orders files by how likely a use of the asked symbols is in them.
type nearness struct {
	dirs map[string]bool // directories of the asked symbols
	// Files that use an asked symbol, and those that use anything of a file
	// that declares one: the index follows re-exports.
	users, importers map[string]bool
}

func (e *Engine) nearness(ctx context.Context, reads qnReads, asked []string) (nearness, error) {
	n := nearness{dirs: map[string]bool{}, users: map[string]bool{}, importers: map[string]bool{}}
	files := map[string]bool{}
	for _, qn := range asked {
		file := fileOfQN(qn)
		files[file], n.dirs[path.Dir(file)] = true, true
	}
	if err := eachSite(ctx, reads, asked, true, func(s graph.Site) { n.users[s.File] = true }); err != nil {
		return n, err
	}
	var declared []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		els, err := e.st.ElementsInFile(ctx, file)
		if err != nil {
			return n, err
		}
		for _, el := range els {
			declared = append(declared, el.QualifiedName)
		}
	}
	err := eachSite(ctx, reads, declared, true, func(s graph.Site) { n.importers[s.File] = true })
	return n, err
}

// sort puts files nearest first: the asked directories, what uses the asked
// symbols, what imports their files, then by the directories shared with them.
// bound is the files that use any target of the walk.
func (n nearness) sort(files []string, bound map[string]bool) {
	// A key is made once per file: a comparison is made many times.
	type key struct {
		file         string
		tier, shared int
		test         bool
	}
	asked := slices.Collect(maps.Keys(n.dirs))
	keys := make([]key, len(files))
	for i, file := range files {
		dir := path.Dir(file)
		k := key{file: file, tier: 4, test: isTestPath(file)}
		switch {
		case n.dirs[dir]:
			k.tier = 0
		case n.users[file]:
			k.tier = 1
		case n.importers[file]:
			k.tier = 2
		case bound[file]:
			k.tier = 3
		}
		for _, to := range asked {
			k.shared = max(k.shared, sharedDirs(dir, to))
		}
		keys[i] = k
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), boolCompare(a.test, b.test), cmp.Compare(b.shared, a.shared), cmp.Compare(a.file, b.file))
	})
	for i, k := range keys {
		files[i] = k.file
	}
}

// sharedDirs is how many leading directories a and b have in common.
func sharedDirs(a, b string) (n int) {
	for {
		x, restA, moreA := strings.Cut(a, "/")
		y, restB, moreB := strings.Cut(b, "/")
		if x != y {
			return n
		}
		n++
		if !moreA || !moreB {
			return n
		}
		a, b = restA, restB
	}
}
