// Package index implements the regex-based incremental indexer of the Go
// engine (W1 scope of the Go rewrite).
//
// Documented ceilings (upgrade path: tree-sitter extraction in W2):
//   - Extraction is regex-per-language; bodies end at the next element start
//     (Python indentation-bounded, Markdown until a higher-level heading)
//     rather than brace/indent exactness.
//   - `calls` and `references` relationships are re-derived per directory: when
//     a directory has a changed file, every file of it is re-linked against the
//     directory's element names (changed files are rewritten; unchanged files
//     only have their call and reference edges replaced). A directory with no
//     changed file keeps its edges, so a deleted file's symbols stay linked from
//     its neighbours until that directory changes.
//   - Store.DeleteByFile removes relationships sourced by a file's elements;
//     edges pointing into a deleted file from other files survive until their
//     directory has a changed file.
//
// Deleted files: contract UPDATE (owner decision) — store.DeleteFileRecord
// exists and is called, so no stale code_files rows remain.
package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/lsp"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Result summarizes one IndexDir run.
type Result struct {
	SkippedLarge int // files over maxIndexFileBytes (vendored bundles)
	Files        int
	// DeletedFiles counts previously indexed files the reconcile removed
	// because the walk did not see them. Reported (not just performed) because
	// a walk root that is not the store's own root makes every outside file look
	// deleted — the failure mode that cost this repo's index 4,525 elements
	// during dogfooding. A nonzero value on an unchanged tree means the caller
	// pointed the index at the wrong root.
	DeletedFiles  int
	Elements      int
	Relationships int
	Skipped       int
	// Relinked counts directories with no changed file of their own whose calls
	// were linked again, because of a change elsewhere or a file they lost.
	Relinked int `json:"relinked,omitempty"`
	// ParseFallbacks counts changed files their parser rejected or did not
	// read to their end, and each was logged: a Go or script file is read in
	// part (goPartial, jsts), another by the regex tier. Zero is omitted from
	// JSON.
	ParseFallbacks int `json:"parse_fallbacks,omitempty"`
	// Failed counts changed files that could not be read or extracted. Each was
	// logged and left out of the store, so the next run tries it again.
	Failed int `json:"failed,omitempty"`
	// NotPresent counts those of Failed whose blob a partial clone does not hold.
	NotPresent int `json:"not_present,omitempty"`
}

// NotPresentNote says why files failed when their blobs are not there, else "".
func (r Result) NotPresentNote() string {
	switch r.NotPresent {
	case 0:
		return ""
	case 1:
		return "1 file is not present in this partial clone"
	}
	return fmt.Sprintf("%d files are not present in this partial clone", r.NotPresent)
}

// skipDirs are skipped path components during the walk and for git candidates;
// any dot-prefixed directory is skipped as well (skippedDir).
var skipDirs = map[string]bool{
	".git": true, "target": true, "node_modules": true, "vendor": true,
	".leankg": true, "dist": true, "build": true, ".worktrees": true,
	".worktree": true,
}

// extLang maps an indexable file extension to its language tag
// (extension without the dot).
var extLang = map[string]string{
	".go": "go", ".rs": "rust", ".ts": "ts", ".tsx": "tsx",
	".js": "js", ".jsx": "jsx", ".py": "py", ".md": "md",
	".java": "java", ".kt": "kotlin", ".kts": "kotlin",
	".swift": "swift", ".m": "objc", ".mm": "objc", ".dart": "dart",
	// expanded set (extract_langexp.go)
	".c": "c", ".h": "c",
	".cpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hpp": "cpp", ".hh": "cpp", ".hxx": "cpp", ".h++": "cpp",
	".cs":  "csharp",
	".php": "php", ".phtml": "php",
	".rb": "ruby", ".ruby": "ruby", ".rake": "ruby", ".gemspec": "ruby",
	".scala": "scala", ".sc": "scala",
	".pl": "perl", ".pm": "perl", ".t": "perl",
	".lua": "lua",
	".hs":  "haskell", ".lhs": "haskell",
	".ex": "elixir", ".exs": "elixir",
	// language-expansion wave 2 (extract_langexp2.go)
	".cr": "crystal",
	".cu": "cuda", ".cuh": "cuda",
	".cyp": "cypher",
	".elm": "elm",
	".erl": "erlang", ".hrl": "erlang",
	".fs": "fsharp", ".fsi": "fsharp", ".fsx": "fsharp",
	".glsl": "glsl", ".vert": "glsl", ".frag": "glsl", ".geom": "glsl", ".tesc": "glsl", ".tese": "glsl", ".comp": "glsl",
	".hlsl": "hlsl", ".fx": "hlsl", ".fxh": "hlsl", ".hlsli": "hlsl",
	".nim": "nim", ".nims": "nim",
	".ml": "ocaml", ".mli": "ocaml",
	".sql": "sql", ".pls": "sql",
	".ps1": "powershell", ".psm1": "powershell", ".psd1": "powershell",
	".qs":  "qsharp",
	".sol": "solidity",
	".sv":  "systemverilog", ".svh": "systemverilog",
	".v": "verilog", ".vh": "verilog",
	".zig": "zig",
}

// readInPart reports a language whose rejected file keeps what its parser read
// and is listed as partial; a rejected file of another is listed as not parsed.
func readInPart(lang string) bool { return lang == "go" || isScriptLang(lang) }

// maxIndexFileBytes bounds the walker: larger files are counted and skipped
// (minified/vendored bundles are ~1 MB and semantically flat; regex
// extraction on them is slow and useless).
const maxIndexFileBytes = 1 << 20

// maxFileBytes is the largest file of this path that is indexed. A large Go file
// is generated source that calls into the rest of the program, so leaving it out
// would make a caller list look complete when it is not.
func maxFileBytes(rel string) int64 {
	if strings.HasSuffix(rel, ".go") {
		return gitobj.MaxBlobBytes
	}
	return maxIndexFileBytes
}

// MaxFileBytes is the size limit of the file rel in an index run.
func MaxFileBytes(rel string) int64 { return maxFileBytes(rel) }

