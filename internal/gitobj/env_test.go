package gitobj

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

func TestGitIgnoresTheRepositoryTheCallersEnvironmentNames(t *testing.T) {
	ctx := context.Background()
	root, _, head := twoCommitRepo(t)
	other, _, _ := twoCommitRepo(t)
	gittest.WriteFile(t, other, "c.go", "package c\n")
	gittest.Git(t, other, "add", "-A")
	gittest.Git(t, other, "commit", "-qm", "three")
	dot := filepath.Join(other, ".git")
	for name, value := range map[string]string{
		"GIT_DIR": dot, "GIT_WORK_TREE": other, "GIT_COMMON_DIR": dot,
		"GIT_OBJECT_DIRECTORY": filepath.Join(dot, "objects"), "GIT_INDEX_FILE": filepath.Join(dot, "index"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": filepath.Join(dot, "objects"),
	} {
		t.Setenv(name, value)
	}
	if got, ok, err := HeadCommit(ctx, root); err != nil || !ok || got != head {
		t.Fatalf("HeadCommit = %q, %v, %v; want %q", got, ok, err, head)
	}
	blobs, err := ListHEAD(ctx, root)
	if err != nil || len(blobs) != 2 {
		t.Fatalf("ListHEAD = %v, %v; want the 2 files of root", blobs, err)
	}
	changes, err := WorktreeChanges(ctx, root)
	if err != nil || len(changes) != 0 {
		t.Fatalf("WorktreeChanges = %v, %v; want none", changes, err)
	}
	rd, err := NewReader(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	if _, err := rd.Read(blobs[0].OID); err != nil {
		t.Fatal(err)
	}
}

func TestReadsOfAPartialCloneRunNothingItsConfigNames(t *testing.T) {
	ctx := context.Background()
	origin, base, head := twoCommitRepo(t)
	clone := gittest.PartialClone(t, origin)
	marks := t.TempDir()
	mark := func(name string) string { return "touch '" + filepath.Join(marks, name) + "'; " }
	gittest.Git(t, clone, "config", "remote.origin.uploadpack", mark("uploadpack")+"git-upload-pack")
	hook := filepath.Join(marks, "monitor.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+mark("fsmonitor")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "config", "core.fsmonitor", hook)

	blobs, err := ListHEAD(ctx, clone)
	if err != nil || len(blobs) != 2 || blobs[0].Size != -1 {
		t.Fatalf("ListHEAD = %v, %v; want 2 blobs of unknown size", blobs, err)
	}
	if _, err := WorktreeChanges(ctx, clone); err != nil {
		t.Fatal(err)
	}
	if _, _, err := HeadPaths(ctx, clone); err != nil {
		t.Fatal(err)
	}
	// Both need blobs the clone does not hold: an error, never a short answer.
	if got, err := DiffHunks(ctx, clone, base, head); err == nil {
		t.Errorf("DiffHunks = %v, want an error", got)
	}
	if got, err := History(ctx, clone, HistoryOptions{}); err == nil {
		t.Errorf("History = %v, want an error", got)
	}
	for _, name := range []string{"uploadpack", "fsmonitor"} {
		if _, err := os.Stat(filepath.Join(marks, name)); err == nil {
			t.Errorf("the configured %s command ran", name)
		}
	}
}

func TestReadRefusesABlobOverTheFileLimit(t *testing.T) {
	ctx := context.Background()
	root, _, _ := twoCommitRepo(t)
	gittest.WriteFile(t, root, "big", strings.Repeat("x", MaxBlobBytes+1))
	gittest.Git(t, root, "add", "big")
	gittest.Git(t, root, "commit", "-qm", "big")
	rd, err := NewReader(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	if b, err := rd.Read(gittest.Git(t, root, "rev-parse", "HEAD:big")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Read = %d bytes, %v; want ErrTooLarge", len(b), err)
	}
	if b, err := rd.Read(gittest.Git(t, root, "rev-parse", "HEAD:a.go")); err != nil || string(b) != "package a\n" {
		t.Fatalf("the reader is not usable afterwards: %q, %v", b, err)
	}
}
