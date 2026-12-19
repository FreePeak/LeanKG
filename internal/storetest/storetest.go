// Package storetest holds the storage-layout environment helpers shared by
// package tests.
package storetest

import (
	"os"

	"github.com/FreePeak/LeanKG/internal/store"
)

// PinProjectLayout puts the test process on the one-file-per-repository
// layout. Packages whose fixtures seed <project>/.leankg/leankg.db directly
// call it from TestMain: the production default is the shared store now, so
// without the pin those fixtures would be invisible to the resolver under
// test (and every write would land in the operator's ~/.leankg/leankg.db).
//
// The shared default itself is covered by store's and the CLI's own tests.
func PinProjectLayout() {
	os.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	os.Unsetenv(store.StandalonePathEnv)
}
