package pathguard

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The reader takes a regular file below the root and nothing else: no link, in
// or out, no FIFO, no file over the limit.
func TestReadFile(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, at string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(root, at)); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "a", "in.go"), "inside")
	write(filepath.Join(root, "locked.go"), "locked")
	write(filepath.Join(out, "secret.go"), "outside")
	link(filepath.Join(out, "secret.go"), "out.go")
	link(out, "outdir")
	link(filepath.Join("a", "in.go"), "inlink.go")
	link("a", "indir")
	link("/dev/zero", "zero.go")
	if err := syscall.Mkfifo(filepath.Join(root, "pipe.go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "locked.go"), 0); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{"a/in.go"} {
		if src, err := ReadFile(root, rel, 6); err != nil || string(src) != "inside" {
			t.Errorf("%s = %q, %v", rel, src, err)
		}
	}
	for rel, want := range map[string]error{
		"out.go": ErrLink, "outdir/secret.go": ErrLink, "inlink.go": ErrLink,
		"indir/in.go": ErrLink, "zero.go": ErrLink, "pipe.go": ErrNotRegular,
		"a": ErrNotRegular, "gone.go": fs.ErrNotExist, "../x": fs.ErrInvalid,
	} {
		if src, err := ReadFile(root, rel, 100); src != nil || !errors.Is(err, want) {
			t.Errorf("%s = %q, %v; want %v", rel, src, err, want)
		}
	}
	if _, err := ReadFile(root, "a/in.go", 5); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
	if os.Geteuid() != 0 {
		if _, err := ReadFile(root, "locked.go", 100); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("locked: %v", err)
		}
	}
	if err := CheckDir(root, "a"); err != nil {
		t.Errorf("CheckDir(a): %v", err)
	}
	if err := CheckDir(root, "outdir"); !errors.Is(err, ErrLink) {
		t.Errorf("CheckDir(outdir): %v", err)
	}
	// A configuration file is read through a link that stays inside.
	if src, err := ReadInside(root, "inlink.go", 100); err == nil && string(src) != "inside" {
		t.Errorf("inlink = %q", src)
	}
	for _, rel := range []string{"out.go", "outdir/secret.go", "zero.go", "pipe.go"} {
		if src, err := ReadInside(root, rel, 100); err == nil {
			t.Errorf("ReadInside(%s) = %q", rel, src)
		}
	}
}

// Nothing is kept open or remembered between two reads: a folder replaced by a
// link in the middle of an answer is refused by the next one. A project folder
// reached through a link is read, and followed where it then points.
func TestReadFileAfterAChange(t *testing.T) {
	base, out := t.TempDir(), t.TempDir()
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for dir, text := range map[string]string{filepath.Join(base, "one"): "one", filepath.Join(base, "two"): "two", out: "outside"} {
		must(os.MkdirAll(filepath.Join(dir, "a"), 0o755))
		must(os.WriteFile(filepath.Join(dir, "a", "f.go"), []byte(text), 0o644))
	}
	linked := filepath.Join(base, "current")
	must(os.Symlink("one", linked))
	want := func(root, text string) {
		t.Helper()
		for _, read := range []func(string, string, int64) ([]byte, error){ReadFile, ReadInside} {
			if src, err := read(root, "a/f.go", 100); err != nil || string(src) != text {
				t.Errorf("%s = %q, %v; want %q", root, src, err, text)
			}
		}
	}
	want(filepath.Join(base, "one"), "one")
	want(linked, "one")
	must(os.Remove(linked))
	must(os.Symlink("two", linked))
	want(linked, "two")
	for _, root := range []string{filepath.Join(base, "one"), linked} {
		at := filepath.Join(root, "a")
		must(os.RemoveAll(at))
		must(os.Symlink(filepath.Join(out, "a"), at))
		if src, err := ReadFile(root, "a/f.go", 100); !errors.Is(err, ErrLink) {
			t.Errorf("%s = %q, %v; want a refused link", root, src, err)
		}
		if src, err := ReadInside(root, "a/f.go", 100); err == nil {
			t.Errorf("ReadInside(%s) = %q", root, src)
		}
	}
}
