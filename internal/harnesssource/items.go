package harnesssource

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/harnessdocs"
)

// modeMCP is the mode an mcp item reports: an entry in a config file.
const modeMCP = "entry"

// item is one thing a harness is to hold.
type item struct {
	Harness, Kind, Name, Mode string
	Target, root              string
	From                      []string // absolute source paths
	sources                   []string // source-relative names, for the marker
	content                   []byte   // copy and render
	rules                     int      // how many of From are rules folded into an instruction
	server                    *Entry   // mcp
	unsupported               string
}

// chosen is the entry that gives a harness one label, and where it came from.
type chosen struct {
	harness string
	entry   *Entry
	source  *Source
}

// merge picks the entry of every harness and label. With one in two sources the
// earlier source keeps it, unless the later entry says override: true.
func merge(sources []*Source) ([]chosen, []string) {
	var out []chosen
	var notes []string
	at := map[string]int{}
	for _, src := range sources {
		for i := range src.Entries {
			e := &src.Entries[i]
			for _, h := range e.To {
				n, dup := at[e.key(h)]
				switch {
				case !dup:
					at[e.key(h)] = len(out)
					out = append(out, chosen{h, e, src})
				case e.Override:
					notes = append(notes, fmt.Sprintf("%s for %s: %s overrides %s", e.label(), h, src.Root, out[n].source.Root))
					out[n] = chosen{h, e, src}
				default:
					notes = append(notes, fmt.Sprintf("%s for %s is in %s and %s: the first is used (override: true replaces it)", e.label(), h, out[n].source.Root, src.Root))
				}
			}
		}
	}
	return out, notes
}

// items turns the merged entries into one item per target.
func items(home string, sources []*Source) ([]*item, []string, error) {
	picked, notes := merge(sources)
	var out []*item
	instruction := map[string]*item{} // by harness
	combined := map[string][]chosen{} // rules of a harness without a rules folder
	for _, c := range picked {
		e := c.entry
		it := &item{Harness: c.harness, Kind: e.Kind, Name: e.Name, Mode: e.Mode}
		if e.Kind == KindMCP {
			it.Mode, it.server = modeMCP, e
			out = append(out, it)
			continue
		}
		if e.Kind == harnessdocs.KindInstruction {
			it.Name = ""
		}
		it.From, it.sources = []string{e.path}, []string{filepath.ToSlash(filepath.Clean(e.From))}
		var ok bool
		it.Target, it.root, ok = harnessdocs.Target(home, c.harness, e.Kind, e.Name)
		if it.Mode == "" {
			it.Mode = ModeLink
			if c.harness == harnessdocs.HarnessAntigravity && e.Kind == harnessdocs.KindRule {
				it.Mode = ModeRender // its rules need frontmatter
			}
		}
		if !ok {
			_, _, hasInstruction := harnessdocs.Target(home, c.harness, harnessdocs.KindInstruction, "")
			if e.Kind == harnessdocs.KindRule && hasInstruction && (e.Mode == "" || e.Mode == ModeRender) {
				combined[c.harness] = append(combined[c.harness], c)
				continue
			}
			it.unsupported = fmt.Sprintf("%s has no place for a %s in mode %s", c.harness, e.Kind, it.Mode)
		}
		if e.Kind == harnessdocs.KindInstruction {
			instruction[c.harness] = it
		}
		out = append(out, it)
	}
	for _, h := range harnessdocs.Harnesses {
		if len(combined[h]) == 0 {
			continue
		}
		it := instruction[h]
		if it == nil {
			it = &item{Harness: h, Kind: harnessdocs.KindInstruction}
			it.Target, it.root, _ = harnessdocs.Target(home, h, harnessdocs.KindInstruction, "")
			out = append(out, it)
		}
		it.Mode, it.rules = ModeRender, len(combined[h])
		for _, c := range combined[h] {
			it.From = append(it.From, c.entry.path)
			it.sources = append(it.sources, filepath.ToSlash(filepath.Clean(c.entry.From)))
		}
	}
	for _, it := range out {
		if it.unsupported == "" && (it.Mode == ModeCopy || it.Mode == ModeRender) {
			content, err := it.render()
			if err != nil {
				return nil, nil, err
			}
			it.content = content
		}
	}
	order := func(it *item) int { return slices.Index(harnessdocs.Harnesses, it.Harness) }
	slices.SortStableFunc(out, func(a, b *item) int {
		if d := order(a) - order(b); d != 0 {
			return d
		}
		return strings.Compare(a.Kind+" "+a.Name, b.Kind+" "+b.Name)
	})
	return out, notes, nil
}

var (
	frontmatter = regexp.MustCompile(`(?s)\A---\r?\n(.*?\n)??---\r?\n`)
	triggerLine = regexp.MustCompile(`(?m)^trigger:`)
)

// render is the file a copy or render item writes, marker included.
func (it *item) render() ([]byte, error) {
	var parts [][]byte
	for _, path := range it.From {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read source %s: %w", path, err)
		}
		parts = append(parts, data)
	}
	body := parts[0]
	// One combined file: the instruction, then every rule without its
	// frontmatter, which has no meaning inside another file.
	if it.rules > 0 {
		var b bytes.Buffer
		for i, p := range parts {
			if i >= len(parts)-it.rules {
				p = frontmatter.ReplaceAll(p, nil)
			}
			if i > 0 {
				b.WriteString("\n")
			}
			b.Write(bytes.TrimRight(p, "\n"))
			b.WriteString("\n")
		}
		body = b.Bytes()
	}
	if it.Mode == ModeRender && it.Harness == harnessdocs.HarnessAntigravity && it.Kind == harnessdocs.KindRule {
		switch head := frontmatter.Find(body); {
		case head == nil:
			body = append([]byte("---\ntrigger: always_on\n---\n"), body...)
		case !triggerLine.Match(head):
			body = append([]byte("---\ntrigger: always_on\n"), body[bytes.IndexByte(body, '\n')+1:]...)
		}
	}
	return mark(body, strings.Join(it.sources, ", ")), nil
}

// markerTag starts the line that names a written file's source and the hash of
// the rest of the file, so an edit by hand is found without any other record.
const markerTag = "leankg-harness:"

// mark puts the marker first, or first inside a frontmatter block, which a
// harness reads only from the first line.
func mark(body []byte, source string) []byte {
	line := fmt.Sprintf("%s source=%s sha256=%s", markerTag, source, hashOf(body))
	if bytes.HasPrefix(body, []byte("---\n")) {
		return slices.Concat([]byte("---\n# "+line+"\n"), body[4:])
	}
	return slices.Concat([]byte("<!-- "+line+" -->\n"), body)
}

var markerLine = regexp.MustCompile(`\A(---\n)?(?:<!--|#) ` + markerTag + ` source=.* sha256=([0-9a-f]{64})(?: -->)?\n`)

// unmark splits a written file into the body its marker hashed and that hash.
func unmark(data []byte) (body []byte, sum string, ok bool) {
	m := markerLine.FindSubmatch(data)
	if m == nil {
		return nil, "", false
	}
	return slices.Concat(m[1], data[len(m[0]):]), string(m[2]), true
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
