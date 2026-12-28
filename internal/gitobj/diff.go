package gitobj

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// FileHunks lists the new-side line ranges one file changed between two refs.
type FileHunks struct {
	Path   string // new path
	Ranges []LineRange
}

// LineRange is a span of lines on the new side of a diff, 1-based and inclusive.
type LineRange struct {
	Start, End int
}

// hunkHeader matches "@@ -a[,b] +c[,d] @@". A missing count means 1.
var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// DiffHunks returns, per changed file, the new-side line ranges that differ
// between base and head. Only text files with new-side lines appear: deleted
// files, binary files and pure renames have none and are left out. A file is
// reported under its new path. A pure-deletion hunk has no new-side lines, so
// it is anchored on the line before it (line 1 when the deletion is at the top).
func DiffHunks(ctx context.Context, root, base, head string) ([]FileHunks, error) {
	for _, ref := range []string{base, head} {
		if err := checkRef(ref); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	out, stderr, err := runGitFetching(ctx, root, "diff", "-U0", "-M", "--no-color", "--no-ext-diff", "--no-prefix", base, head, "--")
	if err != nil {
		return nil, gitErr("git diff "+base+" "+head+" failed", stderr, err)
	}
	return parseDiffHunks(string(out))
}

// parseDiffHunks reads `git diff -U0 --no-prefix` output. The body of a hunk
// is counted, not sniffed: a removed line such as "-- x" prints as "--- x" and
// would otherwise look like a file header.
func parseDiffHunks(out string) ([]FileHunks, error) {
	var files []FileHunks
	var path string          // new path of the file being read; "" when it has no new side
	var oldLeft, newLeft int // body lines the current hunk still owes
	for _, line := range strings.Split(out, "\n") {
		if oldLeft > 0 || newLeft > 0 {
			switch {
			case strings.HasPrefix(line, "-"):
				oldLeft--
			case strings.HasPrefix(line, "+"):
				newLeft--
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			path = ""
		case strings.HasPrefix(line, "+++ "):
			p, err := diffPath(line[len("+++ "):])
			if err != nil {
				return nil, err
			}
			path = p
		case strings.HasPrefix(line, "@@ "):
			oldN, newStart, newN, err := parseHunkHeader(line)
			if err != nil {
				return nil, err
			}
			oldLeft, newLeft = oldN, newN
			if path == "" {
				continue
			}
			r := hunkRange(newStart, newN)
			if n := len(files); n > 0 && files[n-1].Path == path {
				files[n-1].Ranges = append(files[n-1].Ranges, r)
			} else {
				files = append(files, FileHunks{Path: path, Ranges: []LineRange{r}})
			}
		}
	}
	return files, nil
}

// diffPath reads the name after "+++ ". /dev/null means a deletion (no new side).
// Git appends a TAB when the name holds a space, and quotes names with bytes it
// escapes, so the name is unquoted as a C string.
func diffPath(s string) (string, error) {
	if s == "/dev/null" {
		return "", nil
	}
	s = strings.TrimSuffix(s, "\t")
	if strings.HasPrefix(s, `"`) {
		unquoted, err := strconv.Unquote(s)
		if err != nil {
			return "", fmt.Errorf("gitobj: quoted diff path %s: %w", s, err)
		}
		return unquoted, nil
	}
	return s, nil
}

// parseHunkHeader returns the old-side body length and the new-side start and
// length of one "@@ -a,b +c,d @@" header.
func parseHunkHeader(line string) (oldN, newStart, newN int, err error) {
	m := hunkHeader.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, 0, fmt.Errorf("gitobj: malformed hunk header %q", line)
	}
	oldN, newStart, newN = 1, 0, 1
	if m[1] != "" {
		if oldN, err = strconv.Atoi(m[1]); err != nil {
			return 0, 0, 0, fmt.Errorf("gitobj: hunk header %q: %w", line, err)
		}
	}
	if newStart, err = strconv.Atoi(m[2]); err != nil {
		return 0, 0, 0, fmt.Errorf("gitobj: hunk header %q: %w", line, err)
	}
	if m[3] != "" {
		if newN, err = strconv.Atoi(m[3]); err != nil {
			return 0, 0, 0, fmt.Errorf("gitobj: hunk header %q: %w", line, err)
		}
	}
	return oldN, newStart, newN, nil
}

// hunkRange maps a new-side (start, count) pair to a LineRange. A zero count is
// a pure deletion: the range is the single line before it, or line 1 when the
// deletion comes before the first line.
func hunkRange(start, count int) LineRange {
	if count == 0 {
		anchor := max(start, 1)
		return LineRange{Start: anchor, End: anchor}
	}
	return LineRange{Start: start, End: start + count - 1}
}

// DirtyPaths lists the tracked paths with uncommitted changes in the index or
// the working tree. Untracked files are not listed. A clean repository returns
// an empty, non-nil slice.
func DirtyPaths(ctx context.Context, root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	out, stderr, err := runGit(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--no-renames")
	if err != nil {
		return nil, gitErr("git status failed", stderr, err)
	}
	paths := []string{}
	for rec := range strings.SplitSeq(string(out), "\x00") {
		// Each record is "XY PATH": two status letters, a space, the path.
		if len(rec) > 3 {
			paths = append(paths, rec[3:])
		}
	}
	return paths, nil
}
