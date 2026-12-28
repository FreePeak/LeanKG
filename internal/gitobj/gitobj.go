// Package gitobj reads a repository's HEAD commit through git's object
// database instead of the working tree: the committed file list (ListHEAD) and
// committed blob contents (Reader). It shells out to the git binary with
// GIT_OPTIONAL_LOCKS=0, so it is read-only and never takes index.lock.
package gitobj

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrNoHEAD is returned when the repository has no commit yet (unborn HEAD).
var ErrNoHEAD = errors.New("gitobj: repository has no commit at HEAD")

// Blob is one regular file in the HEAD tree.
type Blob struct {
	Path string // slash-separated, relative to the repository root
	OID  string // git object id, hex
	Size int64  // blob size in bytes, -1 for a blob a partial clone does not hold
}

// IsRepoRoot reports whether dir is the top-level directory of a git work tree.
// A subdirectory of a repository, or a non-git directory, is false.
func IsRepoRoot(ctx context.Context, dir string) bool {
	top, ok := TopLevel(ctx, dir)
	if !ok {
		return false
	}
	// Resolve symlinks on both sides, so /var and /private/var compare equal.
	// Abs first: --show-toplevel is absolute, and a relative dir (".") would
	// otherwise never compare equal to it.
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	want, errDir := filepath.EvalSymlinks(abs)
	got, errTop := filepath.EvalSymlinks(top)
	return errDir == nil && errTop == nil && want == got
}

// TopLevel is the top directory of the git work tree holding dir, false when
// there is none.
func TopLevel(ctx context.Context, dir string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, _, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	return strings.TrimSuffix(string(out), "\n"), true
}

// ListHEAD lists the regular-file blobs (modes 100644 and 100755) of HEAD's full
// tree. Symlinks and gitlinks (submodules) are excluded. An unborn HEAD returns
// ErrNoHEAD.
func ListHEAD(ctx context.Context, root string) ([]Blob, error) {
	return listTree(ctx, root, "HEAD")
}

// listTree lists the regular-file blobs of the tree at rev. Pinning the
// listing to a COMMIT (not to the moving HEAD) is what lets a caller record
// "this store was built from commit X" and list X's tree: HEAD can move
// between the two calls, and the two answers would then describe different
// trees.
func listTree(ctx context.Context, root, rev string) ([]Blob, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	out, stderr, err := runGit(ctx, root, "ls-tree", "-r", "-l", "-z", "--full-tree", rev)
	if err != nil {
		if rev == "HEAD" && headUnborn(ctx, root) {
			return nil, ErrNoHEAD
		}
		return nil, gitErr("git ls-tree "+rev+" failed", stderr, err)
	}
	return parseLsTree(string(out))
}

// HeadBlobs returns HEAD's blobs when root is a repository's top-level directory
// with a commit. ok is false for anything else (a subdirectory, a directory
// without its own .git, or an unborn HEAD): the caller reads the disk then.
func HeadBlobs(ctx context.Context, root string) (blobs []Blob, ok bool, err error) {
	if !IsRepoRoot(ctx, root) {
		return nil, false, nil
	}
	blobs, err = ListHEAD(ctx, root)
	if errors.Is(err, ErrNoHEAD) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return blobs, true, nil
}

