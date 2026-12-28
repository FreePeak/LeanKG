// Package wordset tells which files of a project may spell a name without
// opening them. An answer that looks for unresolved uses has to look in every
// file, and opening ten thousand of them was most of its time; a file's size
// and time of change are many times cheaper to ask for.
//
// For each file it keeps a Bloom filter of the file's words, the runs of ASCII
// letters, digits and "_", under the size, mode and times the file then had. A
// file that changed is read again, so the sets only ever save work: they answer
// "may hold" or "does not hold", never "holds". The names in each directory are
// kept the same way. They are a file under the
// per-user LeanKG directory and not in the repository, which must not be able
// to say what its own files hold.
package wordset

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

const (
	magic      = "leankg words 2\n"
	bitsAWord  = 12 // with probes, one word in 300 is taken for held
	probes     = 4
	leastBytes = 8
	// searchLimit is the most of one file that is read into memory.
	searchLimit = 64 << 20
)

// A file changed this short a time ago is not recorded: a file system with
// coarse times could change it again and show the same ones. A variable for the
// tests.
var settled = 2 * time.Second

// stamp is what a record of a file is trusted under. ctime, where the platform
// has it, moves with every change and cannot be set back, so a replacement that
// keeps size, mode and mtime is seen (git's core.trustctime).
type stamp struct {
	size, mtime, ctime int64
	mode               fs.FileMode
}

func stampOf(info fs.FileInfo) stamp {
	return stamp{size: info.Size(), mtime: info.ModTime().UnixNano(), ctime: changeTime(info), mode: info.Mode()}
}

// settledAt reports that the file has not changed for long enough to be recorded.
func (s stamp) settledAt(now time.Time) bool {
	return now.Sub(time.Unix(0, max(s.mtime, s.ctime))) > settled
}

type entry struct {
	stamp
	bits []byte
}

// Cache is the word sets of one project, safe for concurrent use.
type Cache struct {
	root, path string
	mu         sync.RWMutex
	files      map[string]entry
	dirty      bool
}

// Open reads the word sets of the project at root. None, or unreadable ones,
// is an empty cache.
func Open(root string) *Cache {
	sum := sha256.Sum256([]byte(root))
	c := &Cache{root: root, path: filepath.Join(leankghome.Dir(), "words", hex.EncodeToString(sum[:8])), files: map[string]entry{}}
	if data, err := os.ReadFile(c.path); err == nil {
		c.decode(data)
	}
	return c
}

// Read is the content of the file rel of the project, or skip set when it is
// recorded as holding none of names and has not changed since. Without names it
// is always read. A path that leaves the project is not.
func (c *Cache) Read(rel string, names []string) (src []byte, skip bool, err error) {
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return nil, false, fs.ErrInvalid
	}
	full := filepath.Join(c.root, filepath.FromSlash(rel))
	info, err := os.Stat(full)
	if err != nil {
		// A link on the way may lead to a place without the file: the reader
		// says whether it is gone or was not read.
		if _, refusal := c.text(rel); refusal != nil {
			err = refusal
		}
		return nil, false, err
	}
	now := entry{stamp: stampOf(info)}
	c.mu.RLock()
	was, known := c.files[rel]
	c.mu.RUnlock()
	if known = known && was.stamp == now.stamp; known && len(names) > 0 && !slices.ContainsFunc(names, was.has) {
		return nil, true, nil
	}
	src, err = c.text(rel)
	if err == nil && !known && now.settledAt(time.Now()) {
		now.bits = setOf(src)
		c.mu.Lock()
		c.files[rel], c.dirty = now, true
		c.mu.Unlock()
	}
	return src, false, err
}

// text is the content of the file rel: no link is followed, as the index takes
// none. The files an index run left out for their size are searched too, so the
// limit is well above its own.
func (c *Cache) text(rel string) ([]byte, error) {
	return pathguard.ReadFile(c.root, rel, searchLimit)
}

// Holder reports, for the file rel of the project, whether it may spell one of
// the names asked of it, without its content when that is known. The answer is
// the word set's in either case, so it does not depend on what is cached. A
// file that cannot be read may spell anything.
func (c *Cache) Holder(rel string) func(names []string) bool {
	any := func([]string) bool { return true }
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return any
	}
	full := filepath.Join(c.root, filepath.FromSlash(rel))
	info, err := os.Stat(full)
	if err != nil {
		return any
	}
	now := entry{stamp: stampOf(info)}
	c.mu.RLock()
	was, known := c.files[rel]
	c.mu.RUnlock()
	if !known || was.stamp != now.stamp {
		src, err := c.text(rel)
		if err != nil {
			return any
		}
		now.bits = setOf(src)
		if now.settledAt(time.Now()) {
			c.mu.Lock()
			c.files[rel], c.dirty = now, true
			c.mu.Unlock()
		}
		was = now
	}
	return func(names []string) bool { return slices.ContainsFunc(names, was.has) }
}

