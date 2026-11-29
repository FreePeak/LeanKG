package ccmemory

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// isolatedRegistryFile lists the isolated projects, one masked slug per line,
// directly under the central root. A project stays isolated while its slug is
// listed, even once its marker line is removed and its isolated bank is empty.
// Only an exclusion removes an entry.
const isolatedRegistryFile = "isolated-projects"

// readIsolatedRegistry returns the masked slugs the registry lists. A missing
// registry lists none. Any other read error is returned, naming the file only.
func readIsolatedRegistry(central string) (map[string]bool, error) {
	path := filepath.Join(central, isolatedRegistryFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fileError(path, err)
	}
	slugs := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		if slug := strings.TrimSpace(line); slug != "" {
			slugs[slug] = true
		}
	}
	return slugs, nil
}

// writeIsolatedRegistry replaces the registry with slugs. The content goes to a
// temp file in the same directory, which is then renamed over the registry, so a
// crash leaves the old registry or the new one. CreateTemp makes the file 0600.
func writeIsolatedRegistry(central string, slugs map[string]bool) error {
	path := filepath.Join(central, isolatedRegistryFile)
	tmp, err := os.CreateTemp(central, isolatedRegistryFile+".tmp-*")
	if err != nil {
		return fileError(path, err)
	}
	var body strings.Builder
	for _, slug := range slices.Sorted(maps.Keys(slugs)) {
		body.WriteString(slug)
		body.WriteByte('\n')
	}
	_, err = tmp.WriteString(body.String())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return fileError(path, err)
	}
	return nil
}

// stickyRoutes returns the sticky set of a run: the projects that hold a row in an
// isolated bank, and the projects the registry lists. Routing and the migrate
// inventory both read this set.
func stickyRoutes(rows map[Key]memory.Entry, registry map[string]bool) map[string]bool {
	sticky := stickySlugs(rows)
	maps.Copy(sticky, registry)
	return sticky
}

// nextRegistry returns the registry a run leaves behind: every sticky project and
// every project a marker line isolates, without the excluded projects. The purge
// of an excluded project runs only in its scope, so onlySlug limits the removal
// as it limits the sync.
func nextRegistry(sticky map[string]bool, docs []Doc, ex excludeList, onlySlug string) map[string]bool {
	next := maps.Clone(sticky)
	for _, d := range docs {
		if ex.isolates(d.Slug) {
			next[memory.Redact(d.Slug)] = true
		}
	}
	scope := memory.Redact(onlySlug)
	for slug := range next {
		if ex.excludes(slug) && (onlySlug == "" || slug == scope) {
			delete(next, slug)
		}
	}
	return next
}