// HeadCommit returns the commit id HEAD points at, when the repository at
// root has one. ok is false when there is no commit to name: a directory
// that is not a repository, or a repository with an unborn HEAD.
//
// The id is read from the repository files when readHeadRef resolves it with
// certainty, with no subprocess. Otherwise HeadCommit runs one git rev-parse.
func HeadCommit(ctx context.Context, root string) (string, bool, error) {
	if id, ok := readHeadRef(root); ok {
		return id, true, nil
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, stderr, err := runGit(ctx, root, "rev-parse", "--verify", "HEAD")
	if err != nil {
		var ee *exec.ExitError
		// Exit 1: HEAD names no commit (unborn). Exit 128: not a
		// repository. Neither is a head, and neither is an error worth
		// reporting — the caller answers "unknown" either way.
		if errors.As(err, &ee) && (ee.ExitCode() == 1 || ee.ExitCode() == 128) {
			return "", false, nil
		}
		return "", false, gitErr("git rev-parse HEAD failed", stderr, err)
	}
	return strings.TrimSpace(string(out)), true, nil
}

// ResolveCommit returns the full commit id that rev names. ok is false when rev
// names no commit (an unknown ref, or an unborn HEAD). A git failure, such as a
// directory that is not a repository, is an error.
func ResolveCommit(ctx context.Context, root, rev string) (string, bool, error) {
	if err := checkRef(rev); err != nil {
		return "", false, err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, stderr, err := runGit(ctx, root, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, gitErr("git rev-parse "+rev+" failed", stderr, err)
	}
	return strings.TrimSpace(string(out)), true, nil
}

// readHeadRef resolves HEAD from the repository files, so the common answer
// costs a few small reads instead of a git subprocess. It covers a branch (a
// loose ref or packed-refs, in a linked worktree too, where the branch lives in
// the common dir) and a detached HEAD. ok is false for anything it does not
// resolve with certainty: an unborn branch, reftable storage, a symbolic ref
// outside refs/heads, a root without its own .git (a subdirectory of a
// repository, or a directory that is not one), or GIT_NAMESPACE being set. The
// caller then asks git, which decides.
func readHeadRef(root string) (string, bool) {
	if _, set := os.LookupEnv("GIT_NAMESPACE"); set {
		return "", false
	}
	gitDir := filepath.Join(root, ".git")
	if info, err := os.Stat(gitDir); err == nil && !info.IsDir() {
		target, ok := PointerTarget(root, gitDir)
		if !ok {
			return "", false
		}
		gitDir = target
	}
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(head))
	if isObjectID(line) {
		return line, true
	}
	ref, ok := strings.CutPrefix(line, "ref: ")
	if !ok || !strings.HasPrefix(ref, "refs/heads/") {
		return "", false
	}
	common := gitDir
	if target, ok := CommonDir(gitDir); ok {
		common = target
	}
	if b, err := os.ReadFile(filepath.Join(common, ref)); err == nil {
		id := strings.TrimSpace(string(b))
		return id, isObjectID(id)
	}
	return packedRef(filepath.Join(common, "packed-refs"), ref)
}

// PointerTarget reads a ".git" file ("gitdir: <path>", git's exact form, which
// a linked worktree carries) and returns the directory it names. A relative path
// is taken from worktree. ok is false when the file is unreadable or not a pointer.
func PointerTarget(worktree, gitFile string) (string, bool) {
	b, err := os.ReadFile(gitFile)
	if err != nil {
		return "", false
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "", false
	}
	return resolve(worktree, strings.TrimSpace(target)), true
}

// CommonDir returns the shared git directory that gitDir's "commondir" file
// names. ok is false when there is no such file, as in a main repository's
// git dir.
func CommonDir(gitDir string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return "", false
	}
	return resolve(gitDir, strings.TrimSpace(string(b))), true
}

// resolve joins p onto base unless p is already absolute.
func resolve(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

// packedRef looks up ref in a packed-refs file ("<id> SP <ref>" lines; "#" and
// "^" lines are comments and peeled tags).
func packedRef(file, ref string) (string, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		id, name, found := strings.Cut(line, " ")
		if found && name == ref && isObjectID(id) {
			return id, true
		}
	}
	return "", false
}

// isObjectID reports whether s is a full SHA-1 or SHA-256 object id in lower
// hex, the form `git rev-parse` prints.
func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// HeadSnapshot returns the commit id HEAD points at together with THAT
// commit's blobs.
//
// The pairing matters: a caller that records "this store was built from
// commit X" must index X's tree, and HEAD can move between the two reads.
// Pinning the listing to the commit makes the recorded fact and the indexed
// content describe the same tree.
//
// ok is false for anything HeadBlobs would also refuse (a subdirectory, a
// non-git directory, an unborn HEAD): the caller reads the disk then.
func HeadSnapshot(ctx context.Context, root string) (commit string, blobs []Blob, ok bool, err error) {
	if !IsRepoRoot(ctx, root) {
		return "", nil, false, nil
	}
	commit, ok, err = HeadCommit(ctx, root)
	if err != nil || !ok {
		return "", nil, false, err
	}
	blobs, err = listTree(ctx, root, commit)
	if err != nil {
		return "", nil, false, err
	}
	return commit, blobs, true, nil
}

