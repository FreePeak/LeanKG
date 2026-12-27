package index

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// unparsedKVKey holds the files their parser refused, one path per line.
const unparsedKVKey = "unparsed"

// Unparsed lists, sorted, the indexed files no parser read: the regex tier
// indexed them, so an answer may miss what they use.
func Unparsed(ctx context.Context, st store.KV) ([]string, error) {
	v, _, err := st.KVGet(ctx, rootKVNamespace, unparsedKVKey)
	if err != nil || v == "" {
		return nil, err
	}
	return strings.Split(v, "\n"), nil
}

// unparsedSet is the stored list of one index run.
type unparsedSet map[string]bool

func loadUnparsed(ctx context.Context, st store.KV) (unparsedSet, error) {
	files, err := Unparsed(ctx, st)
	s := unparsedSet{}
	for _, f := range files {
		s[f] = true
	}
	return s, err
}

func (s unparsedSet) add(ctx context.Context, st Store, files []string) error {
	n := len(s)
	for _, f := range files {
		s[f] = true
	}
	return s.save(ctx, st, len(s) != n)
}

func (s unparsedSet) drop(ctx context.Context, st Store, files []string) error {
	n := len(s)
	for _, f := range files {
		delete(s, f)
	}
	return s.save(ctx, st, len(s) != n)
}

func (s unparsedSet) save(ctx context.Context, st Store, changed bool) error {
	if !changed {
		return nil
	}
	return st.KVSet(ctx, rootKVNamespace, unparsedKVKey, strings.Join(slices.Sorted(maps.Keys(s)), "\n"))
}
