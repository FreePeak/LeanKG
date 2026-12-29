package ccmemory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// The import{action:"memory"} commands, and the `leankg memory` verbs, that
// write notes.
const (
	CommandRemember  = "remember"
	CommandForget    = "forget"
	CommandSupersede = "supersede"
)

// IsWriteCommand reports whether command writes to the central memory.
func IsWriteCommand(command string) bool {
	return command == CommandRemember || command == CommandForget || command == CommandSupersede
}

const (
	maxNoteName        = 80
	maxNoteDescription = 500 // characters
	noteMetaRoom       = 512 // bytes of the file kept free for the superseded_by link
	maxSimilar         = 3
)

// noteNameRe is a slug. It is lower case only, because a case-insensitive file
// system would give two names one file.
var noteNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// noteLockWait bounds how long a write waits for a running sync or write. A
// variable only so a test can spend it.
var noteLockWait = 5 * time.Second

// ErrBusy is the retryable refusal of a write that could not take the lock.
var ErrBusy = fmt.Errorf("%w; nothing was written, retry the call", ErrLockHeld)

// The steps of a supersede a test can stop after.
const (
	stepNewWritten = "new-written"
	stepOldRetired = "old-retired"
)

// noteStep, when set, runs after each step of a supersede. A test seam.
var noteStep func(step string) error

func atStep(step string) error {
	if noteStep == nil {
		return nil
	}
	return noteStep(step)
}

// NoteRequest is one write call. Cwd is the caller's repository and may be
// empty for the global scope. Forget takes Name or ID; Supersede takes Old (a
// name or an id) and the new note's fields, where an empty Type or Scope keeps
// the old one's.
type NoteRequest struct {
	Projects    string // Claude Code projects root
	Cwd         string
	Name        string
	ID          string
	Old         string
	Content     string
	Type        string
	Description string
	Scope       string // project or global
}

// NoteResult is what a write did.
type NoteResult struct {
	Command    string          `json:"command"`
	ID         string          `json:"id"`
	Name       string          `json:"name,omitempty"`
	Type       string          `json:"type,omitempty"`
	Scope      string          `json:"scope,omitempty"`
	Project    string          `json:"project,omitempty"`
	Bank       string          `json:"bank,omitempty"`
	File       string          `json:"file,omitempty"`
	Superseded string          `json:"superseded,omitempty"` // id of the retired memory
	EditFiles  []string        `json:"edit_files,omitempty"` // hidden Claude Code files to edit or delete
	Similar    []SimilarMemory `json:"similar,omitempty"`
}

// SimilarMemory is an existing memory that looks like the one just saved.
type SimilarMemory struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

// Write runs the write command over the central memory mem.
func Write(ctx context.Context, mem *memory.Memory, command string, req NoteRequest) (NoteResult, error) {
	switch command {
	case CommandRemember:
		return Remember(ctx, mem, req)
	case CommandForget:
		return Forget(ctx, mem, req)
	case CommandSupersede:
		return Supersede(ctx, mem, req)
	}
	return NoteResult{}, fmt.Errorf("ccmemory: unknown memory write command %q", command)
}

// noteWriter is one locked write: the central root and who is calling.
type noteWriter struct {
	mem      *memory.Memory
	req      NoteRequest
	slug     string // the caller's project slug; empty when there is no cwd
	excluded bool
	isolated bool
	policy   readPolicy
}

// locked takes the sync lock, resolves the caller and runs fn.
func locked(ctx context.Context, mem *memory.Memory, req NoteRequest, fn func(noteWriter) (NoteResult, error)) (NoteResult, error) {
	if err := ctx.Err(); err != nil {
		return NoteResult{}, err
	}
	if req.Cwd != "" && !filepath.IsAbs(req.Cwd) {
		return NoteResult{}, errors.New("ccmemory: cwd must be an absolute directory path")
	}
	// Fail closed: an unreadable deny-list writes nothing.
	if err := InstallDenyList(mem.Root()); err != nil {
		return NoteResult{}, err
	}
	release, err := lockWithin(ctx, filepath.Join(mem.Root(), syncLockFile), noteLockWait)
	if err != nil {
		return NoteResult{}, err
	}
	defer release()
	w, err := newNoteWriter(mem, req)
	if err != nil {
		return NoteResult{}, err
	}
	return fn(w)
}

