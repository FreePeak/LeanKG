package main

import (
	"strings"
	"testing"
)

// A call through another package's interface reaches the types that satisfy it,
// common method names included, and past the index's implementer cap.
func TestCallersFollowDispatchThroughAnotherPackagesInterface(t *testing.T) {
	files := map[string]string{
		"go.mod":      "module ex\n",
		"info/i.go":   "package info\n\ntype Info interface {\n\tName() string\n\tSize() int\n}\n\ntype Named interface{ Name() string }\n",
		"use/use.go":  "package use\n\nimport \"ex/info\"\n\nfunc Show(i info.Info) string { return i.Name() }\n\nfunc Label(n info.Named) string { return n.Name() }\n",
		"disk/d.go":   "package disk\n\ntype File struct{}\n\nfunc (File) Name() string { return \"\" }\n\nfunc (File) Size() int { return 0 }\n",
		"plain/p.go":  "package plain\n\ntype Tag struct{}\n\nfunc (Tag) Name() string { return \"\" }\n",
		"big/huge.go": "package big\n\nimport \"ex/disk\"\n\n// " + strings.Repeat("x", 1<<20) + "\nfunc Huge() { disk.File{}.Size() }\n",
	}
	dir := writeFiles(t, files)
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	out := queryOK(t, dir, "disk.File.Name", "--action", "callers", "--compress")
	if !strings.Contains(out, "use/use.go:5 Show calls d1 ?iface") {
		t.Fatalf("Show calls Name through Info: %q", out)
	}
	// One method is too little to tell who satisfies it: listed, not claimed.
	if !strings.Contains(out, "use/use.go:7 Label possible") || strings.Contains(out, "complete") {
		t.Fatalf("Label stays open: %q", out)
	}
	// Tag has no Size, so it is no Info.
	out = queryOK(t, dir, "plain.Tag.Name", "--action", "callers", "--compress")
	if strings.Contains(out, "Show calls") {
		t.Fatalf("Tag does not satisfy Info: %q", out)
	}
	// A large Go file is generated source; its calls count.
	out = queryOK(t, dir, "disk.File.Size", "--action", "callers", "--compress")
	if !strings.Contains(out, "big/huge.go:6 Huge calls") {
		t.Fatalf("the large file calls Size: %q", out)
	}
}
