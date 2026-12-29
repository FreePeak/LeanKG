// `leankg hook search`: one line of graph knowledge after a harness's own
// search. It adds to the search and never replaces it: it prints one line or
// nothing, always exits 0, ends within a hard deadline and only reads.
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/store"
)

// processStart is taken at package initialisation, so the deadline counts the
// time the process already spent before the verb ran.
var processStart = time.Now()

const (
	// searchHookBudget is the hard deadline from processStart. It leaves room
	// under 100 ms for loading and leaving the process.
	searchHookBudget = 75 * time.Millisecond
	// searchHookEnv set to off, 0 or false switches the hook off.
	searchHookEnv = "LEANKG_SEARCH_HOOK"
	// searchHookMaxLine keeps the line at about 80 tokens.
	searchHookMaxLine = 320
	// searchHookMinFiles is the spread of call sites worth a line by itself.
	searchHookMinFiles = 3
	// searchHookStateDir under the LeanKG home holds one empty file per symbol
	// shown, in one directory per session and agent.
	searchHookStateDir    = "hook-search"
	searchHookMaxSessions = 64
	searchHookMaxSymbols  = 200
)

var hookVerbs = map[string]verbFunc{"search": cmdHookSearch}

// cmdHook routes `leankg hook <event>`.
func cmdHook(ctx context.Context, args []string) error {
	if len(args) > 0 {
		if fn, ok := hookVerbs[args[0]]; ok {
			return fn(ctx, args[1:])
		}
	}
	return fmt.Errorf("usage: leankg hook search < hook.json")
}

func cmdHookSearch(ctx context.Context, _ []string) error {
	// Nothing but the answer may reach the harness, warnings included.
	log.SetOutput(io.Discard)
	runSearchHook(ctx, os.Stdin, os.Stdout, processStart.Add(searchHookBudget))
	return nil
}

