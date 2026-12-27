package dashboard

// The bounded text search a comparison runs. It opens only files the index
// covers, inside the project, that are not secret.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

const (
	plainLineCap = 2000
	plainFileCap = 1 << 20
	plainTextCap = 300
	plainTimeout = 5 * time.Second
)

type plainMatch struct {
	Path string
	Line int
	Text string
}

type plainResult struct {
	matches   []plainMatch
	truncated bool
	root      string
	// files holds the lines of the files already read.
	files map[string][]string
}

// line is the text at p, "" when the file may not be read or has no such line.
func (r plainResult) line(p metrics.Place) string {
	lines, ok := r.files[p.Path]
	if !ok {
		lines = readLines(r.root, p.Path)
		r.files[p.Path] = lines
	}
	if p.Line < 1 || p.Line > len(lines) {
		return ""
	}
	return clip(lines[p.Line-1])
}

func clip(s string) string {
	if len(s) > plainTextCap {
		return strings.ToValidUTF8(s[:plainTextCap], "") + "..."
	}
	return s
}

// readLines reads one indexed file, or nothing for a secret file, a link that
// leaves the project or a binary.
func readLines(root, rel string) []string {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	abs, err := filepath.EvalSymlinks(filepath.Join(base, rel))
	if err != nil || !pathguard.Within(abs, base) || index.SecretFile(base, rel, abs) {
		return nil
	}
	if fi, err := os.Stat(abs); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, plainFileCap))
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return nil
	}
	return strings.Split(string(data), "\n")
}

// plainSearch matches re against each of files, until the time or line bound.
func plainSearch(ctx context.Context, root string, files []string, re *regexp.Regexp) (plainResult, error) {
	out := plainResult{root: root, files: map[string][]string{}}
	bounded, cancel := context.WithTimeout(ctx, plainTimeout)
	defer cancel()
	for _, rel := range files {
		if err := bounded.Err(); err != nil {
			if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				out.truncated = true
				return out, nil
			}
			return out, err
		}
		lines := readLines(root, rel)
		for i, l := range lines {
			if !re.MatchString(l) {
				continue
			}
			if len(out.matches) == plainLineCap {
				out.truncated = true
				return out, nil
			}
			out.files[rel] = lines
			out.matches = append(out.matches, plainMatch{Path: rel, Line: i + 1, Text: clip(l)})
		}
	}
	return out, nil
}
