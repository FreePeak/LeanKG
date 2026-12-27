package index

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/store"
)

// The stored lists of indexed files an answer cannot rely on, one row a file:
// the files their parser refused, and the files an edge cap cut.
const (
	unparsedNamespace = "unparsed"
	cutNamespace      = "cut"
)

// Unparsed lists, sorted, the indexed files no parser read: the regex tier
// indexed them, so an answer may miss what they use.
func Unparsed(ctx context.Context, st store.KVLister) ([]string, error) {
	return st.KVKeys(ctx, unparsedNamespace)
}

// Cut lists, sorted, the indexed files an edge cap dropped links of.
func Cut(ctx context.Context, st store.KVLister) ([]string, error) {
	return st.KVKeys(ctx, cutNamespace)
}

// fileList is one stored list during an index run.
type fileList struct {
	namespace string
	files     map[string]bool
}

func loadFileList(ctx context.Context, st store.KVLister, namespace string) (fileList, error) {
	files, err := st.KVKeys(ctx, namespace)
	l := fileList{namespace: namespace, files: map[string]bool{}}
	for _, f := range files {
		l.files[f] = true
	}
	return l, err
}

func (l fileList) add(ctx context.Context, st store.KV, files []string) error {
	for _, f := range files {
		if l.files[f] {
			continue
		}
		if err := st.KVSet(ctx, l.namespace, f, "1"); err != nil {
			return err
		}
		l.files[f] = true
	}
	return nil
}

func (l fileList) drop(ctx context.Context, st store.KV, files []string) error {
	for _, f := range files {
		if !l.files[f] {
			continue
		}
		if err := st.KVSet(ctx, l.namespace, f, ""); err != nil {
			return err
		}
		delete(l.files, f)
	}
	return nil
}
