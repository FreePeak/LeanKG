package indexgate

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// The recorded head is the truthful signal where the clocks mislead.
func TestDecideHeadSync(t *testing.T) {
	const written = int64(10_000) // the store's last write
	for _, tc := range []struct {
		name   string
		head   string
		commit int64
		want   Decision
	}{
		{"a store that mirrors HEAD is fresh whatever the commit time", store.HeadSyncMatch, written + 7200, Fresh},
		{"a write after the commit that did not record it is an unfinished run", store.HeadSyncStale, written - 60, Index},
		{"a new commit inside the window stays fresh", store.HeadSyncStale, written + 60, Fresh},
		{"unknown head leaves the time rule", store.HeadSyncUnknown, written - 60, Fresh},
	} {
		st := StoreState{Elements: 1, LastWrite: written, LastWriteOK: true, HeadSync: tc.head}
		if got := Decide(gateCfg(), fakeGit{has: true, commit: tc.commit}, st, false, false); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// An unfinished run is resumed whatever the clock and the recorded head say.
func TestDecideIncomplete(t *testing.T) {
	for _, head := range []string{store.HeadSyncUnknown, store.HeadSyncMatch} {
		st := StoreState{Elements: 1, LastWrite: 10_000, LastWriteOK: true, HeadSync: head, Incomplete: true}
		if got := Decide(gateCfg(), fakeGit{has: true, commit: 1}, st, false, false); got != Index {
			t.Errorf("head %s: %s, want %s", head, got, Index)
		}
	}
}
