// Package memory implements the full-markdown memory layer (issue #369):
// a project-anchored tree of plain Markdown files (MEMORY.md, USER.md,
// topics/*.md) with Hermes-style bounded core files, unique-substring
// replacement, an FTS5 side index for search, and a mnemopi-compatible
// JSONL bank adapter (banks.go).
//
// Layout under root (<project>/.leankg/memory, or ~/.leankg/memory when
// global):
//
//	MEMORY.md, USER.md   core files, bounded at CoreFileBytes
//	topics/              unbounded topic notes
//	banks/<bank>.jsonl   mnemopi-compat transcript banks
//	index.db             FTS5 side index (own sqlite file, not the store)
package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// CoreFileBytes is the Hermes bound for MEMORY.md and USER.md. Writes that
// would push a core file past this size fail with ErrOverflow rather than
// truncating.
const CoreFileBytes = 2200

// Errors returned by the memory layer.
var (
	// ErrOutsideRoot means the path is absolute, contains a ".." component,
	// or escapes root through a symlink.
	ErrOutsideRoot = errors.New("memory: path outside memory root")
	// ErrInvalidPath means the path is not one of the valid targets
	// (MEMORY.md, USER.md, topics/<name>.md).
	ErrInvalidPath = errors.New("memory: invalid memory path")
	// ErrAmbiguousMatch means a replacement substring did not occur exactly
	// once in the target file (Hermes semantics: zero or multiple matches
	// are both refused).
	ErrAmbiguousMatch = errors.New("memory: replacement is not unique")
)

// ErrOverflow reports a write that would push a bounded core file past its
// byte limit. The write is refused, never truncated.
type ErrOverflow struct {
	File  string
	Used  int
	Limit int
}

func (e ErrOverflow) Error() string {
	return fmt.Sprintf("memory: %s would be %d bytes, over the %d-byte limit", e.File, e.Used, e.Limit)
}

// Memory is a handle to one project's memory tree.
type Memory struct {
	root    string // logical root
	real    string // symlink-resolved root
	repo    string // the project a repository tree belongs to; "" for the user's own
	fts     *sql.DB
	ftsPath string
	reads   *sql.DB     // recall's own connection to index.db (readDB)
	index   os.FileInfo // the index.db of a repository tree, as opened

	// bankMu serializes bank JSONL writes inside this process: appends and
	// the read-filter-rename rewrites document replace/delete perform must
	// not interleave, or a rewrite drops a row appended mid-scan.
	bankMu sync.Mutex

	// vec is the optional dense recall arm (dense.go); vecMu guards it.
	vecMu sync.Mutex
	vec   *denseArm
	dense denseJobs
	// prepared is closed when a serving handle's index is ready (prepare.go);
	// nil for a handle that Open prepared before returning it.
	prepared      chan struct{}
	prepareErr    error
	stopPreparing context.CancelFunc

	// keepModelIDs names the vector collections that survive the stale
	// sweep (dense.go). Empty means "keep every collection".
	keepModelIDs []string
}

// GlobalRoot is the global memory root under home: <home>/.leankg/memory.
// LEANKG_HOME does not move it (docs/harness-index.md, Privacy).
func GlobalRoot(home string) string {
	return filepath.Join(leankghome.Under(home), "memory")
}

// Open opens (creating if needed) the memory tree for projectDir, or the
// global home tree when global is true. It creates the directories, empty
// MEMORY.md/USER.md, and topics/ if missing.
func Open(ctx context.Context, projectDir string, global bool) (*Memory, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := treeRoot(projectDir, global)
	if err != nil {
		return nil, err
	}
	return openPrepared(ctx, root, repositoryOf(projectDir, global))
}

// treeRoot is the memory root Open and OpenServing open.
func treeRoot(projectDir string, global bool) (string, error) {
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("memory: resolve home: %w", err)
		}
		return GlobalRoot(home), nil
	}
	if projectDir == "" {
		return "", fmt.Errorf("memory: empty project dir")
	}
	return filepath.Join(projectDir, ".leankg", "memory"), nil
}

// OpenRoot is Open over the memory tree at root itself, for a caller that
// resolves the root elsewhere (the harness index honours LEANKG_HOME).
func OpenRoot(ctx context.Context, root string) (*Memory, error) {
	return openPrepared(ctx, root, "")
}

func openPrepared(ctx context.Context, root, repo string) (*Memory, error) {
	m, err := openTree(ctx, root, repo)
	if err != nil {
		return nil, err
	}
	if err := m.prepare(ctx); err != nil {
		m.closeIndex()
		return nil, err
	}
	return m, nil
}

