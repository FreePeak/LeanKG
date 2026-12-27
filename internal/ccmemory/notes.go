package ccmemory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/envfile"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// Notes are the memories LeanKG owns: one Markdown file each, in the Claude
// Code memory format, under <central>/notes/<global or project slug>/. The file
// is the truth and its bank row is derived, so sync rebuilds every note. Sync
// treats this tree as a second source beside the Claude Code files.
const (
	notesDir       = "notes"
	globalNotesDir = "global"
	// noteSlugFile holds the full project slug of a directory whose name had
	// to be shortened.
	noteSlugFile = ".project"
	// noteSource is the Entry.Source of every row built from a note.
	noteSource = "leankg-note"
)

// noteID is the document and row id of one note.
func noteID(slug, file string) string {
	return "lkm-" + shortHex(slug+"\x00"+file, 24)
}

// noteDirName is the directory of one scope under notes/: "global" for the
// global scope (slug ""), else the project slug, shortened with a hash when it
// is longer than maxSlugLen.
func noteDirName(slug string) string {
	switch {
	case slug == "":
		return globalNotesDir
	case len(slug) > maxSlugLen:
		return slug[:maxSlugLen] + "-" + shortHex(slug, 8)
	}
	return slug
}

func noteDirOf(central, slug string) string {
	return filepath.Join(central, notesDir, noteDirName(slug))
}

func (d Doc) id() string {
	if d.Note {
		return noteID(d.Slug, d.File)
	}
	return DocID(d.Slug, d.File)
}

// notePath is the file of a note.
func (d Doc) notePath(central string) string {
	return filepath.Join(noteDirOf(central, d.Slug), d.File)
}

// bank is where d's row lives. A note's scope picks its bank, whatever its
// type; a Claude Code memory is routed by type. Isolation overrides both.
func (d Doc) bank(isolated bool) string {
	switch {
	case isolated || !d.Note:
		return routeBank(string(d.Kind), d.Slug, isolated)
	case d.Slug == "":
		return GlobalBank
	}
	return ProjectBank(d.Slug)
}

// discoverNotes reads every note, retired ones included, limited to onlySlug
// unless it is empty. Excluded projects are not read. Seen and FailedSlugs are
// keyed by project slug, "" being the global scope, so sync can keep the rows
// of a directory it did not see.
func discoverNotes(ctx context.Context, central string, ex excludeList, onlySlug string) (Discovery, error) {
	var d Discovery
	root := filepath.Join(central, notesDir)
	fi, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, fileError(root, err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return d, errNoteSymlink
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return d, fileError(root, err)
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return d, fileError(root, err)
	}
	for _, entry := range dirs {
		if err := ctx.Err(); err != nil {
			return Discovery{}, err
		}
		dir := filepath.Join(root, entry.Name())
		slug := entry.Name()
		if slug == globalNotesDir {
			slug = ""
		}
		if full, err := os.ReadFile(filepath.Join(dir, noteSlugFile)); err == nil {
			slug = strings.TrimSpace(string(full))
		}
		if (onlySlug != "" && slug != onlySlug) || ex.excludes(slug) {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			d.fail(slug, dir, errNoteSymlink)
			continue
		}
		if !entry.IsDir() {
			continue
		}
		d.see(slug)
		files, err := os.ReadDir(dir)
		if err != nil {
			d.fail(slug, dir, err)
			continue
		}
		for _, f := range files {
			name := f.Name()
			// A case-insensitive file system makes memory.md the index too.
			if !strings.HasSuffix(name, ".md") || strings.EqualFold(name, memoryIndex) {
				continue
			}
			path := filepath.Join(dir, name)
			doc, reason := readDoc(slug, path, name, realRoot)
			if reason != "" {
				d.Skipped = append(d.Skipped, Skipped{Path: path, Reason: reason})
				continue
			}
			doc.Note = true
			d.Docs = append(d.Docs, doc)
		}
	}
	return d, nil
}

// liveNotes drops the superseded notes: their rows are archived, not kept.
func liveNotes(docs []Doc) []Doc {
	return slices.DeleteFunc(slices.Clone(docs), func(d Doc) bool { return d.SupersededBy != "" })
}

// takeNoteRows moves the rows built from notes out of actual, so the diff of
// one source can never delete a row of the other.
func takeNoteRows(actual map[Key]string, rows map[Key]memory.Entry) map[Key]string {
	notes := map[Key]string{}
	for key, hash := range actual {
		if rows[key].Source == noteSource {
			notes[key] = hash
			delete(actual, key)
		}
	}
	return notes
}

// planNotes diffs the note rows. Unlike the Claude Code diff, an empty desired
// set deletes: forgetting the last note must remove its row. A row whose scope
// directory was not seen is kept, as for a project directory.
func planNotes(desired, actual map[Key]string, rowSlug map[Key]string, disc Discovery, rebuild bool) Plan {
	plan := BuildPlan(desired, actual, rebuild)
	if len(desired) == 0 && !rebuild {
		plan = Plan{Deletes: sortedKeys(centralOnly(actual))}
	}
	return withholdFailed(plan, rowSlug, disc, rebuild)
}

// writeNoteIndexes rewrites MEMORY.md, one line per live note, in every scope
// directory the scan saw.
func writeNoteIndexes(central string, disc Discovery) error {
	bySlug := map[string][]restoreFile{}
	for slug := range disc.Seen {
		bySlug[slug] = nil
	}
	for _, d := range liveNotes(disc.Docs) {
		bySlug[d.Slug] = append(bySlug[d.Slug], restoreFile{
			path: d.File, name: oneLine(d.Name), description: oneLine(d.Description),
		})
	}
	for slug, files := range bySlug {
		if slices.Contains(disc.FailedSlugs, slug) {
			continue
		}
		path := filepath.Join(noteDirOf(central, slug), memoryIndex)
		text := memory.Redact(indexText(files))
		if have, err := os.ReadFile(path); err == nil && string(have) == text {
			continue
		}
		if err := envfile.WriteAtomic(path, text, 0o600); err != nil {
			return fileError(path, err)
		}
	}
	return nil
}

// renderNote is one note file: the frontmatter of a Claude Code memory, with
// the type under metadata, then the body.
func renderNote(name, description, kind, supersededBy, body string) string {
	head := "---\nname: " + frontmatterValue(name) +
		"\ndescription: " + frontmatterValue(description) +
		"\nmetadata:\n  type: " + kind + "\n"
	if supersededBy != "" {
		head += "superseded_by: " + supersededBy + "\n"
	}
	return head + "---\n" + body + "\n"
}

// markSuperseded adds the superseded_by link to a note's text and keeps the
// rest of the file as it is.
func markSuperseded(text, id string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	line := "superseded_by: " + id + "\n"
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		return "---\n" + line + rest
	}
	return "---\n" + line + "---\n" + text
}

// errNoteSymlink means a path under notes/ is a symbolic link, which could
// lead a read or a write outside the central root.
var errNoteSymlink = errors.New("ccmemory: a path under the notes directory is a symbolic link; nothing was written")

// writeNoteFile writes text to path under central, atomically and durably. It
// refuses a symbolic link anywhere below central.
func writeNoteFile(central, path, text string) error {
	if err := refuseSymlinkPath(central, path); err != nil {
		if errors.Is(err, errSymlinkUnderInto) {
			return errNoteSymlink
		}
		return fileError(path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fileError(path, err)
	}
	if err := envfile.WriteAtomic(path, text, 0o600); err != nil {
		return fileError(path, err)
	}
	return nil
}
