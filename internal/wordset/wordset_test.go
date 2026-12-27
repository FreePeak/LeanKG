package wordset

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReadSkipsOnlyWhatCannotSpell(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	settleAtOnce(t) // a file's change time cannot be set into the past
	root := t.TempDir()
	old := time.Now().Add(-time.Hour)
	write := func(rel, src string, at time.Time) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	skipped := func(c *Cache, rel string, names ...string) bool {
		t.Helper()
		_, skip, err := c.Read(rel, names)
		if err != nil {
			t.Fatal(err)
		}
		return skip
	}
	write("a.ts", "export const a$load = x.default + this.#secret; größe()", old)
	c := Open(root)
	if skipped(c, "a.ts", "absent") {
		t.Fatal("a file not yet recorded must be read")
	}
	c.Save()
	c = Open(root)
	if !skipped(c, "a.ts", "absent") {
		t.Fatal("a recorded file without the name is not skipped")
	}
	for _, name := range []string{"a$load", "load", ".default", "#secret", "größe", "x", "$"} {
		if skipped(c, "a.ts", "absent", name) {
			t.Errorf("%q is spelt and the file was skipped", name)
		}
	}
	write("a.ts", "absent()", old.Add(time.Minute))
	if skipped(c, "a.ts", "absent") {
		t.Fatal("a changed file must be read")
	}
	settled = time.Minute
	write("new.ts", "b()", old) // an old time of change, changed just now
	skipped(c, "new.ts", "absent")
	if skipped(c, "new.ts", "absent") {
		t.Fatal("a file changed just now is not recorded")
	}
}

func TestSetHoldsEveryWordAndFewOthers(t *testing.T) {
	var b strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&b, "word%d ", i)
	}
	e := entry{bits: setOf([]byte(b.String()))}
	others := 0
	for i := range 2000 {
		if !e.has(fmt.Sprintf("word%d", i)) {
			t.Fatalf("word%d is not held", i)
		}
		if e.has(fmt.Sprintf("other%d", i)) {
			others++
		}
	}
	if others > 30 {
		t.Errorf("%d of 2000 absent words taken for held", others)
	}
}

func TestDamagedSetsAreLeftOut(t *testing.T) {
	c := &Cache{files: map[string]entry{}}
	c.files["a"] = entry{stamp: stamp{size: -1, mtime: -5, ctime: -7, mode: 0o644}, bits: make([]byte, leastBytes)}
	data := c.encode()
	for n := range len(data) {
		got := &Cache{files: map[string]entry{}}
		got.decode(data[:n])
		if len(got.files) != 0 {
			t.Fatalf("a record cut at %d of %d was taken", n, len(data))
		}
	}
	got := &Cache{files: map[string]entry{}}
	got.decode(data)
	if e := got.files["a"]; e.size != -1 || e.mtime != -5 || e.ctime != -7 || e.mode != 0o644 {
		t.Errorf("read back %+v", e)
	}
}

func TestDirFollowsChanges(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	root := t.TempDir()
	old := time.Now().Add(-time.Hour)
	add := func(name string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(root, at, at); err != nil {
			t.Fatal(err)
		}
	}
	list := func() string {
		t.Helper()
		c := Open(root)
		defer c.Save()
		names, err := c.Dir("")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(names, " ")
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	add("b", old)
	for range 2 { // read, then from the record
		if got := list(); got != "b sub/" {
			t.Fatalf("listed %q", got)
		}
	}
	add("a", old.Add(time.Minute))
	if got := list(); got != "a b sub/" {
		t.Fatalf("after a new file %q", got)
	}
}

// A replacement can keep the size, the mode and the time of change of a file, as
// an unpacked archive or a copy that preserves times does. The time the file
// system itself last changed it (ctime) cannot be set back.
func TestReplacedFileWithTheSameSizeModeAndTimeIsRead(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no change time on this platform")
	}
	t.Setenv("LEANKG_HOME", t.TempDir())
	settleAtOnce(t)
	root := t.TempDir()
	path := filepath.Join(root, "a.ts")
	old := time.Now().Add(-time.Hour)
	write := func(to, src string) {
		t.Helper()
		if err := os.WriteFile(to, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(to, old, old); err != nil {
			t.Fatal(err)
		}
	}
	skipped := func(c *Cache) bool {
		t.Helper()
		_, skip, err := c.Read("a.ts", []string{"wanted"})
		if err != nil {
			t.Fatal(err)
		}
		return skip
	}
	write(path, "unused()")
	c := Open(root)
	skipped(c)
	if !skipped(c) {
		t.Fatal("a recorded file without the name is not skipped")
	}
	time.Sleep(20 * time.Millisecond) // past the step of the file system's clock
	write(path+".new", "wanted()")
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	if skipped(c) {
		t.Fatal("a replaced file was skipped")
	}
}

// settleAtOnce records a file however lately it changed.
func settleAtOnce(t *testing.T) {
	was := settled
	settled = 0
	t.Cleanup(func() { settled = was })
}