// extOwner resolves a file extension to its language: through the registry
// when given (lazy activation — only codebase-detected languages own their
// extensions), else the static map (legacy all-on behavior).
type extOwnerFunc func(ext string) (string, bool)

func staticOwner(ext string) (string, bool) {
	l, ok := extLang[ext]
	return l, ok
}

// IndexDir indexes dir, re-extracts changed/new files, drops deleted ones and
// returns per-run counters. A git repository root with a commit is indexed from
// HEAD (committed content, change detection by blob ID); any other directory is
// walked from disk. Walked files whose size+mtime match the stored record or
// whose SHA-256 matches ContentHash are skipped without any writes.
func IndexDir(ctx context.Context, st Store, dir string) (Result, error) {
	return IndexDirWith(ctx, st, dir, nil)
}

// IndexDirWith runs IndexDir through a language registry: when reg != nil,
// only languages currently ACTIVE for the opened codebase own extensions
// (lazy activation; a .kt file in a Go-only tree is skipped, not indexed),
// and extraction routes by the owner language. reg == nil keeps the legacy
// static behavior.
func IndexDirWith(ctx context.Context, st Store, dir string, reg *langs.Registry) (Result, error) {
	owner := staticOwner
	if reg != nil {
		owner = func(ext string) (string, bool) {
			l, ok := reg.ExtOwner(ext)
			return string(l), ok
		}
	}
	store.ClearStopped(st)
	res, err := indexDir(ctx, st, dir, owner)
	if err != nil {
		return res, err
	}
	store.ClearStopped(st) // the run ended well, whatever was recorded during it
	// Post-index LSP enrichment (Rust lsp/bridge parity): merge server symbols
	// into the stored elements and upgrade typed call edges. Absent servers are
	// recorded as reasons on the result, never errors — a codebase with no LSP
	// server indexes exactly as before.
	// Opt-in, like Rust (indexer.typed_resolve defaults to "off" and the bridge
	// is configured per project): a codebase without leankg.yaml lsp/indexer
	// config indexes exactly as before, spawning nothing. With config present,
	// servers merge their symbols and typed call edges into the store.
	// The config is repository content and names the commands to run, so a
	// process that indexes content other people control skips it whole.
	if res.Files > 0 {
		if _, _, configured := lsp.LoadProject(dir); configured {
			if why := setupcfg.Distrust(dir); why != "" {
				log.Printf("index: %s: language servers configured in leankg.yaml not run: %s", dir, why)
				return res, nil
			}
			er, err := lsp.Enrich(ctx, st, dir, activeLangTags(reg))
			if err != nil {
				return res, err
			}
			if er.Enabled {
				res.Elements += er.NewElements
				res.Relationships += er.CallsUpgraded
			}
		}
	}
	return res, nil
}

// Index-root tripwire (RS-02). Stored file paths are relative to the walk
// root and the reconcile below deletes every stored path the walk does not
// see, so walking a DIFFERENT root against an existing store reads the whole
// project as deleted — `import repo <sibling>` replaced a 48-file index with
// one file. The store records the root it was built from and refuses any
// other; RebaseRoot is the deliberate escape for a moved checkout.
const (
	rootKVNamespace = store.IndexKVNamespace
	rootKVKey       = store.RootKVKey
)

// CanonicalRoot is the form a walk root is recorded and compared in:
// absolute and symlink-resolved, so /tmp and /private/tmp agree.
func CanonicalRoot(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return filepath.Clean(dir)
}

// DataVolume is where macOS mounts the volume of the home folders; what is on
// it also shows from the top.
const DataVolume = "/System/Volumes/Data"

// Within reports whether path is dir or lies below it, as the disk sees it:
// another letter case or mount path of a folder is that folder.
func Within(path, dir string) bool {
	want, err := os.Stat(dir)
	if err != nil || path == "" {
		return false
	}
	paths := []string{filepath.Clean(path)}
	if other := filepath.Join(DataVolume, path); SameFolder(other, path) {
		paths = append(paths, other)
	}
	for _, p := range paths {
		for ; ; p = filepath.Dir(p) {
			if info, err := os.Stat(p); err == nil && os.SameFile(info, want) {
				return true
			}
			if p == filepath.Dir(p) {
				break
			}
		}
	}
	return false
}

