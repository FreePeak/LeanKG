package store

// Reading the text git holds (blobtext.go). The working file serves when its
// bytes are the indexed blob, which starts no process; else one git cat-file
// per handle, which fetches nothing. Both are checked against the blob id, and
// only paths of the project's own indexed directory are read.

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/gitobj"
)

// blobMark leads the content the code_elements view gives for an element whose
// text git holds; the length and bytes of the blob id and the operations of
// the text follow.
const blobMark = "\x00leankg:blob\x00"

func blobContent(oid, ops []byte) []byte {
	out := append([]byte(blobMark), byte(len(oid)))
	return append(append(out, oid...), ops...)
}

const (
	blobsKept = 8 // the elements of a file are read together
)

// gitText is what a handle keeps to read the text git holds.
type gitText struct {
	mu     sync.Mutex
	reader *gitobj.Reader // started by the first text the working tree cannot give
	root   string         // where it runs
	oids   [blobsKept]string
	blobs  [blobsKept][]byte
	next   int
}

func (t *gitText) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stop()
}

func (t *gitText) stop() {
	if t.reader != nil {
		_ = t.reader.Close()
		t.reader = nil
	}
}

// indexRoot is the directory this project was indexed from, "" when unknown.
func (s *Store) indexRoot(ctx context.Context) (string, error) {
	root, _, err := s.KVGet(ctx, IndexKVNamespace, RootKVKey)
	return root, err
}

// readElements reads the element columns and then the text of the files git
// holds. It closes rows.
func (s *Store) readElements(ctx context.Context, rows *sql.Rows) ([]Element, error) {
	out, err := scanElements(rows)
	if err := cmp.Or(err, rows.Close()); err != nil {
		return nil, err
	}
	return out, s.fillText(ctx, len(out), func(i int) *Element { return &out[i] })
}

// readMatches is readElements for scored hits.
func (s *Store) readMatches(ctx context.Context, rows *sql.Rows) ([]FuzzyMatch, error) {
	out, err := scanFuzzyMatches(rows)
	if err := cmp.Or(err, rows.Close()); err != nil {
		return nil, err
	}
	return out, s.fillMatches(ctx, out)
}

func (s *Store) fillMatches(ctx context.Context, m []FuzzyMatch) error {
	return s.fillText(ctx, len(m), func(i int) *Element { return &m[i].Element })
}

// fillText replaces the blob contents among the n elements at(i) with their
// text. Call it with no rows open.
func (s *Store) fillText(ctx context.Context, n int, at func(int) *Element) error {
	var held []*Element
	for i := range n {
		if e := at(i); strings.HasPrefix(e.Content, blobMark) {
			held = append(held, e)
		}
	}
	if len(held) == 0 {
		return nil
	}
	// File by file, so that each blob is read once.
	slices.SortStableFunc(held, func(a, b *Element) int { return strings.Compare(a.FilePath, b.FilePath) })
	read := s.textRead()
	for _, e := range held {
		text, reason := read.resolve(ctx, e.FilePath, e.Content)
		if reason != "" {
			e.Content = missingNotice(reason)
			continue
		}
		e.Content = text
	}
	return ctx.Err()
}

// textRead is one read's view of the repository: it remembers the last file and
// that git failed, so one request starts git once.
type textRead struct {
	s         *Store // names the root, when it is not given
	held      *gitText
	root      string
	rooted    bool // root is the one to read
	path, oid string
	blob      []byte
	reason    string
	broken    string // why git cannot be asked again
}

func (s *Store) textRead() *textRead { return &textRead{s: s, held: &s.gitText} }

// resolve is the text of a content the view gave: content itself, or for the
// blob form the text it stands for, or why that cannot be read.
func (r *textRead) resolve(ctx context.Context, path, content string) (string, string) {
	mark, ok := strings.CutPrefix(content, blobMark)
	if !ok || mark == "" || int(mark[0]) >= len(mark) {
		return content, ""
	}
	oid, rest := mark[1:1+int(mark[0])], mark[1+int(mark[0]):]
	if oid == "" { // a kept text that starts with the mark (elementText)
		return rest, ""
	}
	text, reason := r.text(ctx, path, []byte(oid), []byte(rest))
	return string(text), reason
}

// text is what ops say of the file at path indexed as the blob oid, or why it
// cannot be read.
func (r *textRead) text(ctx context.Context, path string, oid, ops []byte) ([]byte, string) {
	if !r.rooted {
		// Asked here, with no rows open, and only when git holds a text.
		r.root, _ = r.s.indexRoot(ctx)
		r.rooted = true
	}
	if id := hex.EncodeToString(oid); path != r.path || id != r.oid {
		r.path, r.oid = path, id
		r.blob, r.reason = r.read(ctx, path, id)
	}
	reason := r.reason
	var out []byte
	if reason == "" {
		var ok bool
		if out, ok = applyOps(ops, r.blob); !ok {
			reason = "the stored text is damaged"
		}
	}
	if reason != "" {
		noteMiss(ctx, reason)
	}
	return out, reason
}

func (r *textRead) read(ctx context.Context, path, oid string) ([]byte, string) {
	t := r.held
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := slices.Index(t.oids[:], oid); i >= 0 {
		return t.blobs[i], ""
	}
	blob := workFile(r.root, path)
	if blob == nil || !gitobj.IsBlob(oid, blob) {
		var reason string
		if blob, reason = r.fromGit(ctx, oid); reason != "" {
			return nil, reason
		}
	}
	t.oids[t.next], t.blobs[t.next] = oid, blob
	t.next = (t.next + 1) % blobsKept
	return blob, ""
}

// workFile is the regular file at path under root, nil when there is none. The
// path cannot leave root, through a link either.
func workFile(root, path string) []byte {
	if root == "" {
		return nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer dir.Close()
	info, err := dir.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > gitobj.MaxBlobBytes {
		return nil
	}
	b, err := dir.ReadFile(path)
	if err != nil {
		return nil
	}
	return b
}

// fromGit asks git for the blob. The caller holds the lock of the handle's
// reader.
func (r *textRead) fromGit(ctx context.Context, oid string) ([]byte, string) {
	if r.broken != "" {
		return nil, r.broken
	}
	t := r.held
	if r.root == "" {
		return nil, "the indexed directory is not recorded"
	}
	if _, err := os.Stat(r.root); err != nil {
		return nil, "the indexed directory is gone"
	}
	// Without this, git would answer from a repository above the directory.
	if _, err := os.Lstat(filepath.Join(r.root, ".git")); err != nil {
		return nil, "the file changed and is in no repository"
	}
	if t.root != r.root {
		t.stop()
	}
	if t.reader == nil {
		// The process lives as long as the handle; each read ends with its ctx.
		rd, err := gitobj.NewLocalReader(context.WithoutCancel(ctx), r.root)
		if err != nil {
			r.broken = "git is not available"
			return nil, r.broken
		}
		t.reader, t.root = rd, r.root
	}
	stop := context.AfterFunc(ctx, t.reader.Kill)
	blob, err := t.reader.Read(oid)
	killed := !stop()
	switch {
	case errors.Is(err, gitobj.ErrMissing):
		return nil, "git no longer has the indexed version"
	case errors.Is(err, gitobj.ErrTooLarge):
		return nil, "the indexed version is over the size limit"
	case err != nil || killed:
		t.stop()
		r.broken = "git could not read the indexed version"
		return nil, r.broken
	case !gitobj.IsBlob(oid, blob):
		return nil, "git gives other bytes than were indexed"
	}
	return blob, ""
}
