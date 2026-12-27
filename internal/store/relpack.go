package store

// The packed forms of the relations and the Go uses: numbers as varints, keys
// in order as steps from the one before, and a blob deflated when that helps.

import (
	"cmp"
	"encoding/binary"
	"errors"
	"maps"
	"slices"
)

var errBadBlob = errors.New("store: a packed row does not parse")

// packedOver is the length from which deflating is tried.
const packedOver = 96

// pack puts a flag byte before b, deflated when that is shorter. Nothing packs
// to nothing.
func pack(b []byte) []byte {
	if len(b) == 0 {
		return []byte{}
	}
	if len(b) > packedOver {
		if z := deflate(b); len(z) < len(b) {
			return append([]byte{1}, z...)
		}
	}
	return append([]byte{0}, b...)
}

func unpack(b []byte) ([]byte, error) {
	switch {
	case len(b) == 0:
		return nil, nil
	case b[0] == 0:
		return b[1:], nil
	case b[0] == 1:
		return inflate(b[1:])
	}
	return nil, errBadBlob
}

// packedReader reads the varints of a packed row and stops at the first that
// does not parse.
type packedReader struct {
	b   []byte
	bad bool
}

func (r *packedReader) more() bool { return !r.bad && len(r.b) > 0 }

func (r *packedReader) number() int64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.bad = true
		return 0
	}
	r.b = r.b[n:]
	return int64(v)
}

func (r *packedReader) step() int64 {
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.bad = true
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *packedReader) bytes() []byte {
	n := r.number()
	if r.bad || n < 0 || n > int64(len(r.b)) {
		r.bad = true
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}

func (r *packedReader) err() error {
	if r.bad {
		return errBadBlob
	}
	return nil
}

func appendBytes(b, v []byte) []byte {
	return append(binary.AppendUvarint(b, uint64(len(v))), v...)
}

// packedEdge is one edge as numbers: the symbols of its ends, its type, its
// shared attributes and its own line numbers (packLines).
type packedEdge struct {
	src, dst, rel, attr int64
	lines               []byte
}

type edgeKey struct{ src, dst, rel int64 }

func (e packedEdge) key() edgeKey { return edgeKey{e.src, e.dst, e.rel} }

func compareEdges(a, b packedEdge) int {
	return cmp.Or(cmp.Compare(a.src, b.src), cmp.Compare(a.dst, b.dst), cmp.Compare(a.rel, b.rel))
}

// encodeEdges packs edges, which are in the order of compareEdges.
func encodeEdges(edges []packedEdge) []byte {
	var b []byte
	var src, dst int64
	for _, e := range edges {
		b = binary.AppendUvarint(b, uint64(e.src-src))
		if e.src != src {
			dst = 0
		}
		b = binary.AppendVarint(b, e.dst-dst)
		src, dst = e.src, e.dst
		b = binary.AppendUvarint(b, uint64(e.rel))
		b = binary.AppendUvarint(b, uint64(e.attr))
		b = appendBytes(b, e.lines)
	}
	return pack(b)
}

func decodeEdges(blob []byte) ([]packedEdge, error) {
	b, err := unpack(blob)
	if err != nil {
		return nil, err
	}
	r := packedReader{b: b}
	out := make([]packedEdge, 0, len(b)/8)
	var src, dst int64
	for r.more() {
		if d := r.number(); d != 0 {
			src, dst = src+d, 0
		}
		dst += r.step()
		out = append(out, packedEdge{src: src, dst: dst, rel: r.number(), attr: r.number(), lines: r.bytes()})
	}
	return out, r.err()
}

// encodeIDs packs ids, which are in order.
func encodeIDs(ids []int64) []byte {
	var b []byte
	var last int64
	for _, id := range ids {
		b = binary.AppendUvarint(b, uint64(id-last))
		last = id
	}
	return b
}

func decodeIDs(b []byte) ([]int64, error) {
	r := packedReader{b: b}
	var out []int64
	var last int64
	for r.more() {
		last += r.number()
		out = append(out, last)
	}
	return out, r.err()
}

// encodeByFile packs one blob per file id: the folded uses of a name.
func encodeByFile(byFile map[int64][]byte) []byte {
	var b []byte
	var last int64
	for _, id := range slices.Sorted(maps.Keys(byFile)) {
		b = binary.AppendUvarint(b, uint64(id-last))
		last = id
		b = appendBytes(b, byFile[id])
	}
	return pack(b)
}

func decodeByFile(blob []byte) (map[int64][]byte, error) {
	b, err := unpack(blob)
	if err != nil {
		return nil, err
	}
	r := packedReader{b: b}
	out := map[int64][]byte{}
	var id int64
	for r.more() {
		id += r.number()
		out[id] = r.bytes()
	}
	return out, r.err()
}

// encodeByName packs one blob per name: the uses of a file read since the last
// fold.
func encodeByName(byName map[string][]byte) []byte {
	var b []byte
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		b = appendBytes(b, []byte(name))
		b = appendBytes(b, byName[name])
	}
	return pack(b)
}

func decodeByName(blob []byte) (map[string][]byte, error) {
	b, err := unpack(blob)
	if err != nil {
		return nil, err
	}
	r := packedReader{b: b}
	out := map[string][]byte{}
	for r.more() {
		name := r.bytes()
		out[string(name)] = r.bytes()
	}
	return out, r.err()
}