// runSearchHook writes the answer for the hook JSON on stdin, or nothing. At
// deadline it returns whatever the work is doing; the process then exits.
func runSearchHook(ctx context.Context, stdin io.Reader, stdout io.Writer, deadline time.Time) {
	switch strings.ToLower(os.Getenv(searchHookEnv)) {
	case "off", "0", "false":
		return
	}
	wait := time.Until(deadline)
	if wait <= 0 {
		return
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	done := make(chan *searchAnswer, 1)
	go func() {
		var answer *searchAnswer
		defer func() {
			_ = recover() // a panic is one more reason to say nothing
			done <- answer
		}()
		raw, complete := readHookStdin(stdin, wait)
		var in searchHookInput
		if complete && json.Unmarshal(raw, &in) == nil {
			answer = searchHookAnswer(ctx, in)
		}
	}()
	select {
	case <-ctx.Done():
	case a := <-done:
		// The mark is last: a line that was never printed stays unsaid.
		if a == nil || ctx.Err() != nil || !a.seen.mark() {
			return
		}
		if a.event == "" {
			fmt.Fprintln(stdout, a.line)
			return
		}
		out, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": a.event, "additionalContext": a.line}})
		if err == nil {
			fmt.Fprintln(stdout, string(out))
		}
	}
}

type searchAnswer struct {
	line, event string
	seen        shownSymbol
}

// searchHookAnswer is the line for in, or nil. Every doubt is nil.
func searchHookAnswer(ctx context.Context, in searchHookInput) *searchAnswer {
	name := searchedIdentifier(in)
	if name == "" || in.SessionID == "" || !filepath.IsAbs(in.Cwd) {
		return nil
	}
	root := gitRoot(in.Cwd)
	if root == "" || !withinRoot(root, in.Cwd, in.ToolInput.Path) {
		return nil
	}
	seen := newShownSymbol(in.SessionID, in.AgentID, root, name)
	if seen.path == "" || seen.done() {
		return nil
	}
	if engine := os.Getenv("LEANKG_DB_ENGINE"); engine != "" && engine != store.EngineSQLite {
		return nil // the hook never opens a network connection
	}
	st, err := openStore(ctx, resolveProjectDir(root), "", store.RO)
	if err != nil {
		return nil
	}
	defer st.Close()
	line := searchFacts(ctx, st, root, name, resultWasCut(in.ToolResponse))
	if line == "" {
		return nil
	}
	if filepath.Clean(in.Cwd) != root {
		line += " --project " + core.ShellQuote(root)
	}
	if len(line) > searchHookMaxLine {
		return nil
	}
	return &searchAnswer{line: line, event: in.Event, seen: seen}
}

// namedKinds are the element types that make a name ambiguous for the query
// verbs; the value says whether the hook answers about that kind.
var namedKinds = map[string]bool{
	"function": true, "method": true, "constructor": true, "type": true, "class": true,
	"struct": true, "interface": true, "trait": true, "enum": true,
	"constant": false, "variable": false,
}

// searchFacts is the line about name in the project at root, or "" when the
// name is not exactly one function, method or type, the search already showed
// everything, or a file the answer rests on is not what the index holds.
func searchFacts(ctx context.Context, st store.Backend, root, name string, cut bool) string {
	if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || incomplete {
		return ""
	}
	if store.HeadSync(ctx, st) != store.HeadSyncMatch {
		return ""
	}

	// The tree is read beside the lookup and the graph walk.
	changes := make(chan worktreeState, 1)
	go func() {
		c, err := gitobj.WorktreeChanges(ctx, root)
		changes <- worktreeState{c, err}
	}()
	spelling, err := filesSpelling(ctx, st, root, name)
	if err != nil || len(spelling) == 0 {
		return ""
	}
	cached := &searchStore{Backend: st, name: name, spelling: spelling}
	named, err := cached.FindExact(ctx, name)
	if err != nil {
		return ""
	}
	if len(named) != 1 || !namedKinds[named[0].ElementType] {
		return ""
	}
	def := named[0]

	engine := core.New(cached, core.Options{ProjectDir: root})
	defer engine.Close()
	res, err := engine.Relations(ctx, "callers", def.QualifiedName, 0, 1<<30, "")
	if err != nil || len(res.Candidates) > 0 || res.Partial {
		return ""
	}
	sites, files := 0, map[string]bool{}
	involved := map[string]bool{def.FilePath: true}
	for _, row := range res.Rows {
		involved[row.File] = true
		if row.Rel != "implements" {
			sites += max(len(row.Lines), 1)
			files[row.File] = true
		}
	}
	for _, site := range res.Possible {
		file, _, _ := strings.Cut(site, ":")
		involved[file] = true
	}
	unresolved := res.PossibleTotal
	if sites+unresolved == 0 || !(cut || len(files) >= searchHookMinFiles || unresolved > 0) {
		return ""
	}
	if tree := <-changes; tree.err != nil || touched(root, name, involved, tree.changes) {
		return ""
	}
	open := fmt.Sprintf("possible=%d", unresolved)
	if res.UnreadFiles() > 0 {
		open += " near, not all files read"
	}
	if res.Unverified {
		open = "not verified"
	}
	return fmt.Sprintf("leankg: %s %s at %s:%d; %s in %s, %s. Transitive impact: leankg query %s --action impact --compress",
		def.ElementType, strings.TrimPrefix(def.QualifiedName, def.FilePath+"::"), def.FilePath, def.LineStart,
		count(sites, "call site"), count(len(files), "file"), open, name)
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

type worktreeState struct {
	changes []gitobj.Change
	err     error
}

// touched reports whether an uncommitted change can alter the answer: a changed
// file the answer names, or one that now spells name, or one that is gone.
func touched(root, name string, involved map[string]bool, changes []gitobj.Change) bool {
	for _, c := range changes {
		if involved[c.Path] {
			return true
		}
		if !index.Indexable(c.Path, 0) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.Path)))
		if err != nil || bytes.Contains(src, []byte(name)) {
			return true
		}
	}
	return false
}

// searchStore spares what core.Relations does that does not fit the deadline,
// through the same store roles. The graph walk and the rule for unresolved
// sites stay core's.
//
//   - A name lookup scans every element of the project (FindExact). An element
//     is declared in a file that spells its name, so the elements of those
//     files are enough, and a qualified name needs one file.
//   - Files lists every indexed file; core only takes the Go files to parse.
//   - Its own git status: the hook runs one beside it (touched).
type searchStore struct {
	store.Backend
	name     string
	spelling []string // indexed files that spell name

	mu    sync.Mutex
	named []store.Element
	read  bool
}

