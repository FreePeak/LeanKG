package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// `query X` is the search ladder: it honours --limit, says when it cut, and
// keeps its JSON form, a list of whole elements.
func TestPlainQueryUsesTheLadder(t *testing.T) {
	dir := indexedRelationsProject(t)

	out := queryOK(t, dir, "IndexDir", "--compress", "--limit", "1")
	if strings.Count(out, "a.go:")+strings.Count(out, "b.go:") != 1 || !strings.HasSuffix(out, "-- cut; index fresh\n") {
		t.Errorf("limit 1: %q", out)
	}
	whole := queryOK(t, dir, "IndexDir", "--compress")
	if strings.Count(whole, "\n") != 2 || strings.Contains(whole, "-- ") {
		t.Errorf("whole: %q", whole)
	}
	if viaAction := queryOK(t, dir, "IndexDir", "--action", "search", "--compress"); viaAction != whole {
		t.Errorf("--action search differs:\n%s\n%s", viaAction, whole)
	}

	stdout, stderr, code := runCLI(t, "query", "IndexDir", "--limit", "1", "--project", dir)
	var els []map[string]any
	if code != 0 || json.Unmarshal([]byte(stdout), &els) != nil || len(els) != 1 || els[0]["content"] == nil || !strings.Contains(stderr, "cut") {
		t.Errorf("json limit: exit %d stderr %q\n%s", code, stderr, stdout)
	}

	// A name the index does not hold is not found, with the near name suggested.
	const miss = "-- not found: useOthe; did you mean b/b.go::useOther?\n"
	if out := queryOK(t, dir, "useOthe", "--compress"); out != miss {
		t.Errorf("ladder: %q, want %q", out, miss)
	}
	stdout, stderr, code = runCLI(t, "query", "IndexDri", "--project", dir)
	if code != 0 || strings.TrimSpace(stdout) != "[]" || !strings.Contains(stderr, "not found: IndexDri; did you mean ") {
		t.Errorf("json miss: exit %d stderr %q stdout %q", code, stderr, stdout)
	}
	if out := queryOK(t, dir, "IndexDri", "--compress"); !strings.HasPrefix(out, "-- not found: IndexDri; did you mean ") {
		t.Errorf("compact miss: %q", out)
	}
}
