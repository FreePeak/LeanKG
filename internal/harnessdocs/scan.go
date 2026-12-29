package harnessdocs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// readFile is a variable so a test can see every file the index opens.
var readFile = os.ReadFile

// seenAt is one harness and the path it reaches a file by.
type seenAt struct {
	Harness string `json:"h"`
	Path    string `json:"p"`
}

// cached is what the last run learnt about one real file, so an unchanged one
// is not read again.
type cached struct {
	Stamp string `json:"s"` // size and mtime
	SHA   string `json:"sha"`
	Name  string `json:"n,omitempty"` // frontmatter name
}

// document is one row to be: one file, or several copies with the same name,
// kind and content.
type document struct {
	kind  string
	name  string
	sha   string
	real  string
	mtime int64
	seen  []seenAt
	text  *parsed // nil until the file is read
}

// Skipped is a matched path that was left out, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// scanResult is what one scope holds.
type scanResult struct {
	docs    []*document
	files   map[string]cached // by redacted real path
	skipped []Skipped
	paths   int // distinct paths matched
	read    int // files opened
	private int // files left out by the exclude list
	failed  bool
}

// scan collects the files of one scope. A file that matches several rows is one
// document seen by several harnesses; so are copies with the same name, kind
// and content. A cancelled ctx returns its error and nothing.
func scan(ctx context.Context, scope string, dirs map[string]string, x ccmemory.Exclusions, cache map[string]cached) (scanResult, error) {
	res := scanResult{files: map[string]cached{}}
	w := &walker{
		skip: func(path, reason string) { res.skipped = append(res.skipped, Skipped{path, reason}) },
		fail: func(path string, err error) {
			res.failed = true
			res.skipped = append(res.skipped, Skipped{path, "unreadable: " + reasonOf(err)})
		},
	}
	allow := []string{dirs[baseHome]}
	if scope == ScopeProject {
		allow = []string{dirs[baseProject]}
	} else {
		if os.Getenv("CLAUDE_CONFIG_DIR") != "" {
			allow = append(allow, dirs[baseClaude])
		}
		if os.Getenv("XDG_CONFIG_HOME") != "" {
			allow = append(allow, dirs[baseOpenCode])
		}
	}
	for _, dir := range allow {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			w.allowed = append(w.allowed, resolved)
		}
	}
	home := dirs[baseHome]
	for _, dir := range []string{home, dirs[baseClaude], filepath.Join(home, ".claude"), dirs[baseOpenCode],
		dirs[baseGemini], filepath.Join(dirs[baseGemini], "config"), filepath.Join(home, ".agents"), dirs[baseProject]} {
		if dir == "" {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			w.protected = append(w.protected, resolved)
		}
	}

	byReal := map[string]*document{}
	paths := map[string]bool{}
	for _, src := range sources {
		base := dirs[src.base]
		if src.scope() != scope || base == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return scanResult{}, err
		}
		segs := strings.Split(src.pattern, "/")
		w.emit = func(path string) {
			if ctx.Err() != nil {
				return
			}
			real, fi, err := w.resolveFile(path)
			var skip errSkip
			switch {
			case errors.As(err, &skip):
				w.skip(path, skip.reason)
				return
			case err != nil:
				if !absent(err) {
					w.fail(path, err)
				}
				return
			case scope == ScopeUser && x.Private(real):
				res.private++
				w.skip(path, "in an excluded or isolated project")
				return
			}
			paths[path] = true
			at := seenAt{Harness: src.harness, Path: path}
			if d := byReal[real]; d != nil {
				if !slices.Contains(d.seen, at) {
					d.seen = append(d.seen, at)
				}
				return
			}
			d, err := res.load(real, fi, cache)
			if err != nil {
				if errors.As(err, &skip) {
					w.skip(path, skip.reason)
				} else {
					w.fail(path, err)
				}
				return
			}
			d.kind, d.seen = src.kind, []seenAt{at}
			if d.name == "" {
				d.name = pathName(src, base, path)
			}
			byReal[real] = d
		}
		w.expand(base, segs, nil)
	}
	if err := ctx.Err(); err != nil {
		return scanResult{}, err
	}
	res.paths = len(paths)
	res.docs = merge(byReal)
	return res, nil
}

// load describes the file at real, from the cache when its size and mtime are
// unchanged.
func (r *scanResult) load(real string, fi fs.FileInfo, cache map[string]cached) (*document, error) {
	key := memory.Redact(real)
	stamp := strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
	d := &document{real: real, mtime: fi.ModTime().Unix()}
	c, ok := cache[key]
	if !ok || c.Stamp != stamp {
		text, sha, err := readDocument(real)
		if err != nil {
			return nil, err
		}
		r.read++
		d.text = &text
		c = cached{Stamp: stamp, SHA: sha, Name: text.name}
	}
	r.files[key] = c
	d.name, d.sha = c.Name, c.SHA
	return d, nil
}

// readDocument reads and parses one resolved file.
func readDocument(real string) (parsed, string, error) {
	content, err := readFile(real)
	if err != nil {
		return parsed{}, "", err
	}
	if !utf8.Valid(content) {
		return parsed{}, "", errSkip{"not valid UTF-8"}
	}
	sum := sha256.Sum256(content)
	return parse(content), hex.EncodeToString(sum[:]), nil
}

// pathName names a file that has no frontmatter name: the skill or agent
// folder, else the path below the pattern's "**" without .md.
func pathName(src source, base, path string) string {
	dir := filepath.Dir(path)
	var name string
	switch {
	case strings.HasSuffix(src.pattern, "/"+versionSegment+"/SKILL.md"):
		name = filepath.Base(filepath.Dir(dir))
	case filepath.Base(path) == "SKILL.md" || filepath.Base(path) == "agent.md":
		name = filepath.Base(dir)
	default:
		name = filepath.Base(path)
		if prefix, _, ok := strings.Cut(src.pattern, "**"); ok {
			if rel, err := filepath.Rel(filepath.Join(base, filepath.FromSlash(prefix)), path); err == nil {
				name = filepath.ToSlash(rel)
			}
		}
		name = strings.TrimSuffix(name, ".md")
	}
	return clean(memory.Redact(name), nameCap)
}

// merge joins documents with the same kind, name and content, and sorts them.
func merge(byReal map[string]*document) []*document {
	reals := make([]string, 0, len(byReal))
	for real := range byReal {
		reals = append(reals, real)
	}
	slices.Sort(reals)
	byID := map[string]*document{}
	var out []*document
	for _, real := range reals {
		d := byReal[real]
		if have := byID[d.id()]; have != nil {
			have.seen = append(have.seen, d.seen...)
			have.mtime = max(have.mtime, d.mtime)
			continue
		}
		byID[d.id()] = d
		out = append(out, d)
	}
	for _, d := range out {
		slices.SortFunc(d.seen, func(a, b seenAt) int {
			if c := slices.Index(Harnesses, a.Harness) - slices.Index(Harnesses, b.Harness); c != 0 {
				return c
			}
			return strings.Compare(a.Path, b.Path)
		})
		d.seen = slices.Compact(d.seen)
	}
	return out
}

// id is the row id: the identity copies merge on.
func (d *document) id() string {
	return ccmemory.DocID("harness\x00"+d.kind+"\x00"+d.name, d.sha)
}

func (d *document) harnesses() []string {
	var out []string
	for _, s := range d.seen {
		if !slices.Contains(out, s.Harness) {
			out = append(out, s.Harness)
		}
	}
	return out
}

// reasonOf is the OS reason of err without the path it names.
func reasonOf(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
