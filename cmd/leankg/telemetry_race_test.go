package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// blockingRecorder is a Recorder whose flush never finishes until block closes.
type blockingRecorder struct {
	telemetry.Nop
	block <-chan struct{}
}

func (b blockingRecorder) Close() error {
	<-b.block
	return nil
}

// TestCloseTelemetryAbandonsBlockedFlush pins the shutdown bound: a ledger flush
// that never returns must not hold the process. closeTelemetryWithin returns at
// the budget and writes one line naming the abandoned flush.
func TestCloseTelemetryAbandonsBlockedFlush(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	telemetryRec.set(blockingRecorder{block: block})
	t.Cleanup(func() { telemetryRec.set(telemetry.Nop{}) })

	var out bytes.Buffer
	closeTelemetryWithin(20*time.Millisecond, &out)
	if !strings.Contains(out.String(), "abandoned") {
		t.Fatalf("stderr = %q, want one line naming the abandoned flush", out.String())
	}
}

// TestCloseTelemetryQuietWhenFlushFinishes pins the normal path: a flush that
// returns within the budget writes nothing.
func TestCloseTelemetryQuietWhenFlushFinishes(t *testing.T) {
	telemetryRec.set(telemetry.Nop{})
	t.Cleanup(func() { telemetryRec.set(telemetry.Nop{}) })

	var out bytes.Buffer
	closeTelemetryWithin(time.Second, &out)
	if out.Len() != 0 {
		t.Fatalf("stderr = %q, want nothing when the flush finishes", out.String())
	}
}

// TestCloseTelemetryBeforeWaitsOnlyTheFloorWhenDeadlinePassed pins the shared
// budget: a run that has used its deadline still gives a blocked flush the
// floor, and the abandon line names that floor.
func TestCloseTelemetryBeforeWaitsOnlyTheFloorWhenDeadlinePassed(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	telemetryRec.set(blockingRecorder{block: block})
	t.Cleanup(func() { telemetryRec.set(telemetry.Nop{}) })

	var out bytes.Buffer
	start := time.Now()
	closeTelemetryBefore(time.Now().Add(-time.Second), &out)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("flush waited %v past a passed deadline, want about the %v floor", elapsed, telemetryFlushFloor)
	}
	if !strings.Contains(out.String(), "within "+telemetryFlushFloor.String()) {
		t.Errorf("stderr = %q, want the abandon line naming the %v floor", out.String(), telemetryFlushFloor)
	}
}
