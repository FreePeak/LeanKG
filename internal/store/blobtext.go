package store

// The SQLite store keeps no copy of the text git holds. The text of the elements
// of such a file is written as operations on its blob: copy a run of it, or
// take the bytes that follow (text the blob does not hold). Applied, they give
// byte for byte the text a full copy would hold, whichever extractor cut it.
// An operation is a uvarint, its length shifted left once, with the low bit set
// for a copy (then the offset in the blob follows) and clear for bytes (then
// the bytes follow).

import (
	"bytes"
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/gitobj"
)

// MarkBlob records where the content of each of els lies in blob, the git
// object oid, so that the SQLite store keeps that and not the text.
func MarkBlob(els []Element, oid string, blob []byte) {
	f := OpenBlob(oid, blob)
	if f == nil {
		return
	}
	marks := make([]BlobMark, len(els))
	for i := range els {
		e := &els[i]
		marks[i] = f.Mark(e.Content, e.LineStart, e.LineEnd)
		e.Blob = &marks[i]
	}
}

// OpenBlob is the bytes of the git object oid, to find texts in; nil when blob
// is other bytes (a replace ref), whose texts the store keeps.
func OpenBlob(oid string, blob []byte) *Blob {
	if !gitobj.IsBlob(oid, blob) {
		return nil
	}
	f := newBlob(blob)
	f.marked = &markedFile{oid: oid}
	return f
}

// BlobMark says where the text of one element lies in a git blob. An index run
// holds one per element, so the marks of a file share one buffer of operations.
type BlobMark struct {
	file     *markedFile
	from, to uint32 // its operations in file.ops
}

// markedFile is what the marks of one file share.
type markedFile struct {
	oid string
	ops []byte
}

func (m *BlobMark) blobID() string { return m.file.oid }

func (m *BlobMark) ops() []byte { return m.file.ops[m.from:m.to] }

// Mark says where content, the text of an element of the lines first to last,
// lies in the blob. f is one OpenBlob gave.
func (f *Blob) Mark(content string, first, last int) BlobMark {
	from := len(f.marked.ops)
	f.marked.ops = append(f.marked.ops, f.ops(ValidText(content), first, last)...)
	return BlobMark{file: f.marked, from: uint32(from), to: uint32(len(f.marked.ops))}
}

// Blob finds texts in the bytes of one git object.
type Blob struct {
	blob   []byte
	starts []int            // the offset of each line
	places map[string][]int // line -> offsets; built for the first text that is no single run
	marked *markedFile      // what Mark adds to
}

func newBlob(blob []byte) *Blob {
	f := &Blob{blob: blob, starts: make([]int, 1, bytes.Count(blob, []byte{'\n'})+1)}
	for at := 0; ; {
		i := bytes.IndexByte(blob[at:], '\n')
		if i < 0 {
			return f
		}
		at += i + 1
		f.starts = append(f.starts, at)
	}
}

// holds reports whether text is at offset at of the blob.
func (f *Blob) holds(at int, text string) bool {
	return at+len(text) <= len(f.blob) && string(f.blob[at:at+len(text)]) == text
}

// ops writes text, the content of an element of the lines first to last.
func (f *Blob) ops(text string, first, last int) []byte {
	if text == "" {
		return nil
	}
	// Most texts are whole lines that end at the element's last line (its doc
	// comment leads) or start at its first one.
	for _, line := range [2]int{last - strings.Count(text, "\n"), first} {
		if line >= 1 && line <= len(f.starts) && f.holds(f.starts[line-1], text) {
			return appendCopy(nil, f.starts[line-1], len(text))
		}
	}
	if at := bytes.Index(f.blob, []byte(text)); at >= 0 {
		return appendCopy(nil, at, len(text))
	}
	return f.pieced(text)
}

