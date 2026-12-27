package telemetry

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func consentAt(t *testing.T, home string, level Level) {
	t.Helper()
	cfg := Config{Capture: level, RetentionDays: 30, MaxBodyBytes: 1024,
		Consent: Consent{GrantedAt: time.Now(), GrantedBy: "cli", Version: ConsentVersion}}
	if err := SaveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
}

// recorded returns "tool:args" of every call in the ledger.
func recorded(t *testing.T, home string) []string {
	t.Helper()
	st, err := OpenStore(context.Background(), home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	calls, err := st.Calls(t.Context(), CallFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, c := range calls {
		out = append(out, c.Tool+":"+c.ArgsRedacted)
	}
	slices.Sort(out)
	return out
}

// A recorder that is already running follows telemetry.yaml on the next call,
// with no signal and no restart.
func TestOpenRecorderFollowsTheConsentFile(t *testing.T) {
	home := homeDir(t)
	t.Setenv("LEANKG_TELEMETRY", "")
	consentAt(t, home, Bodies)
	rec, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	record := func(tool string) {
		rec.RecordCall(CallEvent{Transport: TransportStdio, Tool: tool, ArgsRedacted: "q"})
		time.Sleep(2 * flushInterval) // let the writer store it
	}
	record("a-bodies")
	consentAt(t, home, Metadata)
	if got := rec.Level(); got != Metadata {
		t.Errorf("level after lowering = %q, want metadata", got)
	}
	record("b-metadata")
	consentAt(t, home, Off)
	record("c-off")
	consentAt(t, home, Bodies)
	if err := os.WriteFile(ConfigPath(home), []byte("capture: [bodies\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	record("d-damaged")
	consentAt(t, home, Bodies)
	if err := os.Chmod(ConfigPath(home), 0); err != nil {
		t.Fatal(err)
	}
	record("e-unreadable")
	if err := os.Remove(ConfigPath(home)); err != nil {
		t.Fatal(err)
	}
	record("f-removed")
	consentAt(t, home, Bodies)
	record("g-again")
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	want := []string{"a-bodies:q", "b-metadata:", "g-again:q"}
	if got := recorded(t, home); !slices.Equal(got, want) {
		t.Fatalf("ledger = %q, want %q", got, want)
	}
}

// A process that started with capture off creates nothing until consent is
// given, then records without a restart.
func TestOpenRecorderStartedOffFollowsAGrant(t *testing.T) {
	home := homeDir(t)
	t.Setenv("LEANKG_TELEMETRY", "")
	rec, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	rec.RecordCall(CallEvent{Transport: TransportStdio, Tool: "before"})
	assertNoTelemetryFiles(t, home)
	consentAt(t, home, Metadata)
	rec.RecordCall(CallEvent{Transport: TransportStdio, Tool: "after"})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	if got := recorded(t, home); !slices.Equal(got, []string{"after:"}) {
		t.Fatalf("ledger = %q", got)
	}
}

// What is still queued when recording is turned off is not written, so a purge
// that goes with it stays purged.
func TestOpenRecorderDropsTheQueueOnOff(t *testing.T) {
	home := homeDir(t)
	t.Setenv("LEANKG_TELEMETRY", "")
	consentAt(t, home, Bodies)
	rec, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	rec.RecordCall(CallEvent{Transport: TransportStdio, Tool: "queued", ArgsRedacted: "q"})
	consentAt(t, home, Off)
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	if got := recorded(t, home); len(got) != 0 {
		t.Fatalf("ledger = %q, want empty", got)
	}
}

func BenchmarkLevelFollowsConsent(b *testing.B) {
	home := b.TempDir()
	b.Setenv("LEANKG_TELEMETRY", "")
	cfg := Config{Capture: Bodies, Consent: Consent{GrantedAt: time.Now(), Version: ConsentVersion}}
	if err := SaveConfig(home, cfg); err != nil {
		b.Fatal(err)
	}
	rec, err := Open(context.Background(), home)
	if err != nil {
		b.Fatal(err)
	}
	defer rec.Close()
	for b.Loop() {
		if rec.Level() != Bodies {
			b.Fatal("level")
		}
	}
}

// A purge deletes the ledger's files. A recorder that is already running, in
// this process or another, writes to the new ledger, not to the deleted one.
func TestOpenRecorderRecordsAfterAPurge(t *testing.T) {
	home := homeDir(t)
	t.Setenv("LEANKG_TELEMETRY", "")
	consentAt(t, home, Metadata)
	var recs []Recorder
	for range 2 {
		rec, err := Open(context.Background(), home)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rec)
	}
	record := func(tool string) {
		for _, rec := range recs {
			rec.RecordCall(CallEvent{Transport: TransportStdio, Tool: tool})
		}
		time.Sleep(2 * flushInterval)
	}
	record("before")
	consentAt(t, home, Off)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(DBPath(home) + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	record("while-off")
	consentAt(t, home, Metadata)
	record("after")
	for _, rec := range recs {
		if err := rec.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := recorded(t, home); !slices.Equal(got, []string{"after:", "after:"}) {
		t.Fatalf("ledger = %q, want one row from each recorder", got)
	}
}