// SameFolder reports whether two paths name one entry of the disk; a link at
// the end of a path is not what it leads to.
func SameFolder(a, b string) bool {
	x, errA := os.Lstat(a)
	y, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// IsGitKeyed reports whether a stored content hash names a git blob
// ("git:<blob oid>") rather than the SHA-256 of walked bytes.
//
// It is the marker that says "this store was built from the repository's
// objects": only such a record can be compared against a tree, because only
// such a record's content is guaranteed to BE the tree's content. A
// filesystem-scanned store records SHA-256 hashes and must never be pruned
// against a git tree.
func IsGitKeyed(contentHash string) bool {
	return isGitKey(contentHash)
}

// rollbackDir removes the files a directory began writing before it failed or
// was cancelled, so a rerun re-indexes them. The record goes first: a record
// that outlived its elements would read as current and be skipped forever,
// while a missing record makes the rerun extract the file again. The original
// error is returned; a rollback failure is joined to it.
func rollbackDir(ctx context.Context, st store.IndexWriter, touched []string, err error) error {
	for _, p := range touched {
		if uerr := st.DeleteFileRecord(ctx, p); uerr != nil {
			return errors.Join(err, uerr)
		}
		if uerr := st.DeleteByFile(ctx, p); uerr != nil {
			return errors.Join(err, uerr)
		}
	}
	return err
}

// DeleteFiles removes the store content of the given file paths: the
// elements and relationships the files own, and their file records. The
// elements go first: the record is what makes a rerun see a missing file
// again, so a failure between the two converges. rollbackDir takes the
// opposite order for a file that is still on disk.
//
// It is the shared delete step of the incremental index reconcile (a file the
// walk does not see any more) and of the maintenance reconcile against HEAD
// (a file the tree does not contain any more), so both remove a file the
// same way.
//
// It does NOT touch vectors: vectors are keyed by qualified name, not by
// file, and a vector whose element is gone is an ORPHAN — removed by the
// orphan sweep (store.DeleteOrphanVectors), never by a per-file delete
// (which would also discard the vectors of a changed file's unchanged
// symbols).
func DeleteFiles(ctx context.Context, st store.IndexWriter, paths []string) (int, error) {
	n := 0
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		// The pair runs detached from ctx, so a cancel never stops it between
		// the elements and the record.
		wctx := context.WithoutCancel(ctx)
		if err := st.DeleteByFile(wctx, p); err != nil {
			return n, err
		}
		if err := st.DeleteFileRecord(wctx, p); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RebaseRoot records dir as the store's index root, replacing any previous
// one (`leankg index --rebase-root` after moving a checkout).
func RebaseRoot(ctx context.Context, st store.KV, dir string) error {
	return st.KVSet(ctx, rootKVNamespace, rootKVKey, CanonicalRoot(dir))
}

// checkRoot enforces the tripwire: a store with no recorded root (built
// before RS-02, or empty) adopts dir; a store with files and a different
// recorded root refuses the walk before anything is deleted.
func checkRoot(ctx context.Context, st store.KV, dir string, hasFiles bool) error {
	want := CanonicalRoot(dir)
	got, ok, err := st.KVGet(ctx, rootKVNamespace, rootKVKey)
	if err != nil {
		return err
	}
	if ok && got != "" && got != want && hasFiles {
		return errs.NewError(errs.IndexRootMismatch,
			fmt.Sprintf("this store was indexed from %q; walking %q would delete every element outside it", got, want),
			"index the recorded root, open the other directory as its own project, or run `leankg index --rebase-root <dir>` if the checkout moved")
	}
	if !ok || got != want {
		return st.KVSet(ctx, rootKVNamespace, rootKVKey, want)
	}
	return nil
}

// extractorVersion versions what the extractors put into an element
// (content, boundaries, edge rules). Unchanged files are skipped by the
// size+mtime / content-hash signals, so an extractor change would otherwise
// reach a store only as its files happen to change: v2 (RS-10, leading doc
// comments in content; signature-only names as references) never reached
// an existing store at all; v3 (#531, word boundary after the TS/JS
// `function` keyword) drops phantom elements such as `ality` from
// `functionality`; v4 (incremental edge fix): stores indexed before it lost
// cross-file edges on incremental runs, and the bump re-extracts them once;
// v5 (doc-comment boundaries, type/class references only, line comments not
// scanned): stores indexed before it carry calls edges from prose mentions and
// absorbed doc blocks, and the bump re-extracts them once; v6 (Go definitions
// from the go/parser AST: package-level const and var names, every type kind,
// AST line ranges, generic receivers owned by the bare type name) changes the
// Go element set and ranges, so stores re-extract once; v7 (same-named
// elements of one file get distinct qualified names, Room query edges name the
// entity class, Hilt provided types are trimmed): stores indexed before it lost
// same-named elements on upsert and carry edges to table names and padded types;
// v8 (Go call and reference edges from the AST: whole-body name seeds with
// call-site lines, no word heuristic for AST elements, locals and comments never
// edges) changes every Go edge set, so stores re-extract once; v9 (cross-package
// Go edges: qualified alias.Name calls, method seeds by name and interface
// dispatch, uncalled method values as references) adds edges that no v8 store
// has, so stores re-extract once; v10 (receiver-typed Go method resolution: a
// method seed resolves through the receiver's static type, field reads and
// stdlib receivers make no edge) replaces
// v9's name-only edges, so stores re-extract once; v11 (interface
// dispatch needs the implementer's full method set, which the directory KV
// record now carries) changes the same record, so stores re-extract once; v12
// (unknown receivers link to nothing; constructor results of the run's packages
// are in the KV record) changes the same record and the edges, so stores
// re-extract once. v13 (Go package elements, one per directory, with imports
// edges between the package directories a Go file imports) adds elements and
// edges that no v12 store has. v14 (receivers typed by an inline interface
// literal dispatch like a named local interface) adds call edges that no v13
// store has. v15 is the merge of both: a store recorded under v12, v13 or v14
// re-extracts every file once. v16 (every call site of a Go edge kept in its
// "lines" metadata; interface method specs as method elements, linked from the
// interface-typed call sites) adds elements and metadata no v15 store has. v17
// (Go imports resolve inside module boundaries, from the go.mod files that cover
// the run) changes the imports and cross-package edges that v16 resolved by
// suffix. v18 (blank and dot imports make imports edges of the package graph)
// adds the edges of those imports. v19 (the ast-tier Go fixes: method values
// and explicit instantiations seed call edges, generic receivers are named alike
// in both Go tiers, external test packages stay out of the package's name table,
// and the per-file edge ceiling counts call edges only) changes Go edges and
// element names that no v18 store has.
// v20 (main's #601 regex-tier lexer, merged into this branch): brace-bounded
// spans and comments that make no call edge, in every non-Go language and in
// a Go file the parser rejects. Main recorded that as v5 (stores indexed
// before it hold a span that runs into the next declaration's comment, and a
// false calls edge from that comment); v5 is already taken above by the
// doc-comment boundaries, so the merged bump is 20.
// A store recorded under another version re-extracts every file once.
// 21: receivers typed from a method's results and a constructed value's field.
// 22: //line directives no longer move Go lines, and std-module imports resolve.
// 23: method expressions (T.M) and method values sent or ranged over make edges,
// and the per-file edge ceiling no longer drops Go calls.
// 24: range and index variables have the element type of what they read;
// dispatch through another package's interface; Go files up to 8 MiB.
// 25: an incremental run re-links the directories a change can answer
// differently, from the records each now keeps.
// 26: the uses of each Go file are stored by name (go_uses).
// 27: newer Go syntax is parsed, a rejected Go file keeps its partial tree, and
// both are listed.
// 28: TypeScript and JavaScript definitions and edges from a scope and import
// resolver (tsgraph.go).
// 29: the files a grammar refuses are listed as not parsed, and the files an
// edge cap cut; Java, Kotlin and Swift overloads, Swift initializers and
// protocol functions are elements. (A tree-sitter build also called this 28.)
// 30: Go names link only inside one program and one build; tracked source under
// build and dist is indexed.
// 31: Go receivers are typed through method results, fields, embedded types,
// make and conversions; names of dot imports resolve.
// 32: Java, Kotlin, Swift, Objective-C and Dart calls come from the parse tree,
// each with its line; a name that is only written makes no call of a function.
// 33: a lookup through an interface records the methods it needs.
// 34: a TypeScript receiver that is another name of this is this, a decorated
// parameter keeps its type, and a decorator ends the value written before it.
// 35: a Go receiver that is a package variable has the type its declaration
// gives; a name bound in an ended block no longer types a later use of it.
// 36: the entry points of each TypeScript and JavaScript file are stored
// (tsentry.go).
// 37: the functions of an object that a TypeScript function returns or a
// service tag is given are elements, and their members resolve (tsservice.go).
// 38: a recorded place of a tag says that a member holds an instance, and a
// tag has more places that are not seen.
// 39: TypeScript interfaces, type aliases and enums, and the module constants
// that a call or an object builds, are elements, with their uses and with
// "implements" and "inherits_from" edges.
// 40: a TypeScript type and a value of one name in one scope are one element,
// with the uses of both.
// 41: a doc block too long for the stored content is thinned, so that the
// declaration under it is stored.
// 42: a Go import is linked inside the module of the importing file; of two
// modules of one path, stores linked it to the first one.
// 43: an exported constant that is an array or a literal is a symbol, and a
// "var" of a TypeScript or JavaScript block belongs to its function.
// 45: the target of a go.mod replace is no module boundary; it could take a
// directory from its module for every file.
// 46: a Go import without a written name is used under the name of the package
// clause of what it names, not the one guessed from its path.
// The build's tier is part of the version: the two builds extract differently.
const extractorVersion = "46" + extractorTier

const extractorKVKey = "extractor_version"

const reextractKVKey = "reextract_cursor"

// ErrBudget is returned when the time budget given to WithBudget is spent
// between two directories: the run stopped on purpose and resumes next time.
var ErrBudget = errors.New("index: time budget spent")

type budgetKey struct{}

// WithBudget returns ctx carrying a time budget. Once spent is closed, the run
// stops between directories (a started directory always finishes).
func WithBudget(ctx context.Context, spent <-chan struct{}) context.Context {
	return context.WithValue(ctx, budgetKey{}, spent)
}

func indexDir(ctx context.Context, st Store, dir string, owner extOwnerFunc) (res Result, err error) {
	prev, err := st.Files(ctx)
	if err != nil {
		return res, err
	}
	// A docindex-keyed record is another producer's: it is neither trusted
	// (the index re-extracts the file) nor deleted (docindex owns it).
	prevByRel := make(map[string]store.FileRecord, len(prev))
	for _, f := range prev {
		if !IsDocKeyed(f.ContentHash) {
			prevByRel[f.Path] = f
		}
	}
	if err := checkRoot(ctx, st, dir, len(prev) > 0); err != nil {
		return res, err
	}
	ver, _, err := st.KVGet(ctx, rootKVNamespace, extractorKVKey)
	if err != nil {
		return res, err
	}
	reextract := len(prev) > 0 && ver != extractorVersion
	if ver != extractorVersion && !reextract {
		// An empty store has nothing to re-extract: stamp the version now, so a
		// run the budget cuts short is not taken for an upgrade on the next run.
		if err := st.KVSet(ctx, rootKVNamespace, extractorKVKey, extractorVersion); err != nil {
			return res, err
		}
	}
	// An upgrade resumes from the last directory it finished, recorded as
	// "<version>\n<dir>"; a cursor of another version says nothing about this one.
	var cursor string
	if reextract {
		v, _, err := st.KVGet(ctx, rootKVNamespace, reextractKVKey)
		if err != nil {
			return res, err
		}
		if cv, cdir, ok := strings.Cut(v, "\n"); ok && cv == extractorVersion {
			cursor = cdir
		}
	}
	spent, _ := ctx.Value(budgetKey{}).(<-chan struct{})

	// The store is marked before the first graph write and cleared at the end,
	// so a run that stops in between is not taken for a finished one.
	resumed, err := store.IndexIncomplete(ctx, st)
	if err != nil {
		return res, err
	}
	marked := resumed
	named, _ := st.(goElementsNamer) // before st is wrapped below
	reclaimer, _ := st.(deferredReclaimer)
	// A finished store that takes changes is swept for those alone. A new,
	// interrupted or upgraded one is swept whole.
	uses, _ := st.(store.GoUseStore) // nil on a store that keeps none
	var scope *sweepScope
	if sw, ok := st.(scopedSweeper); ok && len(prev) > 0 && !resumed && !reextract {
		scope = &sweepScope{Store: st, sweeper: sw, names: map[string]bool{}}
		st = scope
	}
	mark := func() error {
		if marked {
			return nil
		}
		marked = true
		return store.SetIndexIncomplete(ctx, st, true)
	}

	// A repository root with commits is indexed from HEAD (committed content
	// only, never the working tree). Any other directory walks the disk.
	//
	// The blobs are listed for the commit HEAD names AT THIS MOMENT, not for
	// a moving HEAD: the commit id is recorded alongside them, and the two
	// must describe the same tree (a HEAD that moves between the listing and
	// the record would make the store claim a commit it never read).
	headCommit, blobs, fromGit, err := gitobj.HeadSnapshot(ctx, dir)
	if err != nil {
		return res, err
	}
	var cands []candidate
	var rd *gitobj.Reader // git source only: one cat-file process per run
	if fromGit {
		cands = gitCandidates(blobs, owner, &res)
		if rd, err = gitobj.NewReader(ctx, dir); err != nil {
			return res, err
		}
		defer func() {
			if cerr := rd.Close(); err == nil {
				err = cerr
			}
		}()
		if cands, err = sizeCandidates(cands, rd, &res); err != nil {
			return res, err
		}
	} else if cands, err = walkCandidates(ctx, dir, owner, &res); err != nil {
		return res, err
	}
	onDisk := make(map[string]bool, len(cands))
	for _, c := range cands {
		onDisk[c.rel] = true
	}

	// Deleted files: previously indexed, absent from the source.
	var missing []string
	for rel := range prevByRel {
		if onDisk[rel] {
			continue
		}
		missing = append(missing, rel)
	}
	if len(missing) > 0 {
		if err := mark(); err != nil {
			return res, err
		}
	}
	// Recorded before the files go: a run that stops after it can no longer
	// tell which directories lost a file.
	goGone, err := goneGoDirs(ctx, st, missing, resumed)
	if err != nil {
		return res, err
	}
	deleted, err := DeleteFiles(ctx, st, missing)
	if err != nil {
		return res, err
	}
	res.DeletedFiles += deleted
	unparsed, err := loadFileList(ctx, st, unparsedNamespace)
	if err != nil {
		return res, err
	}
	if err := unparsed.drop(ctx, st, missing); err != nil {
		return res, err
	}
	cut, err := loadFileList(ctx, st, cutNamespace)
	if err != nil {
		return res, err
	}
	if err := cut.drop(ctx, st, missing); err != nil {
		return res, err
	}

	// Changed/new files. A git candidate is keyed by its blob ID: a stored record
	// with the same key is skipped without reading anything. A walk candidate
	// keeps the 3-signal check (size+mtime, then SHA-256). Extraction and writes
	// are grouped PER DIRECTORY:
	//   (a) memory stays bounded by one package at a time (a 40k-file tree
	//       previously buffered every file's elements before writing);
	//   (b) call targets are scoped to the same package — matching against a
	//       run-global name map linked unrelated same-named elements across
	//       projects (Start/New/String/Error), producing bogus cross-repo
	//       edges on polyrepos.
	// Ceiling: no import/type resolution, so cross-package calls are not
	// linked (upgrade path: tree-sitter symbol tables).
	type changedFile struct {
		candidate
		hash string
	}
	var rekeys []store.FileRecord // walk-written records that match a blob
	byDir := map[string][]changedFile{}
	dirCands := map[string][]candidate{} // every candidate of a directory, changed or not
	var dirOrder []string
	for _, c := range cands {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		d := dirOf(c.rel)
		dirCands[d] = append(dirCands[d], c)
		rec, seen := prevByRel[c.rel]
		trusted := seen && (!reextract || dirOf(c.rel) <= cursor)
		var hash string
		if c.oid != "" {
			hash = gitKey(c.oid)
			if trusted && rec.ContentHash == hash {
				res.Skipped++
				continue
			}
			// Only a walk-written record can hold a SHA-256 of the bytes, so a
			// record already keyed to a blob is changed without reading it.
			if trusted && !isGitKey(rec.ContentHash) {
				content, err := c.content(rd)
				if err != nil {
					return res, err
				}
				if rec.ContentHash == sha256Hex(content) {
					// Same bytes, written by the walk: adopt the blob key, no extraction.
					rekeys = append(rekeys, store.FileRecord{Path: c.rel, Size: c.size, ContentHash: hash})
					res.Skipped++
					continue
				}
			}
		} else {
			if trusted && rec.Size == c.size && rec.MtimeNS == c.mtimeNS {
				res.Skipped++
				continue
			}
			content, err := c.content(rd)
			if err == nil {
				hash = sha256Hex(content)
			} // else the directory loop reads it again, and skips it there
			if err == nil && trusted && rec.ContentHash == hash {
				// Content identical despite size/mtime signal mismatch: skip, no
				// writes (the stored record stays as-is per contract, so the next
				// run re-hashes this file — acceptable).
				res.Skipped++
				continue
			}
		}
		if _, ok := byDir[d]; !ok {
			dirOrder = append(dirOrder, d)
		}
		byDir[d] = append(byDir[d], changedFile{candidate: c, hash: hash})
	}
	if len(rekeys) > 0 {
		if err := st.UpsertFiles(ctx, rekeys); err != nil {
			return res, err
		}
	}
	if len(dirOrder) > 0 {
		if err := mark(); err != nil {
			return res, err
		}
	}
	slices.Sort(dirOrder) // a stable order across runs, so the cursor means the same thing in each
	changedDirs := make(map[string]bool, len(dirOrder))
	for _, d := range dirOrder {
		changedDirs[d] = true
	}
	mods, err := loadGoModules(dir, goPackageDirs(cands), blobs, rd)
	if err != nil {
		return res, err
	}
	lost := map[string]bool{}
	for _, d := range goGone {
		lost[d] = true
	}
	for _, m := range missing {
		lost[dirOf(m)] = true
	}
	pr, err := refreshPackages(ctx, st, cands, goGone, changedDirs, mods, rd, &res)
	if err != nil {
		return res, err
	}
	cx, err := newCrossIndex(ctx, st, named, dirCands, changedDirs, lost, rd, mods)
	if err != nil {
		return res, err
	}
	// The extractions below learn the names of the imports of the run.
	ctx = context.WithValue(ctx, importNameKey{}, cx.importNames(dirCands, rd))
	// After the changed directories, so a run the budget cuts short still gets
	// through them.
	for _, d := range slices.Sorted(maps.Keys(cx.relink)) {
		if !changedDirs[d] {
			dirOrder = append(dirOrder, d)
			res.Relinked++
		}
	}

	cx.ts = newTSProject(repoReader(dir, blobs, rd), scriptFiles(dirCands))
	// Whether the script files this run does not change need linking again
	// (tsrelink.go). A first index links them all anyway.
	relinkAll := false
	if len(prev) > 0 {
		relinkAll = resumed || slices.ContainsFunc(missing, IsScriptPath)
		if !relinkAll {
			var changed []string
			for _, d := range dirOrder {
				for _, f := range byDir[d] {
					if isScriptLang(f.lang) {
						changed = append(changed, f.rel)
					}
				}
			}
			if relinkAll, err = scriptsStale(ctx, st, cx.ts, changed); err != nil {
				return res, err
			}
		}
		if relinkAll {
			if err := mark(); err != nil {
				return res, err
			}
		} else if cx.ts.services, err = serviceState(ctx, st); err != nil {
			return res, err
		}
	}
	linked := map[string]bool{} // files whose edges this run wrote

	// pendingFile pairs each extracted file with its own record: a specialist
	// file that writes itself is dropped here, so later files must not shift.
	type pendingFile struct {
		changedFile
		fe  fileElements
		src []byte
	}
	// ctx is checked per file, not per directory: one package can hold
	// thousands of files, and a cancel must stop it within a file's work.
	//
	// A file's writes run detached from ctx (wctx), so a cancel takes effect
	// between files, never inside one. Call edges are resolved against every
	// file of the same directory, changed or unchanged. A cancel part-way
	// through a directory rolls back the changed files it finished there, and
	// the unchanged files' edges are replaced before any changed file is written,
	// so the rerun sees the changed files as changed and resolves every call
	// against the same name set as an uninterrupted run.
	//
	// The time budget is soft: once spent, the run stops BETWEEN directories,
	// so every directory it started is finished and kept, and none is rolled
	// back. An upgrade (reextract) records a cursor after each finished
	// directory, so the next run re-extracts only the directories after it.
	wctx := context.WithoutCancel(ctx)
	partial, err := PartialSet(ctx, st)
	if err != nil {
		return res, err
	}
	// The writes of a first index run behind the extraction, many files to a
	// transaction (dirWriter).
	writer := newDirWriter(st, len(prev) == 0 && !resumed)
	defer func() { err = writer.close(wctx, &res, err) }()
	for i, d := range dirOrder {
		if i > 0 && !writer.behind {
			if err := stopped(ctx, spent); err != nil {
				return res, err
			}
		}
		files := byDir[d]
		// A rollback of this directory returns the counts as they stood before
		// it: nothing the directory wrote is stored after the rollback.
		dirStart := res
		pending := make([]pendingFile, 0, len(files))
		var touched []string // files whose writes began in this directory, specialists included
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return dirStart, rollbackDir(wctx, st, touched, err)
			}
			src, err := f.content(rd)
			if err != nil {
				// A blob read that fails is the object reader, not one file.
				if f.oid == "" {
					if werr := writer.wait(&res); werr != nil {
						return dirStart, werr
					}
					err = skipFile(wctx, st, f.rel, err, &res)
				}
				if err != nil {
					return dirStart, rollbackDir(wctx, st, touched, err)
				}
				continue
			}
			// A specialist writes as it reads, after the directory before it.
			if SpecialistClaim(f.rel) {
				if err := writer.wait(&res); err != nil {
					return dirStart, err
				}
			}
			handled, err := indexSpecialistFile(wctx, st, f.rel, src, f.size, f.mtimeNS, f.hash, &res)
			if handled {
				touched = append(touched, f.rel) // its writes began, so a rollback covers it
			}
			if err != nil {
				return dirStart, rollbackDir(wctx, st, touched, err)
			}
			if handled {
				continue // the specialist own its extraction AND its writes
			}
			fe, err := extractFileAs(ctx, f.rel, src, f.lang)
			if err != nil {
				return dirStart, rollbackDir(wctx, st, touched, err)
			}
			if fe.failErr != nil {
				if err := writer.wait(&res); err != nil {
					return dirStart, err
				}
				if err := skipFile(wctx, st, f.rel, fe.failErr, &res); err != nil {
					return dirStart, rollbackDir(wctx, st, touched, err)
				}
				continue
			}
			if fe.fallbackErr != nil {
				res.ParseFallbacks++
				log.Printf("index: %s: %v", f.rel, fe.fallbackErr)
			}
			cx.ts.link(&fe)
			fe.markElements(f.hash, src)
			if f.lang != "kotlin" {
				src = nil // only the Kotlin extras read it again
			}
			pending = append(pending, pendingFile{changedFile: f, fe: fe, src: src})
		}
		// The unchanged files of a directory with a changed file are re-linked:
		// their elements join name resolution and their call edges are replaced
		// before the changed files are written, so an edge follows a symbol that
		// was added, moved or removed beside it. Their elements, file records and
		// vectors are not touched, and their counts stay in Skipped.
		var siblings []fileElements
		if len(pending) > 0 || cx.relink[d] {
			changed := make(map[string]bool, len(files))
			for _, f := range files {
				changed[f.rel] = true
			}
			sib, err := extractSiblings(ctx, dirCands[d], changed, rd, cx.ts)
			if err != nil {
				return dirStart, rollbackDir(wctx, st, touched, err)
			}
			siblings = sib
		}
		// Names are collected in candidate order, as a full index collects them,
		// so the per-element edge ceilings pick the same targets.
		markPrograms(len(pending)+len(siblings), func(i int) *fileElements {
			if i < len(pending) {
				return &pending[i].fe
			}
			return &siblings[i-len(pending)]
		})
		reached := map[string]bool{}
		for _, p := range pending {
			p.fe.addReached(reached)
		}
		for _, fe := range siblings {
			fe.addReached(reached)
		}
		extracted := make(map[string][]indexedElem, len(pending)+len(siblings))
		for _, p := range pending {
			extracted[p.rel] = p.fe.elements
		}
		for _, fe := range siblings {
			extracted[fe.rel] = fe.elements
		}
		var dirEls []indexedElem // package-scoped call targets, in candidate order
		for _, c := range dirCands[d] {
			dirEls = append(dirEls, extracted[c.rel]...)
		}
		// The members of a returned object are reached through the object, never
		// by a name another file of the directory spells.
		named := dirEls
		if len(reached) > 0 {
			named = slices.DeleteFunc(slices.Clone(dirEls), func(e indexedElem) bool { return reached[e.qn] })
		}
		names := nameTableOf(named)
		if err := cx.prefetch(ctx, st, dirEls); err != nil {
			return res, err
		}
		cx.startUses()
		// Every name is resolved here. What follows only writes, so it can run
		// behind the extraction of the next directory.
		var size int64
		siblingRels := make([]resolvedFile, len(siblings))
		for i, fe := range siblings {
			rels, isCut := fileRelationships(fe, names.forFile(cx, fe))
			siblingRels[i] = resolvedFile{callEdges(fe, rels), isCut}
		}
		fileRels := make([]resolvedFile, len(pending))
		for i := range pending {
			p := &pending[i]
			size += p.size
			rels, isCut := fileRelationships(p.fe, names.forFile(cx, p.fe))
			fileRels[i] = resolvedFile{rels, isCut}
			p.fe.releaseSeeds()
		}
		used := cx.used
		write := func(res *Result) error {
			// A rollback stores what is gathered first, then takes this
			// directory's files out again.
			rollback := func(err error) error {
				return rollbackDir(wctx, st, touched, errors.Join(writer.batch.flush(wctx), err))
			}
			// A cut file is listed before its links are written, and a whole one is
			// unlisted after the directory, so a stopped run lists too much.
			var whole []string
			// Sibling edges go first: a cancel or crash after this point leaves the
			// changed files' records stale, so the rerun redoes the whole directory.
			for i, fe := range siblings {
				if err := ctx.Err(); err != nil {
					return rollback(err)
				}
				rels := siblingRels[i].rels
				if !siblingRels[i].cut {
					whole = append(whole, fe.rel)
				} else if err := cut.add(wctx, st, []string{fe.rel}); err != nil {
					return rollback(err)
				}
				if err := st.ReplaceFileRelationships(wctx, fe.rel, edgeTypesOf(fe), rels); err != nil {
					return rollback(err)
				}
				linked[fe.rel] = true
			}
			// The package of a Go directory is written before its files, like the
			// sibling edges: a cut run leaves the files' records stale, so the rerun
			// redoes the whole directory and rewrites the package.
			if pr.pkgs[d] && len(files) > 0 {
				fes := make([]fileElements, 0, len(pending)+len(siblings))
				for _, p := range pending {
					fes = append(fes, p.fe)
				}
				fes = append(fes, siblings...)
				if err := writeGoPackage(ctx, st, pr, d, goImports(fes), res); err != nil {
					return rollback(err)
				}
			}
			// Until the lookups are saved below, the directory counts as using
			// everything: a stop in between links it again on the next change.
			if err := putChanged(wctx, st, usesKVNamespace, d, usesAll); err != nil {
				return rollback(err)
			}
			// Listed before the files are written and unlisted after, so a cut run
			// lists too much, never too little.
			var refused, read []string
			for _, p := range pending {
				if !readInPart(p.lang) && p.fe.fallbackErr != nil {
					refused = append(refused, p.rel)
				} else {
					read = append(read, p.rel)
				}
			}
			if err := unparsed.add(wctx, st, refused); err != nil {
				return rollback(err)
			}
			partialChanged := false
			var unkept []store.GoFileUses // the uses no file write has kept
			err := func() error {
				for i, p := range pending {
					if err := ctx.Err(); err != nil {
						return err
					}
					f := p.changedFile
					touched = append(touched, f.rel)
					rels := fileRels[i].rels
					if !fileRels[i].cut {
						whole = append(whole, f.rel)
					} else if err := cut.add(wctx, st, []string{f.rel}); err != nil {
						return err
					}
					write := store.FileWrite{
						Record:   store.FileRecord{Path: f.rel, Size: f.size, MtimeNS: f.mtimeNS, ContentHash: f.hash},
						Elements: p.fe.toStore(), Relationships: rels,
					}
					if uses != nil && f.lang == "go" {
						write.Uses = &store.GoFileUses{
							Path: f.rel, Hash: UsesMark(f.hash, p.fe.fallbackErr == nil),
							Uses: p.fe.uses, Embeds: p.fe.decls.embeds,
						}
					}
					done, err := writer.batch.write(wctx, write, f.size)
					if err != nil {
						return err
					}
					if !done && write.Uses != nil {
						unkept = append(unkept, *write.Uses)
					}
					linked[f.rel] = true
					if rejected := readInPart(f.lang) && p.fe.fallbackErr != nil; rejected != partial[f.rel] {
						partialChanged = true
						if rejected {
							partial[f.rel] = true
						} else {
							delete(partial, f.rel)
						}
					}
					res.Files++
					res.Elements += len(p.fe.elements)
					res.Relationships += len(rels)
					if f.lang == "kotlin" {
						extras := func() error { return indexKotlinExtras(wctx, st, p.fe, p.src, res) }
						if err := writer.batch.then(extras); err != nil {
							return err
						}
					}
				}
				if uses == nil {
					return nil
				}
				// After the file records, so a cut run leaves no mark that agrees.
				return uses.ReplaceGoUses(wctx, unkept)
			}()
			if err != nil {
				return rollback(err)
			}
			// Once the files are stored: what lists them as unread, cut or unsaved.
			if err := writer.batch.then(func() error {
				if err := unparsed.drop(wctx, st, read); err != nil {
					return err
				}
				if err := cut.drop(wctx, st, whole); err != nil {
					return err
				}
				if err := putChanged(wctx, st, usesKVNamespace, d, joinSorted(used)); err != nil {
					return err
				}
				if partialChanged {
					if err := savePartial(wctx, st, partial); err != nil {
						return err
					}
				}
				if reextract && d > cursor {
					cursor = d
					if err := st.KVSet(wctx, rootKVNamespace, reextractKVKey, extractorVersion+"\n"+d); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
			return nil
		}
		// A first index extracted this directory while the one before it was
		// written: a budget spent or a signal that came meanwhile stops the run
		// here, before this one is started.
		if writer.behind && i > 0 {
			if err := writer.wait(&res); err != nil {
				return dirStart, err
			}
			if err := stopped(ctx, spent); err != nil {
				return res, err
			}
		}
		if err := writer.run(&res, size, write); err != nil {
			return dirStart, err
		}
	}
	// The passes below read and write what the directories stored.
	if err := writer.finish(wctx, &res); err != nil {
		return res, err
	}
	if relinkAll {
		if err := relinkScripts(ctx, st, cx.ts, cands, linked, rd, spent); err != nil {
			return res, err
		}
	}
	// Two sweeps, once per run that changed anything, instead of cascading
	// inside DeleteByFile (which owns only a file's OUTGOING edges):
	//   - edges: an edge INTO a deleted file, and an edge to a target no
	//     extractor made an element for, outlive the run that stopped them being
	//     valid, so the stored counts would drift from a fresh index;
	//   - vectors: keyed by qualified name and not owned by DeleteByFile, so every
	//     deleted file or removed symbol left a vector behind (RS-05). A
	//     per-file cascade would also discard the vectors of a changed file's
	//     UNCHANGED symbols and force them to re-embed.
	if resumed || res.DeletedFiles > 0 || res.Files > 0 || res.Failed > 0 {
		var serr error
		if scope != nil {
			_, serr = scope.sweeper.DeleteOrphanRelationshipsAmong(ctx, slices.Sorted(maps.Keys(scope.names)), graphEdgeTypes...)
		} else {
			_, serr = st.DeleteOrphanRelationships(ctx, graphEdgeTypes...)
		}
		if serr != nil {
			return res, fmt.Errorf("index: reclaim orphan relationships: %w", serr)
		}
		if _, err := st.DeleteOrphanVectors(ctx); err != nil {
			return res, fmt.Errorf("index: reclaim orphan vectors: %w", err)
		}
	}
	if reextract {
		if err := st.KVSet(ctx, rootKVNamespace, extractorKVKey, extractorVersion); err != nil {
			return res, err
		}
		if err := st.KVSet(ctx, rootKVNamespace, reextractKVKey, ""); err != nil {
			return res, err
		}
	}
	// Record the commit this store now mirrors, so a reader can tell whether
	// the TREE moved since the index ran (store.HeadSync). The freshness
	// label cannot: it compares two counters inside the same database.
	//
	// The recorded id is the commit whose blobs this run READ — not HEAD read
	// again afterwards — so the record and the content describe one tree. A
	// filesystem-scanned store records the empty id: it was not built from a
	// git tree, and claiming one would be a lie the reconcile would act on.
	// Candidates, go.mod, tsconfig.json: every file the run asked for and the
	// repository does not hold is a failed one, and the store then mirrors no
	// commit whole.
	if rd != nil {
		unheld := 0
		for _, b := range blobs {
			if rd.Missed(b.OID) {
				unheld++
			}
		}
		res.Failed += unheld - res.NotPresent
		res.NotPresent = unheld
		if unheld > 0 {
			headCommit = ""
		}
	}
	if err := store.SetHead(ctx, st, headCommit); err != nil {
		return res, err
	}
	// A directory that lost every file answers no lookup and holds no record.
	for d := range lost {
		if len(dirCands[d]) > 0 {
			continue
		}
		for _, ns := range []string{surfaceKVNamespace, declKVNamespace, usesKVNamespace} {
			if err := putChanged(ctx, st, ns, d, ""); err != nil {
				return res, err
			}
		}
	}
	if err := putChanged(ctx, st, rootKVNamespace, relinkKVKey, ""); err != nil {
		return res, err
	}
	if len(goGone) > 0 {
		if err := st.KVSet(ctx, rootKVNamespace, goneGoKVKey, ""); err != nil {
			return res, err
		}
	}
	if err := saveScriptState(ctx, st, cx.ts, missing, relinkAll); err != nil {
		return res, err
	}
	// A run that could not read every file is not a finished one.
	if marked || res.NotPresent > 0 {
		if err := store.SetIndexIncomplete(ctx, st, res.NotPresent > 0); err != nil {
			return res, err
		}
	}
	if reclaimer != nil {
		if err := reclaimer.ReclaimDeferred(ctx); err != nil {
			return res, err
		}
	}
	return res, nil
}

// deferredReclaimer is a store with a clean-up left over from an upgrade.
type deferredReclaimer interface {
	ReclaimDeferred(ctx context.Context) error
}

// stopped is why a run stops between two directories: ErrBudget once the budget
// is spent, or nil. A signal also closes spent (the command derives the budget
// from its signal context): that must still report the cancel.
func stopped(ctx context.Context, spent <-chan struct{}) error {
	select {
	case <-spent:
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrBudget
	default:
		return nil
	}
}

// skipFile logs a file that could not be indexed, counts it, and removes its
// rows and record: nothing stale stays, and the next run tries it again.
func skipFile(ctx context.Context, st store.IndexWriter, rel string, reason error, res *Result) error {
	log.Printf("index: warning: %s skipped: %v", rel, reason)
	res.Failed++
	_, err := DeleteFiles(ctx, st, []string{rel})
	return err
}

// extractSiblings extracts the candidates of one directory that this run does
// not change, so their elements take part in name resolution. Specialist-claimed
// files are indexed by their own extractor and are left out. A script file is
// linked as it is read.
func extractSiblings(ctx context.Context, cands []candidate, changed map[string]bool, rd *gitobj.Reader, ts *tsProject) ([]fileElements, error) {
	var out []fileElements
	for _, c := range cands {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if changed[c.rel] || SpecialistClaim(c.rel) {
			continue
		}
		src, err := c.content(rd)
		if err != nil {
			if c.oid == "" {
				continue // unreadable: skipped, as when it changed
			}
			return nil, err
		}
		fe, err := extractFileAs(ctx, c.rel, src, c.lang)
		if err != nil {
			return nil, err
		}
		if fe.failErr != nil {
			continue
		}
		ts.link(&fe)
		out = append(out, fe)
	}
	return out, nil
}

// activeLangTags lists registry-active language ids for LSP enrichment; nil
// (legacy static path) lets the enrich pass consider every language present.
func activeLangTags(reg *langs.Registry) []string {
	if reg == nil {
		return nil
	}
	active := reg.Active()
	out := make([]string, 0, len(active))
	for _, l := range active {
		out = append(out, string(l))
	}
	return out
}

// dirOf returns the package directory of a repo-relative path ("." when the
// file sits at the root).
func dirOf(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return "."
}

// sha256Hex is the content hash a walk candidate is stored and compared under.
func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// resolvedFile is the edges of one file, resolved, and whether a cap cut them.
type resolvedFile struct {
	rels []store.Relationship
	cut  bool
}

// releaseSeeds drops the names fe asked for once its edges are resolved, so a
// directory waiting to be written holds no more than what is written.
func (fe *fileElements) releaseSeeds() {
	for i := range fe.elements {
		fe.elements[i].seeds = nil
	}
	fe.qualified = nil
}