// pieced writes a text that is no single run of the blob, line by line.
func (f *Blob) pieced(text string) []byte {
	if f.places == nil {
		f.places = map[string][]int{}
		at := 0
		for line := range strings.Lines(string(f.blob)) {
			f.places[line] = append(f.places[line], at)
			at += len(line)
		}
	}
	var ops []byte
	start, n, cursor := 0, 0, 0 // the copy being gathered, and where it ends
	flush := func() {
		if n > 0 {
			ops = appendCopy(ops, start, n)
			n = 0
		}
	}
	for line := range strings.Lines(text) {
		at := -1
		if f.holds(cursor, line) {
			at = cursor
		} else if places := f.places[line]; len(places) > 0 {
			i, _ := slices.BinarySearch(places, cursor)
			at = places[i%len(places)]
		}
		if at < 0 {
			flush()
			ops = appendLiteral(ops, line)
			continue
		}
		if n == 0 || start+n != at {
			flush()
			start = at
		}
		n += len(line)
		cursor = at + len(line)
	}
	flush()
	return ops
}

func appendLiteral[T string | []byte](ops []byte, lit T) []byte {
	if len(lit) == 0 {
		return ops
	}
	return append(binary.AppendUvarint(ops, uint64(len(lit))<<1), lit...)
}

func appendCopy(ops []byte, at, n int) []byte {
	if ops == nil {
		ops = make([]byte, 0, 2*binary.MaxVarintLen32) // most texts are one copy
	}
	return binary.AppendUvarint(binary.AppendUvarint(ops, uint64(n)<<1|1), uint64(at))
}

// eachOp calls fn with each operation of ops: n bytes, lit itself or, with a
// nil lit, those at at of the blob. It stops at a damaged one and reports it.
func eachOp(ops []byte, fn func(lit []byte, at, n int)) bool {
	for len(ops) > 0 {
		head, size := binary.Uvarint(ops)
		if size <= 0 || head>>1 > 1<<31 {
			return false
		}
		ops = ops[size:]
		n := int(head >> 1)
		if head&1 == 0 {
			if n > len(ops) {
				return false
			}
			fn(ops[:n], 0, n)
			ops = ops[n:]
			continue
		}
		at, size := binary.Uvarint(ops)
		if size <= 0 || at > 1<<31 {
			return false
		}
		ops = ops[size:]
		fn(nil, int(at), n)
	}
	return true
}

// opsLen is the length of the text ops give.
func opsLen(ops []byte) int {
	total := 0
	eachOp(ops, func(_ []byte, _, n int) { total += n })
	return total
}

// cutOps is the operations of the n bytes at from of the text of ops.
func cutOps(ops []byte, from, n int) []byte {
	var out []byte
	pos := 0
	eachOp(ops, func(lit []byte, at, size int) {
		lo, hi := max(pos, from), min(pos+size, from+n)
		if lo < hi {
			if lit != nil {
				out = appendLiteral(out, lit[lo-pos:hi-pos])
			} else {
				out = appendCopy(out, at+lo-pos, hi-lo)
			}
		}
		pos += size
	})
	return out
}

// applyOps is the text of ops over blob, false when they do not fit it.
func applyOps(ops, blob []byte) ([]byte, bool) {
	out := make([]byte, 0, opsLen(ops))
	fits := true
	whole := eachOp(ops, func(lit []byte, at, n int) {
		switch {
		case lit != nil:
			out = append(out, lit...)
		case at+n <= len(blob):
			out = append(out, blob[at:at+n]...)
		default:
			fits = false
		}
	})
	return out, whole && fits
}

// missingText leads the content of an element whose text neither the working
// file nor git gives: a read never hands out an empty text in its place.
const missingText = "[source not available: "

func missingNotice(reason string) string {
	return missingText + reason + "; index behind, run `leankg index`]"
}

// SourceMissing reports whether content is the notice of a text that could not
// be read.
func SourceMissing(content string) bool { return strings.HasPrefix(content, missingText) }

// Misses gathers why texts were not available to the reads of one request.
type Misses struct {
	mu     sync.Mutex
	reason string
}

type missesKey struct{}

// CollectMisses returns a ctx whose reads note what they could not give, and
// the collector: the one ctx carries already, if any.
func CollectMisses(ctx context.Context) (context.Context, *Misses) {
	if m, ok := ctx.Value(missesKey{}).(*Misses); ok {
		return ctx, m
	}
	m := &Misses{}
	return context.WithValue(ctx, missesKey{}, m), m
}

// Reason is why the first text was not available, "" when all were.
func (m *Misses) Reason() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reason
}

func noteMiss(ctx context.Context, reason string) {
	if m, ok := ctx.Value(missesKey{}).(*Misses); ok {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.reason == "" {
			m.reason = reason
		}
	}
}
