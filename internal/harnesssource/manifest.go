// Package harnesssource distributes the rules, skills and setup of one or more
// git repositories of files to the coding harnesses on this machine. The
// repository stays the only source: a harness folder gets a link, a copy or a
// rendered file, and an edit made there is reported, never merged back.
//
// The paths of the harnesses come from internal/harnessdocs. A manifest names
// sources inside its repository only, and nothing in it is executed.
package harnesssource

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/harnessdocs"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// ManifestName is the manifest file at the root of a source repository.
const ManifestName = "harness.yaml"

// KindMCP is the one kind that is not a file harnessdocs indexes.
const KindMCP = "mcp"

// Modes of a file entry.
const (
	ModeLink   = "link"
	ModeCopy   = "copy"
	ModeRender = "render"
)

// Entry is one line of a manifest.
type Entry struct {
	Kind     string   `yaml:"kind"`
	From     string   `yaml:"from"`
	To       []string `yaml:"to"`
	Mode     string   `yaml:"mode"`
	Override bool     `yaml:"override"`

	// kind mcp only. Secrets are environment variable names.
	Name     string   `yaml:"name"`
	Command  []string `yaml:"command"`
	URL      string   `yaml:"url"`
	Env      []string `yaml:"env"`
	TokenEnv string   `yaml:"token_env"`

	// path is From, resolved inside the repository.
	path string
}

// Source is a loaded source repository.
type Source struct {
	Root    string // resolved directory that holds the manifest
	Entries []Entry
}

var (
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	envPattern  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	// secretArg is an argument that carries a value for a secret-named option
	// instead of a ${VAR} reference.
	secretArg  = regexp.MustCompile(`(?i)(token|secret|password|passwd|api[-_]?key|authorization)[=:]\s*[^$\s{]`)
	yamlLineNo = regexp.MustCompile(`line \d+`)
)

// Load reads and validates the manifest of dir, which must be in a git work
// tree. No error repeats a value from the manifest: it may be a secret.
func Load(dir string) (*Source, error) { return load(dir, "") }

