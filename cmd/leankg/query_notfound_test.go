package main

import (
	"strings"
	"testing"
)

// A name that is not in the index is an answer on every form: not found, up to
// three suggestions, exit 0, and no embedding advice without an embedder.
func TestQueryNotFoundIsAResult(t *testing.T) {
	dir := indexedRelationsProject(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"IndexDri", "--action", "callers", "--compress"}, "-- not found: IndexDri; did you mean "},
		{[]string{"IndexDri", "--action", "impact", "--compress"}, "-- not found: IndexDri; did you mean "},
		{[]string{"IndexDri", "--action", "search", "--compress"}, "-- not found: IndexDri; did you mean "},
		{[]string{"Qqqzzz", "--action", "context", "--compress"}, "-- not found: Qqqzzz; index fresh\n"},
		{[]string{"a/nope.go", "--action", "impact", "--compress"}, "-- not found: a/nope.go is not in the index; index fresh\n"},
		{[]string{"IndexDri", "--kind", "impact", "--compress"}, "-- not found: IndexDri; did you mean "},
		{[]string{"IndexDri", "--action", "search"}, `"did_you_mean": [`},
		{[]string{"IndexDri", "--action", "context"}, `"did_you_mean": [`},
	} {
		args := append([]string{"query"}, tc.args...)
		stdout, stderr, code := runCLIWith(t, "", []string{"LEANKG_EMBED_PROVIDER="}, append(args, "--project", dir)...)
		if code != 0 || !strings.Contains(stdout, tc.want) || strings.Contains(stdout, "leankg-embed") {
			t.Errorf("%v: exit %d stderr %q\n%s", tc.args, code, stderr, stdout)
		}
	}
	stdout := queryOK(t, dir, "IndexDri", "--action", "callers", "--compress")
	if _, names, _ := strings.Cut(stdout, "did you mean "); strings.Count(names, ",") > 2 {
		t.Errorf("more than three suggestions: %q", stdout)
	}
}