func lockWithin(ctx context.Context, path string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		release, err := flock.TryLock(path)
		if !errors.Is(err, flock.ErrHeld) {
			return release, err
		}
		if !time.Now().Before(deadline) {
			return nil, ErrBusy
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// newNoteWriter applies the exclude and isolate rules to the caller. Both the
// recall key of cwd and its path forms are matched, so a symlinked path cannot
// slip past a listed one.
func newNoteWriter(mem *memory.Memory, req NoteRequest) (noteWriter, error) {
	w := noteWriter{mem: mem, req: req}
	ex, err := loadExcludeList()
	if err != nil {
		return w, err
	}
	if req.Cwd != "" {
		w.slug = ProjectKey(req.Projects, req.Cwd)
		forms := slugForms(filepath.Clean(req.Cwd))
		w.excluded = ex.excludes(w.slug) || slices.ContainsFunc(forms, ex.excludes)
		if i := slices.IndexFunc(forms, ex.isolates); i >= 0 && !ex.isolates(w.slug) {
			w.slug = forms[i]
		}
	}
	if w.policy, err = newReadPolicy(ex, mem.Root(), w.slug); err != nil {
		return w, err
	}
	if w.slug != "" && !w.excluded {
		_, rows, err := mem.List(IsolatedBank(w.slug), 0, 1)
		if err != nil {
			return w, err
		}
		w.isolated = rows > 0 || w.policy.isolated(memory.Redact(w.slug))
	}
	return w, nil
}

// refuseExcluded stops a write from a project that is kept out of central memory.
func (w noteWriter) refuseExcluded() error {
	if w.excluded {
		return errors.New("ccmemory: this project is on the memory exclude list; nothing was written")
	}
	return nil
}

// draft is a note ready to write. An empty doc.Slug is the global scope.
type draft struct {
	doc  Doc
	text string
}

// draft validates the request's fields and builds the note file. An isolated
// caller always writes to its own project scope, so nothing of it is global.
func (w noteWriter) draft(name, kind, scope, description, content string) (draft, error) {
	if len(name) > maxNoteName || !noteNameRe.MatchString(name) || strings.EqualFold(name+".md", memoryIndex) {
		return draft{}, fmt.Errorf("ccmemory: name must be a slug of at most %d characters (a-z, 0-9, - and _), other than %q", maxNoteName, "memory")
	}
	if memory.Redact(name) != name {
		return draft{}, errors.New("ccmemory: name matches a secret or deny-list pattern; nothing was written")
	}
	if kindOf(kind) == KindUnknown {
		return draft{}, errors.New("ccmemory: type is required: user, feedback, project or reference")
	}
	if !utf8.ValidString(content) || !utf8.ValidString(description) {
		return draft{}, errors.New("ccmemory: content and description must be valid UTF-8")
	}
	content = strings.Trim(memory.Redact(printable(content)), "\n")
	if strings.TrimSpace(content) == "" {
		return draft{}, errors.New("ccmemory: content is required")
	}
	description = memory.Redact(oneLine(description))
	if description == "" {
		description = truncate(oneLine(firstLine(content)), maxNoteDescription)
	}
	if len([]rune(description)) > maxNoteDescription {
		return draft{}, fmt.Errorf("ccmemory: description is over %d characters", maxNoteDescription)
	}
	switch scope {
	case "":
		if scope = scopeProject; BankFor(kind, "") == GlobalBank {
			scope = scopeGlobal
		}
	case scopeProject, scopeGlobal:
	default:
		return draft{}, fmt.Errorf("ccmemory: unknown scope %q; valid scopes: %s, %s", scope, scopeProject, scopeGlobal)
	}
	if w.isolated {
		scope = scopeProject
	}
	d := draft{doc: Doc{File: name + ".md", Name: name, Kind: Kind(kind), Description: description, Body: content, Note: true}}
	if scope == scopeProject {
		if w.slug == "" {
			return draft{}, errors.New("ccmemory: the project scope needs cwd, the directory of the repository")
		}
		d.doc.Slug = w.slug
	}
	d.text = renderNote(name, description, kind, "", content)
	if len(d.text) > maxDocBytes-noteMetaRoom {
		return draft{}, fmt.Errorf("ccmemory: the memory is over the %d KiB limit", maxDocBytes>>10)
	}
	return d, nil
}

// printable drops control characters, keeping newlines and tabs.
func printable(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// write puts the draft's file in place.
func (w noteWriter) write(d draft) error {
	central := w.mem.Root()
	if slug := d.doc.Slug; len(slug) > maxSlugLen {
		if err := writeNoteFile(central, filepath.Join(noteDirOf(central, slug), noteSlugFile), slug+"\n"); err != nil {
			return err
		}
	}
	return writeNoteFile(central, d.doc.notePath(central), d.text)
}

// existing reads the note at the draft's path, when there is one.
func (w noteWriter) existing(d draft) (Doc, bool, error) {
	path := d.doc.notePath(w.mem.Root())
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Doc{}, false, nil
	}
	if err != nil {
		return Doc{}, false, fileError(path, err)
	}
	return ParseDoc(d.doc.Slug, d.doc.File, data, 0), true, nil
}

// index makes the note rows equal the note files. The files are already in
// place, so a cancelled ctx does not stop it.
func (w noteWriter) index(ctx context.Context) error {
	_, _, err := syncPass(context.WithoutCancel(ctx), w.mem, SyncOptions{
		Projects: w.req.Projects, CentralRoot: w.mem.Root(), notesOnly: true, locked: true,
	}, nil)
	if err != nil {
		return fmt.Errorf("ccmemory: the file was written but not indexed (run `leankg memory sync`): %w", err)
	}
	return nil
}

func (w noteWriter) result(command string, d draft) NoteResult {
	res := NoteResult{
		Command: command, ID: d.doc.id(), Name: d.doc.Name, Type: string(d.doc.Kind), Scope: scopeGlobal,
		Project: d.doc.Slug, Bank: d.doc.bank(w.isolated), File: d.doc.notePath(w.mem.Root()),
	}
	if d.doc.Slug != "" {
		res.Scope = scopeProject
	}
	return res
}

// similar returns up to maxSimilar memories the caller can recall that look
// like the draft. It only advises, so a recall that fails returns none.
func (w noteWriter) similar(ctx context.Context, d draft) []SimilarMemory {
	res, err := Recall(ctx, w.mem, RecallRequest{
		Query: d.doc.Name + " " + d.doc.Description, Limit: maxSimilar + 1, Caller: w.slug,
	})
	if err != nil {
		return nil
	}
	var out []SimilarMemory
	for _, m := range res.Memories {
		if m.ID != d.doc.id() && len(out) < maxSimilar {
			out = append(out, SimilarMemory{ID: m.ID, Name: oneLine(m.Name), Type: m.Kind,
				Description: truncate(oneLine(m.Description), hookLineMax)})
		}
	}
	return out
}

// Remember creates a note, or updates the one of the same name and scope.
func Remember(ctx context.Context, mem *memory.Memory, req NoteRequest) (NoteResult, error) {
	return locked(ctx, mem, req, func(w noteWriter) (NoteResult, error) {
		if err := w.refuseExcluded(); err != nil {
			return NoteResult{}, err
		}
		d, err := w.draft(req.Name, req.Type, req.Scope, req.Description, req.Content)
		if err != nil {
			return NoteResult{}, err
		}
		old, ok, err := w.existing(d)
		if err != nil {
			return NoteResult{}, err
		}
		if ok && old.SupersededBy != "" {
			return NoteResult{}, fmt.Errorf("ccmemory: %q was superseded by %s; use another name, or forget it first", req.Name, old.SupersededBy)
		}
		similar := w.similar(ctx, d)
		if err := w.write(d); err != nil {
			return NoteResult{}, err
		}
		if err := w.index(ctx); err != nil {
			return NoteResult{}, err
		}
		res := w.result(CommandRemember, d)
		res.Similar = similar
		return res, nil
	})
}

// target is the memory a forget or a supersede names: one note, or the rows of
// one Claude Code memory (identical copies share their content).
type target struct {
	note *Doc
	rows []memory.Entry
}

func (t target) id() string {
	if t.note != nil {
		return t.note.id()
	}
	return metaString(t.rows[0], "document_id")
}

// owns reports whether t belongs to the caller's own project.
func (w noteWriter) owns(t target) bool {
	if t.note != nil {
		return t.note.Slug == w.slug
	}
	return metaString(t.rows[0], "project") == w.policy.callerMasked
}

// find resolves ref, an id or a name, among the memories the caller can see.
// Notes are looked at first, since LeanKG owns them. A name reaches the global
// scope and the caller's project; an id reaches every project that is not
// isolated. scope narrows either.
func (w noteWriter) find(ctx context.Context, ref, scope string) (target, error) {
	if ref == "" {
		return target{}, errors.New("ccmemory: a name or an id is required")
	}
	switch scope {
	case "", scopeProject, scopeGlobal:
	default:
		return target{}, fmt.Errorf("ccmemory: unknown scope %q; valid scopes: %s, %s", scope, scopeProject, scopeGlobal)
	}
	notes, err := discoverNotes(ctx, w.mem.Root(), w.policy.ex, "")
	if err != nil {
		return target{}, err
	}
	var live, retired []Doc
	for _, d := range notes.Docs {
		own := d.Slug == "" || d.Slug == w.slug
		byID := d.id() == ref && (own || !w.policy.isolated(memory.Redact(d.Slug)))
		byName := own && (d.Name == ref || strings.TrimSuffix(d.File, ".md") == ref)
		switch {
		case !byName && !byID:
		case scope == scopeGlobal && d.Slug != "", scope == scopeProject && d.Slug == "":
		case d.SupersededBy != "":
			retired = append(retired, d)
		default:
			live = append(live, d)
		}
	}
	if len(live) == 0 {
		live = retired
	}
	if len(live) == 1 {
		return target{note: &live[0]}, nil
	}
	if len(live) > 1 {
		ids := make([]string, len(live))
		for i, d := range live {
			ids[i] = d.id()
		}
		return target{}, fmt.Errorf("ccmemory: %q names more than one memory; pass scope or an id: %s", ref, strings.Join(ids, ", "))
	}
	return w.findClaude(ref, scope)
}

// findClaude is find over the rows of Claude Code memory files.
func (w noteWriter) findClaude(ref, scope string) (target, error) {
	all, err := w.mem.Banks()
	if err != nil {
		return target{}, err
	}
	var byID, byName []memory.Entry
	for _, bank := range w.policy.banks(scopeAll, all) {
		rows, _, err := w.mem.List(bank, 0, 0)
		if err != nil {
			return target{}, err
		}
		for _, row := range rows {
			project := metaString(row, "project")
			own := project == w.policy.callerMasked && w.slug != ""
			if row.Source != claudeCodeSource || !w.policy.keep(row) ||
				scope == scopeGlobal && bank != GlobalBank ||
				scope == scopeProject && (bank == GlobalBank || !own) {
				continue
			}
			switch {
			case metaString(row, "document_id") == ref:
				byID = append(byID, row)
			case metaString(row, "name") == ref && (own || bank == GlobalBank):
				byName = append(byName, row)
			}
		}
	}
	rows := byID
	if len(rows) == 0 {
		rows = byName
	}
	if len(rows) == 0 {
		return target{}, fmt.Errorf("ccmemory: no memory named %q", ref)
	}
	var ids []string
	contents := map[string]bool{}
	for _, row := range rows {
		ids = append(ids, metaString(row, "document_id"))
		contents[metaString(row, "content_id")] = true
	}
	if len(contents) > 1 {
		return target{}, fmt.Errorf("ccmemory: %q names more than one memory; pass an id: %s", ref, strings.Join(ids, ", "))
	}
	return target{rows: rows}, nil
}

// hide marks the Claude Code rows of t and returns the files behind them.
func (w noteWriter) hide(t target, supersededBy string) ([]string, error) {
	var marks []hiddenMark
	var files []string
	for _, row := range t.rows {
		marks = append(marks, markOf(row, supersededBy))
		files = append(files, filepath.Join(memoryDirOf(w.req.Projects, metaString(row, "project")), metaString(row, "file")))
	}
	return files, addHidden(w.mem.Root(), marks)
}

// Forget drops one memory. A note's file is removed and its row archived, as
// sync archives any vanished file. A Claude Code memory is hidden from recall.
func Forget(ctx context.Context, mem *memory.Memory, req NoteRequest) (NoteResult, error) {
	return locked(ctx, mem, req, func(w noteWriter) (NoteResult, error) {
		if err := w.refuseExcluded(); err != nil {
			return NoteResult{}, err
		}
		t, err := w.find(ctx, cmp.Or(req.ID, req.Name), req.Scope)
		if err != nil {
			return NoteResult{}, err
		}
		if w.isolated && !w.owns(t) {
			return NoteResult{}, errors.New("ccmemory: an isolated project cannot forget a memory other repositories see")
		}
		res := NoteResult{Command: CommandForget, ID: t.id()}
		if t.note == nil {
			res.Name = metaString(t.rows[0], "name")
			res.EditFiles, err = w.hide(t, "")
			return res, err
		}
		res.Name = t.note.Name
		res.File = t.note.notePath(mem.Root())
		if err := refuseSymlinkPath(mem.Root(), res.File); err != nil {
			return NoteResult{}, errNoteSymlink
		}
		if err := os.Remove(res.File); err != nil {
			return NoteResult{}, fileError(res.File, err)
		}
		return res, w.index(ctx)
	})
}

// Supersede saves a new fact and retires the one it replaces. The new note is
// on disk and indexed before the old one is touched, so an interruption leaves
// the old, the new or both, never neither; a repeat finishes the job.
func Supersede(ctx context.Context, mem *memory.Memory, req NoteRequest) (NoteResult, error) {
	return locked(ctx, mem, req, func(w noteWriter) (NoteResult, error) {
		if err := w.refuseExcluded(); err != nil {
			return NoteResult{}, err
		}
		t, err := w.find(ctx, req.Old, "")
		if err != nil {
			return NoteResult{}, err
		}
		kind, scope := req.Type, req.Scope
		if t.note != nil {
			kind = cmp.Or(kind, string(t.note.Kind))
			if scope == "" {
				scope = scopeGlobal
				if t.note.Slug != "" {
					scope = scopeProject
				}
			}
		} else {
			kind = cmp.Or(kind, metaString(t.rows[0], "kind"))
		}
		d, err := w.draft(req.Name, kind, scope, req.Description, req.Content)
		if err != nil {
			return NoteResult{}, err
		}
		// Nothing of an isolated project may replace what others can see.
		if w.isolated && !w.owns(t) {
			return NoteResult{}, errors.New("ccmemory: an isolated project cannot supersede a memory other repositories see; use remember")
		}
		if t.note != nil && t.note.id() == d.doc.id() {
			return NoteResult{}, errors.New("ccmemory: the new memory has the old one's name and scope; use remember to update it in place")
		}
		if t.note != nil && t.note.SupersededBy != "" && t.note.SupersededBy != d.doc.id() {
			return NoteResult{}, fmt.Errorf("ccmemory: %q was already superseded by %s", req.Old, t.note.SupersededBy)
		}
		if have, ok, err := w.existing(d); err != nil {
			return NoteResult{}, err
		} else if ok && (have.Body != d.doc.Body || have.SupersededBy != "") {
			return NoteResult{}, fmt.Errorf("ccmemory: a memory named %q already exists; choose another name, or forget it first", req.Name)
		}
		if err := w.write(d); err != nil {
			return NoteResult{}, err
		}
		if err := atStep(stepNewWritten); err != nil {
			return NoteResult{}, err
		}
		res := w.result(CommandSupersede, d)
		res.Superseded = t.id()
		if t.note == nil {
			// Indexed before the old one is hidden, so recall always has one.
			if err := w.index(ctx); err != nil {
				return NoteResult{}, err
			}
			res.EditFiles, err = w.hide(t, d.doc.id())
			return res, err
		}
		if t.note.SupersededBy == "" {
			path := t.note.notePath(mem.Root())
			data, err := os.ReadFile(path)
			if err != nil {
				return NoteResult{}, fileError(path, err)
			}
			if err := writeNoteFile(mem.Root(), path, markSuperseded(string(data), d.doc.id())); err != nil {
				return NoteResult{}, err
			}
		}
		if err := atStep(stepOldRetired); err != nil {
			return NoteResult{}, err
		}
		return res, w.index(ctx)
	})
}
