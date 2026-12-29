package harnesssource

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/FreePeak/LeanKG/internal/harnessdocs"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// States of a target.
const (
	StateOK          = "ok"
	StateMissing     = "missing"
	StateStale       = "stale"
	StateEdited      = "edited"
	StateForeign     = "foreign"
	StateBrokenLink  = "broken link"
	StateUnsupported = "unsupported"
	StateRefused     = "refused"
	StateError       = "error"
)

// ManagedNote says what a manifest does not carry.
const ManagedNote = "hooks and harness settings are managed elsewhere: by the source repository's own installer"

// MCPConfig writes the MCP entries of the harness config files. The CLI
// implements it with the writers of `leankg connect`. No method returns a value
// from a config file, only hashes of entries.
type MCPConfig interface {
	// Path is the config file of harness; ok false when it has no writer.
	Path(harness string) (string, bool)
	// Read is the hash of the entry called name.
	Read(harness, name string) (hash string, present bool, err error)
	// Hash is what Read returns once e is written.
	Hash(harness string, e Entry) (string, error)
	Write(harness string, e Entry) error
	// Remove takes the entry out, and the file too when dropFile is set and
	// nothing else is left in it.
	Remove(harness, name string, dropFile bool) error
}

// Options selects what a run reads.
type Options struct {
	Home     string
	StateDir string   // records, journals and backups
	Sources  []string // source repositories, the team one first
	Harness  string   // empty means every harness
	Manifest string   // a manifest outside its one source, for a preview only
	MCP      MCPConfig
}

// Result is one target.
type Result struct {
	Harness string   `json:"harness"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name,omitempty"`
	Mode    string   `json:"mode,omitempty"`
	Target  string   `json:"target,omitempty"`
	From    []string `json:"from,omitempty"`
	State   string   `json:"state"`
	Detail  string   `json:"detail,omitempty"`

	it *item
}

// Report is the state of every target.
type Report struct {
	Results []Result `json:"results"`
	Notes   []string `json:"notes"`
}

// ExitCode is 0 when all is in sync, 2 when a target could not be read and 1 on
// any other difference.
func (r Report) ExitCode() int {
	code := 0
	for _, res := range r.Results {
		switch res.State {
		case StateOK, StateUnsupported:
		case StateError:
			return 2
		default:
			code = 1
		}
	}
	return code
}

// record is what the last apply put at a target.
type record struct {
	Link   string `json:"link,omitempty"` // link target
	Hash   string `json:"hash,omitempty"` // of a written file or MCP entry
	Server *Entry `json:"server,omitempty"`
}

type ledger struct {
	Targets map[string]record `json:"targets"`
}

func (o Options) statePath() string { return filepath.Join(o.StateDir, "state.json") }

// readLedger reads the records; a missing file holds none.
func (o Options) readLedger() (ledger, error) {
	l := ledger{Targets: map[string]record{}}
	data, err := os.ReadFile(o.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &l)
	}
	if err != nil {
		return l, fmt.Errorf("read %s: %w", o.statePath(), err)
	}
	return l, nil
}

// load reads the sources, the items and the records of one run.
func (o Options) load() ([]*item, []string, []*Source, ledger, error) {
	var sources []*Source
	if o.Harness != "" && !slices.Contains(harnessdocs.Harnesses, o.Harness) {
		return nil, nil, nil, ledger{}, fmt.Errorf("unknown harness %q (want one of %v)", o.Harness, harnessdocs.Harnesses)
	}
	if len(o.Sources) == 0 {
		return nil, nil, nil, ledger{}, errors.New("no source repository named")
	}
	if o.Manifest != "" && len(o.Sources) != 1 {
		return nil, nil, nil, ledger{}, errors.New("a separate manifest goes with exactly one source")
	}
	for _, dir := range o.Sources {
		s, err := load(dir, o.Manifest)
		if err != nil {
			return nil, nil, nil, ledger{}, err
		}
		sources = append(sources, s)
	}
	all, notes, err := items(o.Home, sources)
	if err != nil {
		return nil, nil, nil, ledger{}, err
	}
	if o.Harness != "" {
		all = slices.DeleteFunc(all, func(it *item) bool { return it.Harness != o.Harness })
	}
	l, err := o.readLedger()
	return all, notes, sources, l, err
}

// Status reports every target. It writes nothing.
func Status(o Options) (Report, error) {
	all, notes, sources, l, err := o.load()
	if err != nil {
		return Report{}, err
	}
	return o.report(all, notes, sources, l), nil
}

func (o Options) report(all []*item, notes []string, sources []*Source, l ledger) Report {
	rep := Report{Results: []Result{}, Notes: append(notes, ManagedNote)}
	where := o.places(sources)
	for _, it := range all {
		res := Result{Harness: it.Harness, Kind: it.Kind, Name: it.Name, Mode: it.Mode, Target: it.Target, From: it.From, it: it}
		res.State, res.Detail = o.evaluate(it, &res, where, l)
		rep.Results = append(rep.Results, res)
	}
	rep.Results = append(rep.Results, strays(all, where)...)
	return rep
}

// places are the resolved folders a target may lie in, and the resolved source
// roots, which nothing is ever written into.
type places struct{ harness, source []string }

func (o Options) places(sources []*Source) places {
	var p places
	for _, root := range harnessdocs.Roots(o.Home) {
		if real, err := resolve(root); err == nil {
			p.harness = append(p.harness, real)
		}
	}
	for _, s := range sources {
		p.source = append(p.source, s.Root)
	}
	return p
}

