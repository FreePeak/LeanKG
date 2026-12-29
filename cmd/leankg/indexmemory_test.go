package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIndexMemoryLimit(t *testing.T) {
	for env, want := range map[string]uint64{"": 2048 << 20, "300": 300 << 20, "0": 0, "x": 2048 << 20} {
		t.Setenv("LEANKG_INDEX_MAX_MB", env)
		if got := indexMemoryLimit(); got != want {
			t.Errorf("LEANKG_INDEX_MAX_MB=%q: %d, want %d", env, got, want)
		}
	}
}

func TestAnIndexThatNeedsTooMuchMemoryIsEnded(t *testing.T) {
	hit := make(chan string, 1)
	stop := guardIndexMemory(128<<20, func(s string) { hit <- s })
	defer stop()
	held := make([]byte, 200<<20)
	for i := 0; i < len(held); i += 4096 {
		held[i] = 1
	}
	select {
	case s := <-hit:
		if !strings.Contains(s, "128 MB") || !strings.Contains(s, "incomplete") {
			t.Fatalf("reason = %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("200 MB were held under a limit of 128 MB and nothing happened")
	}
	runtime.KeepAlive(held)
}