// openTree creates the files of the tree and a handle that has not yet read or
// written index.db; prepare does that.
func openTree(ctx context.Context, root, repo string) (*Memory, error) {
	m := &Memory{root: root, real: root, repo: repo, ftsPath: filepath.Join(root, "index.db")}
	if err := m.makeTree(); err != nil {
		return nil, fmt.Errorf("memory: create root: %w", err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("memory: resolve root: %w", err)
	}
	m.real = real
	if err := m.createCore(); err != nil {
		return nil, err
	}
	if err := m.checkIndexLinks(); err != nil {
		return nil, fmt.Errorf("memory: %w", err)
	}
	if m.fts, err = openDB(m.ftsPath); err != nil {
		return nil, err
	}
	if m.reads, err = openDB(m.ftsPath); err != nil {
		m.fts.Close()
		return nil, err
	}
	// openDB leaves index.db in place; SQLite connects on first use.
	if m.repo != "" {
		if m.index, err = m.statFile("index.db"); err != nil {
			m.closeIndex()
			return nil, fmt.Errorf("memory: %w", err)
		}
	}
	return m, nil
}

// createCore makes topics/ and the empty core files. One that is a link out of
// the tree is left for the read to refuse.
func (m *Memory) createCore() error {
	tree, err := m.files()
	if err != nil {
		return fmt.Errorf("memory: %w", err)
	}
	defer tree.Close()
	if err := confined("topics", tree.MkdirAll("topics", leankghome.DirMode)); err != nil && !errors.Is(err, ErrOutsideRoot) {
		return fmt.Errorf("memory: create root: %w", err)
	}
	for _, core := range []string{"MEMORY.md", "USER.md"} {
		if _, err := tree.Stat(core); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		f, err := tree.OpenFile(core, os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			err = f.Close()
		}
		if err = confined(core, err); err != nil && !errors.Is(err, ErrOutsideRoot) {
			return fmt.Errorf("memory: create %s: %w", core, err)
		}
	}
	return nil
}

// prepare applies the index schema and rebuilds a stale index.
func (m *Memory) prepare(ctx context.Context) error {
	if err := m.checkIndex(); err != nil {
		return err
	}
	if err := initSchema(ctx, m.fts); err != nil {
		return err
	}
	return m.ensureIndex(ctx)
}

// Root returns the memory root directory.
func (m *Memory) Root() string { return m.root }

// Close closes the FTS side index. The Markdown files are plain files and
// need no closing.
func (m *Memory) Close() error {
	if m.prepared != nil {
		m.stopPreparing()
		<-m.prepared
	}
	m.dense.stop()
	return m.closeIndex()
}

func (m *Memory) closeIndex() error {
	return errors.Join(m.reads.Close(), m.fts.Close())
}

// readDB is the connection recall reads on. It is not the writer's, so a recall
// does not wait for a write transaction: WAL shows it the last committed rows.
// A tree confined to its repository keeps to the one connection checkIndex
// vouches for.
func (m *Memory) readDB() *sql.DB {
	if m.confinedToRepo() {
		return m.fts
	}
	return m.reads
}

// resolve validates rel against the path rules and returns the tree-relative
// path to operate on, which is also the FTS key. A link is judged where the file
// is opened (openDir); this reports one early.
func (m *Memory) resolve(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidPath)
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(filepath.ToSlash(rel), "/") {
		return "", fmt.Errorf("%w: absolute path %q", ErrOutsideRoot, rel)
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: %q climbs out of root", ErrOutsideRoot, rel)
		}
	}
	clean := filepath.Clean(rel)
	name := strings.TrimPrefix(clean, "topics/")
	switch {
	case clean == "MEMORY.md" || clean == "USER.md":
	case strings.HasPrefix(clean, "topics/") && strings.HasSuffix(name, ".md") &&
		len(name) > 3 && !strings.Contains(name, "/"):
	default:
		return "", fmt.Errorf("%w: %q (valid: MEMORY.md, USER.md, topics/<name>.md)", ErrInvalidPath, rel)
	}
	err := m.inDir(clean, func(dir *os.Root) error {
		_, err := dir.Stat(clean)
		return err
	})
	if errors.Is(err, ErrOutsideRoot) {
		return "", err
	}
	return clean, nil
}

// Snapshot returns the session-start frozen core: a usage header line
// followed by the full MEMORY.md and USER.md contents under section
// headings. An empty core file contributes just its heading.
func (m *Memory) Snapshot(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	mem, err := m.readFile("MEMORY.md")
	if err != nil {
		return "", err
	}
	usr, err := m.readFile("USER.md")
	if err != nil {
		return "", err
	}
	return snapshot(Redact(string(mem)), Redact(string(usr))), nil
}