// load reads manifest, a file outside the repository used for a preview, or
// else the repository's own. Its paths are relative to dir either way.
func load(dir, manifest string) (*Source, error) {
	root, err := filepath.Abs(dir)
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", dir, err)
	}
	if _, ok := ccmemory.WorktreeRoot(root); !ok {
		return nil, fmt.Errorf("source %s is not in a git work tree", dir)
	}
	path := manifest
	if path == "" {
		if path, _, err = pathguard.Resolve(root, ManifestName); err != nil {
			return nil, fmt.Errorf("source %s: %w", dir, err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", dir, err)
	}
	var m struct {
		Version int     `yaml:"version"`
		Entries []Entry `yaml:"entries"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		where := strings.Join(yamlLineNo.FindAllString(err.Error(), -1), ", ")
		return nil, fmt.Errorf("%s of %s: not a valid manifest (%s): unknown field or wrong type", ManifestName, dir, where)
	}
	if m.Version != 1 {
		return nil, fmt.Errorf("%s of %s: only version: 1 is supported", ManifestName, dir)
	}
	src := &Source{Root: root, Entries: m.Entries}
	seen := map[string]bool{}
	for i := range src.Entries {
		e := &src.Entries[i]
		if err := e.validate(root); err != nil {
			return nil, fmt.Errorf("%s of %s: entry %d: %w", ManifestName, dir, i+1, err)
		}
		for _, h := range e.To {
			key := e.key(h)
			if seen[key] {
				return nil, fmt.Errorf("%s of %s: entry %d: %s is listed twice for %s", ManifestName, dir, i+1, e.label(), h)
			}
			seen[key] = true
		}
	}
	return src, nil
}

// key names what an entry gives one harness.
func (e *Entry) key(harness string) string { return harness + "/" + e.label() }

func (e *Entry) label() string {
	if e.Kind == harnessdocs.KindInstruction {
		return e.Kind
	}
	return e.Kind + " " + e.Name
}

func (e *Entry) validate(root string) error {
	if len(e.To) == 0 {
		return errors.New("`to` names no harness")
	}
	for _, h := range e.To {
		if !slices.Contains(harnessdocs.Harnesses, h) {
			return fmt.Errorf("`to`: unknown harness (want %s)", strings.Join(harnessdocs.Harnesses, ", "))
		}
	}
	switch {
	case e.Kind == KindMCP:
		return e.validateMCP()
	case !slices.Contains(harnessdocs.Kinds, e.Kind):
		return fmt.Errorf("unknown kind (want %s, %s)", strings.Join(harnessdocs.Kinds, ", "), KindMCP)
	case e.Name != "" || e.Command != nil || e.URL != "" || e.Env != nil || e.TokenEnv != "":
		return errors.New("name, command, url, env and token_env belong to kind mcp")
	case !slices.Contains([]string{"", ModeLink, ModeCopy, ModeRender}, e.Mode):
		return errors.New("`mode` is link, copy or render")
	case e.Kind == harnessdocs.KindSkill && e.Mode != "" && e.Mode != ModeLink:
		return errors.New("a skill is a folder: only mode link is supported")
	}
	return e.resolveFrom(root)
}

// resolveFrom checks From and sets path and Name. Only markdown files and skill
// folders can be sources, so no entry can hand a token file to a harness.
func (e *Entry) resolveFrom(root string) error {
	if e.From == "" || filepath.IsAbs(e.From) || slices.Contains(strings.Split(filepath.ToSlash(e.From), "/"), "..") {
		return errors.New("`from` must be a relative path inside the repository, without ..")
	}
	path, _, err := pathguard.Resolve(root, e.From)
	if err != nil {
		if pathguard.IsOutside(err) {
			return errors.New("`from` leads out of the repository")
		}
		return errors.New("`from` does not exist")
	}
	e.path, e.Name = path, filepath.Base(filepath.Clean(e.From))
	info, err := os.Stat(path)
	if err != nil {
		return errors.New("`from` cannot be read")
	}
	if e.Kind == harnessdocs.KindSkill {
		if _, err := os.Stat(filepath.Join(path, "SKILL.md")); err != nil || !info.IsDir() {
			return errors.New("`from` of a skill is a folder with a SKILL.md")
		}
	} else {
		real, err := filepath.EvalSymlinks(path)
		if err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(real), ".md") || !strings.EqualFold(filepath.Ext(e.From), ".md") {
			return errors.New("`from` must be a markdown file")
		}
		e.Name = strings.TrimSuffix(e.Name, filepath.Ext(e.Name))
	}
	if !namePattern.MatchString(e.Name) {
		return errors.New("the file name of `from` has characters a harness may not take")
	}
	return nil
}

func (e *Entry) validateMCP() error {
	switch {
	case e.From != "" || e.Mode != "":
		return errors.New("kind mcp takes no `from` or `mode`")
	case !namePattern.MatchString(e.Name):
		return errors.New("kind mcp needs a plain `name`")
	case (len(e.Command) == 0) == (e.URL == ""):
		return errors.New("kind mcp needs exactly one of `command` and `url`")
	case e.TokenEnv != "" && e.URL == "":
		return errors.New("`token_env` belongs to a `url`")
	case len(e.Env) > 0 && e.URL != "":
		return errors.New("`env` belongs to a `command`")
	}
	names := e.Env
	if e.TokenEnv != "" {
		names = append(slices.Clone(names), e.TokenEnv)
	}
	for _, n := range names {
		if !envPattern.MatchString(n) {
			return errors.New("`env` and `token_env` take environment variable names (A-Z, 0-9, _), never values")
		}
	}
	for _, v := range slices.Concat(e.Command, names, []string{e.Name, e.URL}) {
		if memory.Redact(v) != v || secretArg.MatchString(v) {
			return errors.New("a value looks like a secret: name an environment variable instead")
		}
	}
	if e.URL != "" {
		u, err := url.Parse(e.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("`url` is an http(s) address without user, query or fragment")
		}
	}
	return nil
}

// exists reports whether something is at path, a link included.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
