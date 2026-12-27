package index

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// The stored lists of indexed files an answer cannot rely on, one path per line:
// the files their parser refused, and the files an edge cap cut.
const (
	unparsedKVKey = "unparsed"
	cutKVKey      = "cut"
)

// Unparsed lists, sorted, the indexed files no parser read: the regex tier
// indexed them, so an answer may miss what they use.
func Unparsed(ctx context.Context, st store.KV) ([]string, error) {
	return storedFileList(ctx, st, unparsedKVKey)
}

// Cut lists, sorted, the indexed files an edge cap dropped links of.
func Cut(ctx context.Context, st store.KV) ([]string, error) {
	return storedFileList(ctx, st, cutKVKey)
}

func storedFileList(ctx context.Context, st store.KV, key string) ([]string, error) {
	v, _, err := st.KVGet(ctx, rootKVNamespace, key)
	if err != nil || v == "" {
		return nil, err
	}
	return strings.Split(v, "\n"), nil
}

// fileList is one stored list during an index run.
type fileList struct {
	key   string
	files map[string]bool
}

func loadFileList(ctx context.Context, st store.KV, key string) (fileList, error) {
	files, err := storedFileList(ctx, st, key)
	l := fileList{key: key, files: map[string]bool{}}
	for _, f := range files {
		l.files[f] = true
	}
	return l, err
}

func (l fileList) add(ctx context.Context, st Store, files []string) error {
	n := len(l.files)
	for _, f := range files {
		l.files[f] = true
	}
	return l.save(ctx, st, len(l.files) != n)
}

func (l fileList) drop(ctx context.Context, st Store, files []string) error {
	n := len(l.files)
	for _, f := range files {
		delete(l.files, f)
	}
	return l.save(ctx, st, len(l.files) != n)
}

func (l fileList) save(ctx context.Context, st Store, changed bool) error {
	if !changed {
		return nil
	}
	return st.KVSet(ctx, rootKVNamespace, l.key, strings.Join(slices.Sorted(maps.Keys(l.files)), "\n"))
}
