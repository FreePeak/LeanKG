package index

import (
	"bytes"
	"path"
)

// codeOnly is src with its comments and the text of its string literals
// blanked, offsets and line breaks kept. An interpolated expression stays.
func codeOnly(file string, src []byte) []byte {
	b := blanker{src: src, out: bytes.Clone(src), ext: path.Ext(file)}
	b.code(0, 0, 0)
	return b.out
}

type blanker struct {
	src, out []byte
	ext      string
}

func (b *blanker) blank(from, to int) {
	for i := from; i < to && i < len(b.out); i++ {
		if b.out[i] != '\n' {
			b.out[i] = ' '
		}
	}
}

func (b *blanker) has(i int, prefix string) bool {
	return bytes.HasPrefix(b.src[i:], []byte(prefix))
}

// code reads code from i and returns the offset after the close byte that ends
// an interpolation, or the end.
func (b *blanker) code(i int, open, closing byte) int {
	for depth := 0; i < len(b.src); {
		c := b.src[i]
		switch {
		case b.has(i, "//"):
			end := bytes.IndexByte(b.src[i:], '\n')
			if end < 0 {
				end = len(b.src) - i
			}
			b.blank(i, i+end)
			i += end
		case b.has(i, "/*"):
			i = b.comment(i)
		case c == '"' || c == '\'':
			i = b.str(i)
		case closing != 0 && c == closing && depth == 0:
			return i + 1
		default:
			if closing != 0 && c == open {
				depth++
			} else if closing != 0 && c == closing {
				depth--
			}
			i++
		}
	}
	return i
}

// comment blanks the block comment at i. Kotlin, Swift and Dart nest them.
func (b *blanker) comment(i int) int {
	nests := b.ext == ".kt" || b.ext == ".kts" || b.ext == ".swift" || b.ext == ".dart"
	j, depth := i+2, 1
	for j < len(b.src) && depth > 0 {
		switch {
		case b.has(j, "*/"):
			depth, j = depth-1, j+2
		case nests && b.has(j, "/*"):
			depth, j = depth+1, j+2
		default:
			j++
		}
	}
	b.blank(i, j)
	return j
}

// str blanks the string that opens with the quote at i and returns its end.
func (b *blanker) str(i int) int {
	quote := string(b.src[i])
	if triple := quote + quote + quote; b.has(i, triple) && (b.ext != ".m" && b.ext != ".mm" && b.ext != ".h") {
		quote = triple
	}
	hashes := 0 // Swift #"..."#
	for b.ext == ".swift" && i-hashes > 0 && b.src[i-hashes-1] == '#' {
		hashes++
	}
	// Raw strings have no escapes. Dart's do not interpolate either, Kotlin's do.
	kotlin := b.ext == ".kt" || b.ext == ".kts"
	raw := b.ext == ".dart" && i > 0 && b.src[i-1] == 'r' && (i == 1 || !identByte(b.src[i-2]))
	braces := kotlin && quote != "'" || b.ext == ".dart" && !raw // ${...}
	escapes := !raw && hashes == 0 && !(kotlin && len(quote) == 3)
	end := quote + string(bytes.Repeat([]byte("#"), hashes))
	escape := `\` + end[len(quote):]
	for j := i + len(quote); j < len(b.src); {
		switch {
		case b.has(j, end):
			return j + len(end)
		case b.ext == ".swift" && b.has(j, escape+"("):
			k := j + len(escape) + 1
			b.blank(j, k)
			j = b.code(k, '(', ')')
		case braces && b.has(j, "${"):
			b.blank(j, j+2)
			j = b.code(j+2, '{', '}')
		case escapes && b.src[j] == '\\':
			b.blank(j, j+2)
			j += 2
		case b.src[j] == '\n' && len(quote) == 1:
			return j // not closed
		default:
			b.blank(j, j+1)
			j++
		}
	}
	return len(b.src)
}
