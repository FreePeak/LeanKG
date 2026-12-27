package main

import (
	"strings"
	"testing"
)

// A project nothing was indexed in answers a coded error that names the command
// to run, readable as printed, on every form that opens the store.
func TestQueryWithoutAStoreNamesTheFix(t *testing.T) {
	for _, form := range [][]string{{"foo"}, {"foo", "--action", "search"}, {"foo", "--action", "callers", "--compress"}} {
		args := append([]string{"query"}, form...)
		_, stderr, code := runCLIWith(t, "", nil, append(args, "--project", t.TempDir())...)
		for _, want := range []string{"LEANKG_ERROR_PROJECT_NOT_INITIALIZED", "nothing has been indexed", "run `leankg index <dir>`"} {
			if code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("%v: exit %d, want 1 and %q in %s", form, code, want, stderr)
				break
			}
		}
	}
}
