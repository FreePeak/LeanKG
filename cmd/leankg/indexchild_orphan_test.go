package main

import (
	"strings"
	"testing"
	"time"
)

// A child whose parent is gone ends, even when its run does not stop.
func TestAnOrphanedWorkerHasADeadline(t *testing.T) {
	cancelled, ended := make(chan struct{}), make(chan int, 1)
	go endWithParent(strings.NewReader(""), 50*time.Millisecond, func() { close(cancelled) }, func(code int) { ended <- code })
	select {
	case code := <-ended:
		<-cancelled // asked to stop first
		if code != 1 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no deadline")
	}
}
