// Package envfile reads and appends KEY=VALUE lines in a dotenv-style file.
// AppendMissing never rewrites an existing line: it only adds keys the file
// does not define yet, through an atomic temp-file rename, and leaves the file
// mode at 0600 (the file typically holds a plaintext credential).
package envfile

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Pair is one assignment. Keys are plain identifiers; values are written raw
// when they are plain, single-quoted otherwise.
type Pair struct {
	Key   string
	Value string
}

// Load parses the file at path into a key/value map. Blank lines and # comments
// are skipped; an optional `export ` prefix and one pair of matching single or
// double quotes around the value are accepted. A missing file is an empty map.
func Load(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("envfile: read %s: %w", path, err)
	}
	return parse(string(data)), nil
}

// AppendMissing appends `KEY=VALUE` for each pair whose key the file does not
// define, in the order given. Existing content is kept byte for byte, and
// nothing is written when every key is already defined. A file that lacks a
// trailing newline gets one before the first appended line.
func AppendMissing(path string, pairs []Pair) error {
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("envfile: read %s: %w", path, err)
	}
	defined := parse(string(existing))

	var added strings.Builder
	for _, p := range pairs {
		if _, ok := defined[p.Key]; ok {
			continue
		}
		value, err := formatValue(p.Value)
		if err != nil {
			return fmt.Errorf("envfile: %s: %w", p.Key, err)
		}
		added.WriteString(p.Key + "=" + value + "\n")
	}
	if added.Len() == 0 {
		return nil
	}

	content := string(existing)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return WriteAtomic(path, content+added.String(), 0o600)
}

func parse(data string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		out[key] = value
	}
	return out
}

// formatValue returns the value as it must appear after `=`. Values that are
// not plain are single-quoted; a value holding a quote or a line break has no
// faithful encoding in this format and is refused rather than mangled.
func formatValue(v string) (string, error) {
	if strings.ContainsAny(v, "'\r\n") {
		return "", errors.New("value holds a quote or line break and cannot be written")
	}
	if !isPlain(v) {
		return "'" + v + "'", nil
	}
	return v, nil
}

func isPlain(v string) bool {
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("._-@/:+=,", r):
		default:
			return false
		}
	}
	return true
}

// WriteAtomic writes content to a temp file beside path, syncs it, sets mode,
// and renames it over path, so a reader sees either the old or the new file.
func WriteAtomic(path, content string, mode os.FileMode) error {
	return WriteAtomicIn(osPaths{}, path, content, mode)
}

// Dir is where WriteAtomicIn writes: an *os.Root, or plain paths.
type Dir interface {
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Rename(oldName, newName string) error
	Remove(name string) error
}

type osPaths struct{}

func (osPaths) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag, perm)
}
func (osPaths) Rename(oldName, newName string) error { return os.Rename(oldName, newName) }
func (osPaths) Remove(name string) error             { return os.Remove(name) }

// WriteAtomicIn is WriteAtomic of the file name inside in.
func WriteAtomicIn(in Dir, name, content string, mode os.FileMode) error {
	tmpName := filepath.Join(filepath.Dir(name), ".envfile-"+rand.Text())
	tmp, err := in.OpenFile(tmpName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("envfile: temp file for %s: %w", name, err)
	}
	defer func() { _ = in.Remove(tmpName) }()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("envfile: write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("envfile: sync %s: %w", tmpName, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("envfile: chmod %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("envfile: close %s: %w", tmpName, err)
	}
	if err := in.Rename(tmpName, name); err != nil {
		return fmt.Errorf("envfile: rename into %s: %w", name, err)
	}
	return nil
}