func (s *searchStore) FindExact(ctx context.Context, query string) ([]store.Element, error) {
	if file, _, ok := strings.Cut(query, "::"); ok {
		els, err := s.ElementsInFile(ctx, file)
		if el, found := graph.ExactQN(els, query); found {
			return []store.Element{el}, err
		}
		return nil, err
	}
	if query != s.name {
		return s.Backend.FindExact(ctx, query)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read {
		return s.named, nil
	}
	var named []store.Element
	for _, file := range s.spelling {
		els, err := s.ElementsInFile(ctx, file)
		if err != nil {
			return nil, err
		}
		for _, el := range els {
			if _, ok := namedKinds[el.ElementType]; ok && el.Name == s.name {
				named = append(named, el)
			}
		}
	}
	s.named, s.read = named, true
	return named, nil
}

// KVGet hides the root the index was built from, so core does not ask git for
// the uncommitted files a second time.
func (s *searchStore) KVGet(ctx context.Context, namespace, key string) (string, bool, error) {
	if namespace == store.IndexKVNamespace && key == store.RootKVKey {
		return "", false, nil
	}
	return s.Backend.KVGet(ctx, namespace, key)
}

// Files is one stand-in record per Go file that spells the name.
func (s *searchStore) Files(context.Context) ([]store.FileRecord, error) {
	var out []store.FileRecord
	for _, file := range s.spelling {
		if filepath.Ext(file) == ".go" {
			out = append(out, store.FileRecord{Path: file})
		}
	}
	return out, nil
}

// filesSpelling is the indexed files that spell name, read in parallel: one
// after another they take longer than the whole deadline. Any file it cannot
// read, or the deadline, is an error: a partial list would miss call sites.
func filesSpelling(ctx context.Context, st store.Backend, root, name string) ([]string, error) {
	records, err := st.Files(ctx)
	if err != nil {
		return nil, err
	}
	paths := make(chan string, len(records))
	for _, r := range records {
		if filepath.IsLocal(filepath.FromSlash(r.Path)) {
			paths <- r.Path
		}
	}
	close(paths)
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		failed error
		out    []string
	)
	want := []byte(name)
	for range min(runtime.NumCPU(), 8) {
		wg.Go(func() {
			for p := range paths {
				if ctx.Err() != nil {
					return
				}
				src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
				found := err == nil && bytes.Contains(src, want)
				mu.Lock()
				if err != nil && !os.IsNotExist(err) {
					failed = err
				}
				if found {
					out = append(out, p)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(out)
	return out, cmp.Or(failed, ctx.Err())
}

// gitRoot is the first directory at or above dir with a .git entry, else "".
func gitRoot(dir string) string {
	for dir = filepath.Clean(dir); ; {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// withinRoot reports whether the searched path, relative to cwd, is in root.
func withinRoot(root, cwd, path string) bool {
	if path == "" {
		return true
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// shownSymbol is the record that one symbol was told to one agent of a session.
// The names are hashes: no prompt, search or source text is stored.
type shownSymbol struct{ path string }

func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func newShownSymbol(session, agent, root, name string) shownSymbol {
	home := leankghome.Dir()
	if !filepath.IsAbs(home) {
		return shownSymbol{}
	}
	return shownSymbol{filepath.Join(home, searchHookStateDir, digest(session, agent), digest(root, name))}
}

func (s shownSymbol) done() bool {
	_, err := os.Lstat(s.path)
	return err == nil
}

// mark records the symbol and reports whether this call is the first to. A full
// session takes no more, and the oldest sessions are dropped.
func (s shownSymbol) mark() bool {
	session := filepath.Dir(s.path)
	shown, err := os.ReadDir(session)
	if len(shown) >= searchHookMaxSymbols {
		return false
	}
	if os.IsNotExist(err) {
		if os.MkdirAll(session, 0o700) != nil {
			return false
		}
		pruneSessions(filepath.Dir(session))
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func pruneSessions(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= searchHookMaxSessions {
		return
	}
	modified := func(e fs.DirEntry) time.Time {
		info, err := e.Info()
		if err != nil {
			return time.Time{}
		}
		return info.ModTime()
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return modified(b).Compare(modified(a)) })
	for _, e := range entries[searchHookMaxSessions:] {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}
