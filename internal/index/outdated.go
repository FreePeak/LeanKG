package index

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/store"
)

// Outdated reports that the store holds an index of another extractor version,
// or of none recorded, so the next index run reads every file again. Until one
// has finished, its links may be ones this build knows to be wrong.
func Outdated(ctx context.Context, st interface {
	store.KV
	Files(context.Context) ([]store.FileRecord, error)
},
) (bool, error) {
	ver, _, err := st.KVGet(ctx, rootKVNamespace, extractorKVKey)
	if err != nil || ver == extractorVersion {
		return false, err
	}
	files, err := st.Files(ctx)
	return len(files) > 0, err
}