func snapshot(mem, usr string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- leankg-memory usage: MEMORY.md %d%% (%d/%d) USER.md %d%% (%d/%d) -->\n",
		len(mem)*100/CoreFileBytes, len(mem), CoreFileBytes,
		len(usr)*100/CoreFileBytes, len(usr), CoreFileBytes)
	b.WriteString("# MEMORY.md\n")
	b.WriteString(mem)
	if mem != "" && !strings.HasSuffix(mem, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("# USER.md\n")
	b.WriteString(usr)
	if usr != "" && !strings.HasSuffix(usr, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// View returns the file starting at line offsetLine (1-based; 0 or less
// returns the whole file). The trailing newline of the last line is not
// included.
func (m *Memory) View(ctx context.Context, path string, offsetLine int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key, err := m.resolve(path)
	if err != nil {
		return "", err
	}
	data, err := m.readNote(key)
	if err != nil {
		return "", err
	}
	text := Redact(string(data))
	if offsetLine <= 1 {
		return strings.TrimSuffix(text, "\n"), nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if offsetLine > len(lines) {
		return "", nil
	}
	return strings.Join(lines[offsetLine-1:], "\n"), nil
}

// Create writes path with content, replacing any existing file.
// Exists reports whether path names an existing memory file (false for an
// invalid or escaping path).
func (m *Memory) Exists(path string) bool {
	key, err := m.resolve(path)
	if err != nil {
		return false
	}
	return m.inDir(key, func(dir *os.Root) error {
		_, err := dir.Stat(key)
		return err
	}) == nil
}

func (m *Memory) Create(ctx context.Context, path, content string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	key, err := m.resolve(path)
	if err != nil {
		return err
	}
	if err := bound(key, content); err != nil {
		return err
	}
	if err := m.writeNote(key, content); err != nil {
		return err
	}
	return m.reindex(ctx, key)
}

// Append adds content to an existing memory file, creating it when absent,
// and reindexes the key so the new lines become searchable rows. A raw file
// append would skip the index, which is how a written-but-unfindable file
// happens (found with the reflect mirroring, session/reflect.go MirrorToMemory).
func (m *Memory) Append(ctx context.Context, path, content string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	key, err := m.resolve(path)
	if err != nil {
		return err
	}
	// The bound is on the file as it will be after the append, not on the
	// fragment alone. Only a core file is bounded, so only it is read back.
	var prior []byte
	if isCoreFile(key) {
		prior, _ = m.readNote(key) // an absent file reads as empty
	}
	if err := bound(key, string(prior)+content); err != nil {
		return err
	}
	// Bound() gates the bound; the redaction gate is the stream below, so an
	// append cannot smuggle a pasted key in as text either.
	if err := m.inDir(key, func(dir *os.Root) error { return appendNote(dir, key, content) }); err != nil {
		return err
	}
	return m.reindex(ctx, key)
}

// StrReplace replaces the single occurrence of old with new. Zero or
// multiple occurrences fail with ErrAmbiguousMatch.
func (m *Memory) StrReplace(ctx context.Context, path, old, new string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	key, err := m.resolve(path)
	if err != nil {
		return err
	}
	data, err := m.readNote(key)
	if err != nil {
		return err
	}
	out, err := replaceOnce(string(data), old, new)
	if err != nil {
		return err
	}
	if err := bound(key, out); err != nil {
		return err
	}
	if err := m.writeNote(key, out); err != nil {
		return err
	}
	return m.reindex(ctx, key)
}

// Insert inserts content so that it starts at line insertLine (1-based);
// insertLine 0 (or less) prepends.
func (m *Memory) Insert(ctx context.Context, path, content string, insertLine int) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	key, err := m.resolve(path)
	if err != nil {
		return err
	}
	data, err := m.readNote(key)
	if err != nil {
		return err
	}
	existing := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(existing) == 1 && existing[0] == "" {
		existing = nil // empty file
	}
	inserted := strings.Split(content, "\n")
	at := insertLine - 1
	if at < 0 {
		at = 0
	}
	if at > len(existing) {
		at = len(existing)
	}
	lines := append(existing[:at], append(inserted, existing[at:]...)...)
	out := strings.Join(lines, "\n") + "\n"
	if err := bound(key, out); err != nil {
		return err
	}
	if err := m.writeNote(key, out); err != nil {
		return err
	}
	return m.reindex(ctx, key)
}

// Delete removes the file and its index rows.
func (m *Memory) Delete(ctx context.Context, path string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	key, err := m.resolve(path)
	if err != nil {
		return err
	}
	if err := m.inDir(key, func(dir *os.Root) error { return dir.Remove(key) }); err != nil {
		return err
	}
	return m.deleteRows(ctx, key)
}

// Rename moves a memory file, updating the index rows to the new path.
func (m *Memory) Rename(ctx context.Context, oldPath, newPath string) error {
	if err := m.ready(ctx); err != nil {
		return err
	}
	oldKey, err := m.resolve(oldPath)
	if err != nil {
		return err
	}
	newKey, err := m.resolve(newPath)
	if err != nil {
		return err
	}
	if oldKey == newKey {
		return nil
	}
	if err := m.inDir(newKey, func(dir *os.Root) error { return dir.Rename(oldKey, newKey) }); err != nil {
		return err
	}
	if err := m.deleteRows(ctx, oldKey); err != nil {
		return err
	}
	return m.reindex(ctx, newKey)
}

func replaceOnce(content, old, new string) (string, error) {
	n := strings.Count(content, old)
	if n != 1 {
		return "", fmt.Errorf("%w: %d occurrences", ErrAmbiguousMatch, n)
	}
	return strings.Replace(content, old, new, 1), nil
}

// bound enforces the core-file byte limit (error-not-truncate). It measures
// the redacted text, the bytes writeMemoryFile puts on disk: redaction can
// lengthen a value, so the raw length is not the file's length.
func bound(key, content string) error {
	if isCoreFile(key) {
		if used := len(Redact(content)); used > CoreFileBytes {
			return ErrOverflow{File: key, Used: used, Limit: CoreFileBytes}
		}
	}
	return nil
}

// isCoreFile reports whether key is a bounded core file (MEMORY.md, USER.md).
func isCoreFile(key string) bool { return key == "MEMORY.md" || key == "USER.md" }

// writeMemoryFile is the ONE place memory bytes reach a memory file: every
// write verb calls it (Append has appendNote), so redaction (FR-SMA-06) cannot
// be skipped by a new verb that forgot to call Redact itself. A read path never
// goes through it, so a read never rewrites a file.
func writeMemoryFile(dir *os.Root, key, content string) error {
	return dir.WriteFile(key, []byte(Redact(content)), 0o644)
}

// appendNote adds the redacted content to the memory file key.
func appendNote(dir *os.Root, key, content string) error {
	if err := dir.MkdirAll(filepath.Dir(key), leankghome.DirMode); err != nil {
		return err
	}
	f, err := dir.OpenFile(key, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(Redact(content)); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Redact masks secrets in MEMORY content before it reaches disk (FR-SMA-06).
//
// Every write verb already funnels through bound(), which is why this lives
// here rather than in six call sites: the same lesson an operator writes
// into a memory file is the one a telemetry row masks. Measured live before
// this existed — `import action=memory command=create path=topics/probe.md
// content=<fake keys>` wrote the file and grep found both keys INTACT.
//
// The caller's words are preserved (only the matched value is replaced), so
// a redacted lesson still explains what it was about.
func Redact(content string) string { return applyScrub(telemetry.Redact(content)) }

// redactEntry returns e with its content and every string inside its metadata
// masked by Redact. The bank write path applies it once per row, so the JSONL
// file and the FTS index are built from the same redacted text.
func redactEntry(e Entry) Entry {
	e.ID = Redact(e.ID) // the id is derived from the client session id
	e.Content = Redact(e.Content)
	e.Metadata = redactMetadata(e.Metadata)
	return e
}

// redactEntries applies redactEntry to each row before a read returns it, so a
// row written before write-side redaction existed is masked on read too.
// Redaction is idempotent, so a row already redacted is returned unchanged.
func redactEntries(rows []Entry) []Entry {
	eachParallel(len(rows), func(i int) { rows[i] = redactEntry(rows[i]) })
	return rows
}

// eachParallel calls fn for every index below n on up to GOMAXPROCS
// goroutines and returns when all are done. Redaction is most of what a bank
// read or rewrite costs, and rows are independent.
func eachParallel(n int, fn func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				fn(i)
			}
		})
	}
	wg.Wait()
}

// redactMetadata copies m with every string value redacted. Tags arrive as a
// []string and other values may nest, so the walk covers those shapes too.
func redactMetadata(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = redactValue(v)
	}
	return out
}

func redactValue(v any) any {
	switch x := v.(type) {
	case string:
		return Redact(x)
	case []string:
		out := make([]string, len(x))
		for i, s := range x {
			out[i] = Redact(s)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = redactValue(item)
		}
		return out
	case map[string]any:
		return redactMetadata(x)
	}
	return v
}
