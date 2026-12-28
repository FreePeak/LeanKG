package index

import (
	"context"
	"errors"

	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/store"
)

// What an index run keeps about the code besides elements and edges, which a
// rebuild forgets: whole namespaces, and single keys of the index namespace.
var (
	codeNamespaces = []string{pkgImportsKV, declKVNamespace, surfaceKVNamespace, usesKVNamespace,
		tsSurfaceKVNamespace, unparsedNamespace, cutNamespace}
	codeKeys = []string{extractorKVKey, reextractKVKey, goneGoKVKey, partialKVKey, relinkKVKey,
		tsServiceKVKey, tsConfigKVKey, tsAliasKVKey, tsEntryKVKey, store.HeadKVKey}
)

// Rebuild forgets the code facts of st and extracts every file of dir again.
// What an index run does not write stays: documents, memory, notes, git
// history, conversations and requirements. The store is marked before the
// first delete, so a rebuild that stops or fails reads as incomplete until a
// run finishes.
func Rebuild(ctx context.Context, st Store, dir string, reg *langs.Registry) (Result, error) {
	if err := dropCode(ctx, st, dir); err != nil {
		return Result{}, err
	}
	return IndexDirWith(ctx, st, dir, reg)
}

// dropCode removes what belongs to the code files and the Go packages, the
// same rows the compact-graph migration drops (store's derivedSQL).
func dropCode(ctx context.Context, st Store, dir string) error {
	lister, ok := st.(store.KVLister)
	if !ok {
		return errors.New("index: this store cannot be rebuilt")
	}
	files, err := st.Files(ctx)
	if err != nil {
		return err
	}
	if err := checkRoot(ctx, st, dir, len(files) > 0); err != nil {
		return err
	}
	var code []string
	for _, f := range files {
		if !IsDocKeyed(f.ContentHash) {
			code = append(code, f.Path)
		}
	}
	// A package element is filed under its directory and has no file record.
	pkgs, err := lister.KVKeys(ctx, pkgImportsKV)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := store.SetIndexRebuilding(ctx, st); err != nil {
		return err
	}
	if _, err := DeleteFiles(ctx, st, append(code, pkgs...)); err != nil {
		return err
	}
	for _, ns := range codeNamespaces {
		keys, err := lister.KVKeys(ctx, ns)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if err := st.KVSet(ctx, ns, k, ""); err != nil {
				return err
			}
		}
	}
	for _, k := range codeKeys {
		if err := st.KVSet(ctx, rootKVNamespace, k, ""); err != nil {
			return err
		}
	}
	return nil
}