// Dir is the names in the directory rel of the project ("" is its root) in the
// order os.ReadDir gives, those of directories ending in "/". Only files and
// directories are listed. Reading a directory is many times what asking for its
// time of change is, so the listing is kept while that stands.
func (c *Cache) Dir(rel string) ([]string, error) {
	full := filepath.Join(c.root, filepath.FromSlash(rel))
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	// A record of a directory is told from a file's by the "/" after its path.
	key := rel + "/"
	now := entry{stamp: stampOf(info)}
	c.mu.RLock()
	was, known := c.files[key]
	c.mu.RUnlock()
	if known && was.stamp == now.stamp {
		return strings.FieldsFunc(string(was.bits), func(r rune) bool { return r == 0 }), nil
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range entries {
		switch {
		case d.IsDir():
			names = append(names, d.Name()+"/")
		case d.Type().IsRegular():
			names = append(names, d.Name())
		}
	}
	if now.settledAt(time.Now()) {
		now.bits = []byte(strings.Join(names, "\x00"))
		c.mu.Lock()
		c.files[key], c.dirty = now, true
		c.mu.Unlock()
	}
	return names, nil
}

// Save writes the sets that are new. They only save work, so a failure to
// write them is no failure of the answer.
func (c *Cache) Save() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return
	}
	c.dirty = false
	dir := filepath.Dir(c.path)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone once renamed
	_, err = tmp.Write(c.encode())
	if closed := tmp.Close(); err == nil && closed == nil {
		_ = os.Rename(tmp.Name(), c.path)
	}
}

func (c *Cache) encode() []byte {
	out := []byte(magic)
	for rel, e := range c.files {
		out = binary.AppendUvarint(out, uint64(len(rel)))
		out = append(out, rel...)
		out = binary.AppendVarint(out, e.size)
		out = binary.AppendVarint(out, e.mtime)
		out = binary.AppendVarint(out, e.ctime)
		out = binary.AppendUvarint(out, uint64(e.mode))
		out = binary.AppendUvarint(out, uint64(len(e.bits)))
		out = append(out, e.bits...)
	}
	return out
}

// decode adds the records of data, up to the first that is not whole.
func (c *Cache) decode(data []byte) {
	if len(data) < len(magic) || string(data[:len(magic)]) != magic {
		return
	}
	data = data[len(magic):]
	whole := true
	number := func() uint64 {
		v, n := binary.Uvarint(data)
		if n <= 0 {
			whole, data = false, nil
			return 0
		}
		data = data[n:]
		return v
	}
	signed := func() int64 {
		v := number()
		return int64(v>>1) ^ -int64(v&1)
	}
	bytes := func() []byte {
		n := number()
		if n > uint64(len(data)) {
			whole, data = false, nil
			return nil
		}
		b := data[:n]
		data = data[n:]
		return b
	}
	for len(data) > 0 {
		rel := string(bytes())
		e := entry{stamp: stamp{size: signed(), mtime: signed(), ctime: signed(), mode: fs.FileMode(number())}, bits: bytes()}
		if !whole || !strings.HasSuffix(rel, "/") && len(e.bits) < leastBytes {
			return
		}
		c.files[rel] = e
	}
}

func wordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b|0x20 >= 'a' && b|0x20 <= 'z'
}

// words calls yield with the hash of every word of s until it returns false.
func words[S string | []byte](s S, yield func(uint64) bool) {
	const offset, prime = 14695981039346656037, 1099511628211
	h, in := uint64(offset), false
	for i := 0; i < len(s); i++ {
		if wordByte(s[i]) {
			h, in = (h^uint64(s[i]))*prime, true
		} else if in {
			if !yield(h) {
				return
			}
			h, in = offset, false
		}
	}
	if in {
		yield(h)
	}
}

// bit is the i-th bit of the hash h in a filter of n bytes.
func bit(h uint64, i uint32, n int) (at int, mask byte) {
	b := (uint32(h) + i*(uint32(h>>32)|1)) % uint32(n*8)
	return int(b / 8), 1 << (b % 8)
}

func setOf(src []byte) []byte {
	var hashes []uint64
	words(src, func(h uint64) bool {
		hashes = append(hashes, h)
		return true
	})
	slices.Sort(hashes)
	hashes = slices.Compact(hashes)
	bits := make([]byte, max(leastBytes, len(hashes)*bitsAWord/8))
	for _, h := range hashes {
		for i := range uint32(probes) {
			at, mask := bit(h, i, len(bits))
			bits[at] |= mask
		}
	}
	return bits
}

// has reports that the file may spell name: each word of name is in the set. A
// name that is spelt in the text has its words as words of the text, whatever
// stands around it that is none, so no spelling is missed.
func (e entry) has(name string) bool {
	all := true
	words(name, func(h uint64) bool {
		for i := range uint32(probes) {
			at, mask := bit(h, i, len(e.bits))
			all = all && e.bits[at]&mask != 0
		}
		return all
	})
	return all
}
