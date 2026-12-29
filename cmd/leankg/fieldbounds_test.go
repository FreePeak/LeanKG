package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// fakeChild puts a script in the place of the child for the length of t.
func fakeChild(t *testing.T, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "child")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	real := indexExe
	t.Cleanup(func() { indexExe = real })
	indexExe = func() (string, error) { return path, nil }
}

// The child gets the few variables it needs and no other.
func TestFieldChildEnvironment(t *testing.T) {
	t.Setenv("LEANKG_PROBE_SECRET", "hidden")
	t.Setenv("LEANKG_HOME", t.TempDir())
	got := filepath.Join(t.TempDir(), "env")
	fakeChild(t, "/usr/bin/env > '"+got+"'\necho '{}'\n")
	if _, err := childFields(context.Background(), core.FieldRequest{}); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(env)), "\n") {
		name, _, _ := strings.Cut(line, "=")
		// The last three are the shell's own.
		if !strings.Contains(" HOME PATH TMPDIR LEANKG_HOME PWD SHLVL _ ", " "+name+" ") {
			t.Errorf("the child has %s", name)
		}
	}
	if !strings.Contains(string(env), "LEANKG_HOME=") {
		t.Errorf("no LEANKG_HOME:\n%s", env)
	}
}

// Two field questions run and eight wait; the next is told at once.
func TestFieldChildQueue(t *testing.T) {
	fakeChild(t, "echo '{}'\n")
	for range 2 {
		fieldSlots <- struct{}{}
	}
	defer func() {
		for range 2 {
			<-fieldSlots
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	waiting := make(chan error)
	for range 10 {
		go func() {
			_, err := childFields(ctx, core.FieldRequest{})
			waiting <- err
		}()
	}
	// With the two slots held, all ten wait: the next one is over the limit.
	var busy []error
	for range 2 {
		busy = append(busy, <-waiting)
	}
	cancel()
	for _, err := range busy {
		if err == nil || !strings.Contains(err.Error(), "busy") {
			t.Errorf("over the limit: %v", err)
		}
	}
	for range 8 {
		if err := <-waiting; err == nil || strings.Contains(err.Error(), "busy") {
			t.Errorf("a waiting question: %v", err)
		}
	}
}