// HeadPaths returns every path HEAD's tree contains, recursively, in ANY
// mode — regular files, symlinks and submodule gitlinks alike.
//
// ListHEAD answers a different question (which regular blobs a reader may
// extract from), so it drops symlinks and gitlinks. A reconcile needs the
// WIDER set: a path HEAD still contains must never be deleted, whatever it
// became. ok is false for a non-repository, a subdirectory or an unborn HEAD.
func HeadPaths(ctx context.Context, root string) ([]string, bool, error) {
	if !IsRepoRoot(ctx, root) || headUnborn(ctx, root) {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	out, stderr, err := runGit(ctx, root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
	if err != nil {
		return nil, false, gitErr("git ls-tree HEAD failed", stderr, err)
	}
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, true, nil
}

// CommittedGitDir returns the absolute git directory of the repository whose
// top-level directory is root, when that repository has a commit. A linked
// worktree yields its own gitdir, where its HEAD and logs/HEAD live. ok is false
// for anything HeadBlobs would also refuse.
func CommittedGitDir(ctx context.Context, root string) (dir string, ok bool, err error) {
	if !IsRepoRoot(ctx, root) || headUnborn(ctx, root) {
		return "", false, nil
	}
	out, stderr, err := runGit(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", false, gitErr("git rev-parse --absolute-git-dir failed", stderr, err)
	}
	return strings.TrimSpace(string(out)), true, nil
}

// headUnborn reports whether HEAD names no object yet. Only the failure path
// asks: `rev-parse --verify --quiet` exits 1 for a missing ref and 128 when dir
// is not a repository, so exit 1 alone means unborn. Locale does not matter.
func headUnborn(ctx context.Context, root string) bool {
	_, _, err := runGit(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == 1
}

// parseLsTree reads `git ls-tree -r -l -z` output: one NUL-terminated record per
// entry, "<mode> SP <type> SP <oid> SP <size> TAB <path>". The metadata has no
// tabs and the size is space-padded, so the record splits on the first TAB and
// on runs of spaces. Only regular files (100644, 100755) are kept.
func parseLsTree(out string) ([]Blob, error) {
	var blobs []Blob
	for rec := range strings.SplitSeq(out, "\x00") {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 {
			return nil, fmt.Errorf("gitobj: malformed ls-tree record %q", rec)
		}
		if mode := fields[0]; mode != "100644" && mode != "100755" {
			continue
		}
		size := int64(-1)
		if fields[3] != "BAD" { // git's word for an object it does not hold
			var err error
			if size, err = strconv.ParseInt(fields[3], 10, 64); err != nil {
				return nil, fmt.Errorf("gitobj: ls-tree size for %q: %w", path, err)
			}
		}
		blobs = append(blobs, Blob{Path: path, OID: fields[2], Size: size})
	}
	return blobs, nil
}

// probeTimeout bounds the cheap rev-parse probe, so the hook path cannot hang
// on a network filesystem. listTimeout bounds the full-tree ls-tree walk.
const (
	probeTimeout = 30 * time.Second
	listTimeout  = 10 * time.Minute
)

// checkRef refuses a ref that git would read as an option. No valid ref starts
// with a dash, and base "--output=<path>" would make `git diff` write its patch
// to <path> and exit 0.
func checkRef(ref string) error {
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("gitobj: ref %q starts with a dash and would be read as a git option", ref)
	}
	return nil
}

// runGit runs git -C dir args, read-only and fetching nothing. It returns stdout
// and stderr separately; the caller applies any deadline through ctx.
func runGit(ctx context.Context, dir string, args ...string) ([]byte, string, error) {
	return runGitEnv(ctx, localEnv(), dir, args)
}

// runGitFetching is runGit for a command that needs file contents (diff,
// log --numstat): a partial clone fetches the ones it does not hold.
func runGitFetching(ctx context.Context, dir string, args ...string) ([]byte, string, error) {
	return runGitEnv(ctx, gitEnv(), dir, args)
}

func runGitEnv(ctx context.Context, env []string, dir string, args []string) ([]byte, string, error) {
	cmd := gitCommand(ctx, env, dir, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	err := cmd.Run()
	return out.Bytes(), errBuf.String(), err
}

// gitCommand starts no fsmonitor program: the repository's config names it.
func gitCommand(ctx context.Context, env []string, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-C", dir}, args...)...)
	cmd.Env = env
	return cmd
}

// gitErr renders a git failure with git's stderr, or the exec error when git
// printed nothing (the same shape as internal/sources).
func gitErr(what, stderr string, err error) error {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		return fmt.Errorf("gitobj: %s: %w", what, err)
	}
	return fmt.Errorf("gitobj: %s: %s", what, msg)
}

// MaxBlobBytes is the largest file that is indexed, and so read.
const MaxBlobBytes = 8 << 20

// ErrTooLarge is the error of Read for a blob over MaxBlobBytes.
var ErrTooLarge = errors.New("too large")

// ErrMissing is the error of Read for an object the repository does not hold.
// The reader stays usable.
var ErrMissing = errors.New("missing")

// IsBlob reports whether content is the blob oid names, by the hash of the
// repository's format: SHA-256 for 64 digits, else SHA-1.
func IsBlob(oid string, content []byte) bool {
	h := sha1.New()
	if len(oid) == hex.EncodedLen(sha256.Size) {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", len(content))
	_, _ = h.Write(content)
	return hex.EncodeToString(h.Sum(nil)) == oid
}

// Reader streams blob contents through one long-lived `git cat-file --batch`
// process. It is not safe for concurrent use.
type Reader struct {
	ctxErr func() error // ctx.Err of the NewReader ctx; ctx itself is not stored
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    *bufio.Reader
}

// NewReader starts `git cat-file --batch` in root. The process lives until
// Close is called or ctx is cancelled.
func NewReader(ctx context.Context, root string) (*Reader, error) {
	return newReader(ctx, root, gitEnv())
}

// NewLocalReader is NewReader for the objects the repository already holds: no
// object is fetched, so a partial clone answers "missing" and no protocol is
// allowed.
func NewLocalReader(ctx context.Context, root string) (*Reader, error) {
	return newReader(ctx, root, localEnv())
}

func newReader(ctx context.Context, root string, env []string) (*Reader, error) {
	cmd := gitCommand(ctx, env, root, "cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("gitobj: cat-file stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("gitobj: cat-file stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("gitobj: start cat-file: %w", err)
	}
	return &Reader{ctxErr: ctx.Err, cmd: cmd, stdin: stdin, out: bufio.NewReader(stdout)}, nil
}

// pipeErr reports a failed read or write on the cat-file pipes. A cancelled
// ctx kills cat-file, so the broken pipe that follows is the cancel itself.
func (r *Reader) pipeErr(what string, err error) error {
	if cerr := r.ctxErr(); cerr != nil {
		return fmt.Errorf("gitobj: %s: %w", what, cerr)
	}
	return fmt.Errorf("gitobj: %s: %w", what, err)
}

// Read returns the full contents of the object oid. A missing or ambiguous
// object is an error. A protocol error leaves the stream unusable; Close it.
func (r *Reader) Read(oid string) ([]byte, error) {
	if oid == "" || strings.ContainsAny(oid, " \t\r\n") {
		return nil, fmt.Errorf("gitobj: invalid object id %q", oid)
	}
	if _, err := io.WriteString(r.stdin, oid+"\n"); err != nil {
		return nil, r.pipeErr("request "+oid, err)
	}
	header, err := r.out.ReadString('\n')
	if err != nil {
		return nil, r.pipeErr("header for "+oid, err)
	}
	fields := strings.Fields(header)
	if len(fields) == 2 && (fields[1] == "missing" || fields[1] == "ambiguous") {
		if fields[1] == "missing" {
			return nil, fmt.Errorf("gitobj: object %s is %w", oid, ErrMissing)
		}
		return nil, fmt.Errorf("gitobj: object %s is %s", oid, fields[1])
	}
	if len(fields) != 3 {
		return nil, fmt.Errorf("gitobj: malformed cat-file header %q", header)
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return nil, fmt.Errorf("gitobj: cat-file size in header %q", header)
	}
	if size > MaxBlobBytes {
		if _, err := io.CopyN(io.Discard, r.out, size+1); err != nil {
			return nil, r.pipeErr("contents of "+oid, err)
		}
		return nil, fmt.Errorf("gitobj: object %s of %d bytes is %w", oid, size, ErrTooLarge)
	}
	body := make([]byte, size+1) // the contents, then the LF cat-file appends
	if _, err := io.ReadFull(r.out, body); err != nil {
		return nil, r.pipeErr("contents of "+oid, err)
	}
	if body[size] != '\n' {
		return nil, fmt.Errorf("gitobj: contents of %s not LF-terminated", oid)
	}
	return body[:size], nil
}

// Kill ends the process at once, so a blocked Read returns. Close it after.
func (r *Reader) Kill() { _ = r.cmd.Process.Kill() }

// Close stops the cat-file process by closing its stdin, then returns its exit
// error, if any.
func (r *Reader) Close() error {
	_ = r.stdin.Close()
	if err := r.cmd.Wait(); err != nil {
		return fmt.Errorf("gitobj: cat-file --batch: %w", err)
	}
	return nil
}