func within(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return pathguard.Within(path, r) })
}

// resolve follows the links of the part of path that exists.
func resolve(path string) (string, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) && filepath.Dir(path) != path {
		parent, err := resolve(filepath.Dir(path))
		return filepath.Join(parent, filepath.Base(path)), err
	}
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func (o Options) evaluate(it *item, res *Result, where places, l ledger) (string, string) {
	if it.unsupported != "" {
		return StateUnsupported, it.unsupported
	}
	if it.server != nil {
		return o.evaluateMCP(it, res, where, l)
	}
	dir, err := resolve(filepath.Dir(it.Target))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return StateBrokenLink, "a folder of this path is a link that leads nowhere"
	case err != nil:
		return StateError, err.Error()
	}
	var source string
	if it.Mode == ModeLink {
		// The entry may be a link inside the repository.
		source, _ = filepath.EvalSymlinks(it.From[0])
	}
	real, realErr := filepath.EvalSymlinks(it.Target)
	isSource := source != "" && realErr == nil && real == source
	switch {
	case within(dir, where.source):
		if isSource {
			return StateOK, "a folder of this path is a link into the source"
		}
		return StateRefused, "a folder of this path is a link into the source: nothing is written there"
	case !within(dir, where.harness):
		return StateRefused, "a folder of this path links out of the harness folders"
	}
	info, err := os.Lstat(it.Target)
	if errors.Is(err, fs.ErrNotExist) {
		return StateMissing, ""
	}
	if err != nil {
		return StateError, err.Error()
	}
	rec, ours := l.Targets[it.Target]
	if info.Mode()&fs.ModeSymlink != 0 {
		dest, err := os.Readlink(it.Target)
		switch {
		case err != nil:
			return StateError, err.Error()
		case realErr != nil:
			return StateBrokenLink, "points at " + dest
		case isSource:
			return StateOK, ""
		case ours && rec.Link == dest:
			return StateStale, "points at the previous source"
		case ours && rec.Link != "":
			return StateEdited, "the link was changed by hand"
		case source == "":
			return StateForeign, "a link where a file is expected"
		}
		return StateForeign, "a link to another file"
	}
	if it.Mode == ModeLink {
		switch {
		case isSource:
			return StateOK, ""
		case ours:
			return StateEdited, "a real file where a link was applied"
		}
		return StateForeign, "a real file where a link is expected"
	}
	if !info.Mode().IsRegular() {
		return StateForeign, "not a regular file"
	}
	data, err := os.ReadFile(it.Target)
	if err != nil {
		return StateError, err.Error()
	}
	if bytes.Equal(data, it.content) {
		return StateOK, ""
	}
	if ours && rec.Hash != "" {
		if hashOf(data) == rec.Hash {
			return StateStale, "the source changed"
		}
		return StateEdited, "changed since the last apply"
	}
	if body, sum, marked := unmark(data); marked {
		if hashOf(body) == sum {
			return StateStale, "the source changed"
		}
		return StateEdited, "changed since it was written"
	}
	return StateForeign, "a real file that LeanKG did not write"
}

// evaluateMCP sets res.Target to the config file and compares the entry.
func (o Options) evaluateMCP(it *item, res *Result, where places, l ledger) (string, string) {
	if o.MCP == nil {
		return StateUnsupported, "no MCP writer"
	}
	path, ok := o.MCP.Path(it.Harness)
	if !ok {
		return StateUnsupported, "leankg connect has no MCP writer for " + it.Harness
	}
	res.Target = path
	real, err := resolve(path)
	if err != nil {
		return StateBrokenLink, "the config file is a link that leads nowhere"
	}
	// A config file may sit directly in the home; a link may only lead into a
	// harness folder.
	home, _ := resolve(o.Home)
	if within(real, where.source) || (filepath.Dir(real) != home && !within(real, where.harness)) {
		return StateRefused, "the config file links out of the harness folders"
	}
	got, present, err := o.MCP.Read(it.Harness, it.Name)
	if err != nil {
		return StateError, err.Error()
	}
	want, err := o.MCP.Hash(it.Harness, *it.server)
	if err != nil {
		return StateError, err.Error()
	}
	rec, ours := l.Targets[mcpKey(it.Harness, it.Name)]
	switch {
	case !present:
		return StateMissing, ""
	case got == want:
		return StateOK, ""
	case ours && got == rec.Hash:
		return StateStale, "the source changed"
	case ours:
		return StateEdited, "changed since the last apply"
	}
	return StateForeign, "an entry that LeanKG did not write"
}

func mcpKey(harness, name string) string { return "mcp:" + harness + ":" + name }

// strays are the broken links in the folders the manifest writes into that no
// entry names.
func strays(all []*item, where places) []Result {
	named := map[string]bool{}
	for _, it := range all {
		named[it.Target] = true
	}
	var out []Result
	seen := map[string]bool{}
	for _, it := range all {
		if it.Target == "" || it.Kind == harnessdocs.KindInstruction {
			continue
		}
		dir := filepath.Dir(it.Target)
		real, err := resolve(dir)
		if err != nil || seen[real] || !(within(real, where.harness) || within(real, where.source)) {
			continue
		}
		seen[real] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if e.Type()&fs.ModeSymlink == 0 || named[path] {
				continue
			}
			if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				out = append(out, Result{Harness: it.Harness, Kind: it.Kind, Name: e.Name(), Target: path, State: StateBrokenLink, Detail: "not in the manifest: left as it is"})
			}
		}
	}
	return out
}
