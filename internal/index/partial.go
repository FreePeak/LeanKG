package index

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// partialKVKey lists the files the index holds only in part (readInPart): a Go
// file the parser rejected, where a partial tree and the regex tier stand in, or
// a script file not parsed to its end. The key keeps its first name.
const partialKVKey = "partial_go"

type partialReader interface {
	KVGet(ctx context.Context, namespace, key string) (string, bool, error)
	Files(ctx context.Context) ([]store.FileRecord, error)
}

// PartialSet is PartialFiles without the check against the file records, for a
// reader that asks only about indexed files.
func PartialSet(ctx context.Context, st partialReader) (map[string]bool, error) {
	v, _, err := st.KVGet(ctx, rootKVNamespace, partialKVKey)
	set := map[string]bool{}
	for p := range strings.SplitSeq(v, "\n") {
		if p != "" {
			set[p] = true
		}
	}
	return set, err
}

// PartialFiles is the indexed files extracted only in part, sorted. A file that
// has left the index since is not listed.
func PartialFiles(ctx context.Context, st partialReader) ([]string, error) {
	set, err := PartialSet(ctx, st)
	if err != nil || len(set) == 0 {
		return nil, err
	}
	records, err := st.Files(ctx)
	var out []string
	for _, r := range records {
		if set[r.Path] {
			out = append(out, r.Path)
		}
	}
	slices.Sort(out)
	return out, err
}

func savePartial(ctx context.Context, st store.KV, set map[string]bool) error {
	return st.KVSet(ctx, rootKVNamespace, partialKVKey, strings.Join(slices.Sorted(maps.Keys(set)), "\n"))
}
