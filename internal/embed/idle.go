package embed

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// sidecarNamespace records, per model, the sidecar command line whose vectors
// the collection last took.
const sidecarNamespace = "embed_sidecar"

// spawns reports whether Start would run a sidecar for c.
func (c Config) spawns() bool { return c.providerName() == ProviderLocal && c.BaseURL == "" }

// SpawnIdle reports that starting cfg's sidecar over st would be for nothing:
// no element needs a vector and the configuration cannot have changed the
// collection's identity. An unpinned model reports its revision only once it is
// running, so for it the command line (and the files it names) must be the one
// RecordSpawn saved. Anything unreadable answers false, and Start reports it.
func SpawnIdle(ctx context.Context, st Store, cfg Config) bool {
	if !cfg.spawns() {
		return false
	}
	p, _, err := build(cfg)
	if err != nil {
		return false
	}
	if n, err := IncrementalBacklog(ctx, st, p); err != nil || n != 0 {
		return false
	}
	want := StampOf(p)
	cur, err := st.Stamp(ctx, want.ModelID)
	if err != nil {
		return false
	}
	if cur == nil {
		return true // nothing embeddable and nothing embedded
	}
	if !cfg.localPinned() {
		spec, _, err := st.KVGet(ctx, sidecarNamespace, want.ModelID)
		if err != nil || spec != sidecarSpec(cfg.Sidecar) {
			return false
		}
		want.Revision = cur.Revision
	}
	return cur.TextCap > 0 && cur.Matches(want)
}

// RecordSpawn saves what SpawnIdle compares, after a run that succeeded.
func RecordSpawn(ctx context.Context, st Store, cfg Config) error {
	if !cfg.spawns() {
		return nil
	}
	return st.KVSet(ctx, sidecarNamespace, cfg.localModelID(), sidecarSpec(cfg.Sidecar))
}

// sidecarSpec is the command line plus the size and mtime of every file it
// names, so a model replaced under the same path reads as a change.
func sidecarSpec(c SidecarConfig) string {
	var b strings.Builder
	for _, arg := range append([]string{c.Command}, c.Args...) {
		fmt.Fprintf(&b, "%q", arg)
		info, err := os.Stat(arg)
		if _, value, ok := strings.Cut(arg, "="); err != nil && ok {
			info, err = os.Stat(value) // --model=/path
		}
		if err == nil && info.Mode().IsRegular() {
			fmt.Fprintf(&b, "(%d@%d)", info.Size(), info.ModTime().UnixNano())
		}
		b.WriteByte(' ')
	}
	return b.String()
}
