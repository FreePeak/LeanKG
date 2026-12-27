package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// searchFixture is a committed and indexed repository: Spread is called from
// three files, Lonely from one, Missed from one file and through an untyped
// receiver, and two functions are named Twin.
func searchFixture(t *testing.T) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":    "module ex\n",
		"a/a.go":    "package a\n\ntype Engine struct{}\n\nfunc Spread() {}\n\nfunc Lonely() {}\n\nfunc (e *Engine) Missed() {}\n\nfunc Twin() {}\n\nfunc one() { Spread(); Lonely() }\n",
		"a/b.go":    "package a\n\nfunc two() { Spread() }\n",
		"a/c.go":    "package a\n\nfunc three() { Spread(); Spread() }\n\nfunc typed(e *Engine) { e.Missed() }\n\nfunc untyped(m []*Engine) {\n\tfor _, v := range wrap(m) {\n\t\tv.Missed()\n\t}\n}\n",
		"b/twin.go": "package b\n\nfunc Twin() {}\n",
	} {
		gittest.WriteFile(t, dir, name, src)
	}
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-qm", "init")
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	return dir
}

func searchPayload(t *testing.T, dir, session string, extra map[string]any) []byte {
	t.Helper()
	in := map[string]any{"cwd": dir, "session_id": session, "tool_name": "Grep", "tool_input": map[string]any{"pattern": "Spread"}}
	for k, v := range extra {
		in[k] = v
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// hookOutput runs the hook in process with a deadline no test machine misses.
func hookOutput(t *testing.T, raw []byte) string {
	t.Helper()
	var out bytes.Buffer
	runSearchHook(context.Background(), bytes.NewReader(raw), &out, time.Now().Add(time.Minute))
	return out.String()
}

func grepFor(pattern string) map[string]any {
	return map[string]any{"tool_input": map[string]any{"pattern": pattern}}
}

func TestSearchHookAnswersOncePerSessionAndAgent(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := searchFixture(t)

	got := hookOutput(t, searchPayload(t, dir, "s1", nil))
	want := "leankg: function Spread at a/a.go:5; 3 call sites in 3 files, 0 unresolved. Transitive impact: leankg query Spread --action impact --compress\n"
	if got != want {
		t.Fatalf("plain shape:\n got %q\nwant %q", got, want)
	}
	if again := hookOutput(t, searchPayload(t, dir, "s1", nil)); again != "" {
		t.Fatalf("second call of one session = %q", again)
	}
	if other := hookOutput(t, searchPayload(t, dir, "s1", map[string]any{"agent_id": "sub"})); other != want {
		t.Fatalf("subagent = %q", other)
	}

	// The Claude Code PostToolUse shape answers in Claude Code's output shape.
	got = hookOutput(t, searchPayload(t, dir, "s2", map[string]any{
		"hook_event_name": "PostToolUse",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": "rg -n 'Spread\\(' a"},
		"tool_response":   map[string]any{"stdout": "x", "stderr": "", "interrupted": false},
	}))
	var out struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatalf("claude shape %q: %v", got, err)
	}
	if out.HookSpecificOutput.HookEventName != "PostToolUse" || out.HookSpecificOutput.AdditionalContext+"\n" != want {
		t.Fatalf("claude shape = %q", got)
	}

	// State holds hashes only, outside the repository.
	state := filepath.Join(os.Getenv("LEANKG_HOME"), searchHookStateDir)
	err := filepath.Walk(state, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if info.Size() != 0 || strings.Contains(path, "Spread") || strings.Contains(path, "s1") {
			t.Errorf("state file %s holds %d bytes", path, info.Size())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSearchHookGates(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := searchFixture(t)

	// One file, nothing unresolved: the search already showed everything.
	if got := hookOutput(t, searchPayload(t, dir, "g1", grepFor("Lonely"))); got != "" {
		t.Fatalf("one file = %q", got)
	}
	for name, response := range map[string]any{
		"grep limit": map[string]any{"mode": "content", "numFiles": 1, "appliedLimit": 250},
		"plain":      map[string]any{"truncated": true},
		"bash spill": map[string]any{"stdout": "x", "persistedOutputPath": "/x"},
	} {
		extra := grepFor("Lonely")
		extra["tool_response"] = response
		if got := hookOutput(t, searchPayload(t, dir, "cut-"+name, extra)); !strings.Contains(got, "1 call site in 1 file") {
			t.Fatalf("%s cut = %q", name, got)
		}
	}
	// Core cannot check a type's unresolved sites, and the line says so.
	typed := grepFor("Engine")
	typed["tool_response"] = map[string]any{"truncated": true}
	if got := hookOutput(t, searchPayload(t, dir, "type", typed)); !strings.Contains(got, "leankg: type Engine at a/a.go:3;") || !strings.Contains(got, "unresolved not checked") {
		t.Fatalf("type = %q", got)
	}
	got := hookOutput(t, searchPayload(t, dir, "g2", grepFor("Missed")))
	if !strings.Contains(got, "method Engine.Missed at a/a.go:9; 1 call site in 1 file, 1 unresolved") || strings.Contains(got, "complete") {
		t.Fatalf("unresolved = %q", got)
	}
	for _, pattern := range []string{"Twin", "Nothing", "Spread|Lonely", "func Spread", "Spr.*", "spread"} {
		extra := grepFor(pattern)
		extra["tool_response"] = map[string]any{"truncated": true}
		if got := hookOutput(t, searchPayload(t, dir, "g3", extra)); got != "" {
			t.Fatalf("pattern %q = %q", pattern, got)
		}
	}
	outside := map[string]any{"tool_input": map[string]any{"pattern": "Spread", "path": t.TempDir()}}
	if got := hookOutput(t, searchPayload(t, dir, "g4", outside)); got != "" {
		t.Fatalf("search outside the project = %q", got)
	}
	for _, bad := range []string{"", "not json", "{}", `{"cwd":"` + dir + `"}`} {
		if got := hookOutput(t, []byte(bad)); got != "" {
			t.Fatalf("input %q = %q", bad, got)
		}
	}
	if got := hookOutput(t, searchPayload(t, dir, "", nil)); got != "" {
		t.Fatalf("no session = %q", got)
	}
	t.Setenv(searchHookEnv, "off")
	if got := hookOutput(t, searchPayload(t, dir, "g5", nil)); got != "" {
		t.Fatalf("kill switch = %q", got)
	}
	t.Setenv(searchHookEnv, "")
	var out bytes.Buffer
	runSearchHook(context.Background(), bytes.NewReader(searchPayload(t, dir, "g6", nil)), &out, time.Now())
	if out.Len() != 0 {
		t.Fatalf("past the deadline = %q", out.String())
	}
	// A stdin that never ends must not outlive the deadline.
	r, w := io.Pipe()
	defer w.Close()
	start := time.Now()
	runSearchHook(context.Background(), r, &out, start.Add(50*time.Millisecond))
	if d := time.Since(start); d > 5*time.Second || out.Len() != 0 {
		t.Fatalf("open stdin took %v, out %q", d, out.String())
	}
}

func TestSearchHookSilentWhenStale(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := searchFixture(t)
	ask := func(session string) string { return hookOutput(t, searchPayload(t, dir, session, nil)) }

	gittest.WriteFile(t, dir, "a/unrelated.go", "package a\n\nfunc unrelated() {}\n")
	if ask("u") == "" {
		t.Fatal("an unrelated new file must not silence the hook")
	}
	gittest.WriteFile(t, dir, "a/new.go", "package a\n\nfunc four() { Spread() }\n")
	if got := ask("new"); got != "" {
		t.Fatalf("untracked caller = %q", got)
	}
	if err := os.Remove(filepath.Join(dir, "a/new.go")); err != nil {
		t.Fatal(err)
	}
	gittest.WriteFile(t, dir, "a/b.go", "package a\n\nfunc two() {}\n")
	if got := ask("edited"); got != "" {
		t.Fatalf("edited caller = %q", got)
	}
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-qm", "move head")
	if got := ask("head"); got != "" {
		t.Fatalf("index behind HEAD = %q", got)
	}
}

func TestSearchHookWithoutIndexCreatesNothing(t *testing.T) {
	gittest.SkipWithoutGit(t)
	home := t.TempDir()
	t.Setenv("LEANKG_HOME", home)
	t.Setenv(store.StoreLayoutEnv, "")
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "-q")
	if got := hookOutput(t, searchPayload(t, dir, "s", nil)); got != "" {
		t.Fatalf("no index = %q", got)
	}
	for _, p := range []string{filepath.Join(home, "leankg.db"), filepath.Join(dir, ".leankg")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("the hook created %s", p)
		}
	}
}

func TestHookSearchCommandAlwaysExitsZero(t *testing.T) {
	for _, stdin := range []string{"", "{", `{"cwd":"/nonexistent","session_id":"s","tool_name":"Grep","tool_input":{"pattern":"Spread"}}`} {
		stdout, stderr, code := runCLIStdin(t, stdin, "hook", "search")
		if code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("stdin %q: exit %d stdout %q stderr %q", stdin, code, stdout, stderr)
		}
	}
}

func TestSearchedIdentifier(t *testing.T) {
	for command, want := range map[string]string{
		"rg Spread":                           "Spread",
		"rg -n -t go 'Spread\\(' internal":    "Spread",
		`grep -rn "\bSpread\b" . `:            "Spread",
		"git grep -n -w Spread -- '*.go'":     "Spread",
		"bgrep --cache -e Spread src":         "Spread",
		"grep -r -A 3 --include=*.go Run .":   "Run",
		"rg --type=go -g '!vendor' Spread":    "Spread",
		"rg Spread | head":                    "",
		"rg Spread && ls":                     "",
		"rg 'Spread|Lonely'":                  "",
		"rg -e Spread -e Lonely":              "",
		"rg -v Spread":                        "",
		"rg -f patterns":                      "",
		"rg --unknown-flag Spread":            "",
		"rg $(cat x)":                         "",
		"rg \"$NAME\"":                        "",
		"ls Spread":                           "",
		"git log --grep Spread":               "",
		"for f in *; do grep Spread $f; done": "",
		"rg 'a b'":                            "",
		"rg id":                               "",
	} {
		in := searchHookInput{ToolName: "Bash"}
		in.ToolInput.Command = command
		if got := searchedIdentifier(in); got != want {
			t.Errorf("%q = %q, want %q", command, got, want)
		}
	}
}

func runCLIStdin(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(cliBinary(t), args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
}

// --register-search is the opt-in: one PostToolUse hook beside the memory and
// the user's own hooks, a backup of what it changed, and an exact undo.
func TestInstallRegistersAndRemovesSearchHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	path := filepath.Join(home, ".claude", "settings.json")
	writeSeed(t, path, foreignHookSeed)
	if err := RegisterMemory(home, ClientClaudeCode, testExe); err != nil {
		t.Fatal(err)
	}
	before := readJSON(t, path)
	opts := InstallOptions{RegisterSearch: true, HookOnly: true}
	for range 2 {
		if err := Install(home, ClientClaudeCode, opts); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), " hook search"); n != 1 || !strings.Contains(string(raw), `"Grep|Bash"`) {
		t.Fatalf("%d search hooks in %s", n, raw)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); !os.IsNotExist(err) {
		t.Fatalf("--hook-only wrote the MCP config: %v", err)
	}
	if backups, _ := filepath.Glob(path + ".leankg-bak-*"); len(backups) < 2 {
		t.Fatalf("backups = %v, want one per change", backups)
	}
	if err := Install(home, ClientClaudeCode, InstallOptions{UnregisterSearch: true}); err != nil {
		t.Fatal(err)
	}
	if after := readJSON(t, path); !reflect.DeepEqual(after, before) {
		t.Fatalf("after unregister = %#v\nwant %#v", after, before)
	}
	for name, bad := range map[string]InstallOptions{
		"hook only alone":   {HookOnly: true},
		"both directions":   {RegisterSearch: true, UnregisterSearch: true},
		"unregister + http": {UnregisterSearch: true, HTTP: true},
	} {
		if err := Install(home, ClientClaudeCode, bad); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if err := Install(home, ClientCursor, InstallOptions{RegisterSearch: true, HookOnly: true}); !errors.Is(err, ErrUnsupportedClient) {
		t.Fatalf("cursor: %v", err)
	}
	if _, stderr, code := runCLIWith(t, "", []string{"HOME=" + home}, "install", "--target", "cursor", "--register-search"); code == 0 {
		t.Fatalf("cursor install exit 0: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor")); !os.IsNotExist(err) {
		t.Fatalf("a refused install wrote the client config: %v", err)
	}
}

// The hook's shortcuts around core.Relations must not change what it counts.
func TestSearchHookCountsMatchCallersQuery(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := searchFixture(t)
	out, stderr, code := runCLI(t, "query", "a/a.go::Engine.Missed", "--action", "callers", "--compress", "--project", dir)
	if code != 0 || !strings.Contains(out, "callers of a/a.go::Engine.Missed: 1, 1 possible") {
		t.Fatalf("query exit %d: %s %s", code, out, stderr)
	}
	if got := hookOutput(t, searchPayload(t, dir, "p", grepFor("Missed"))); !strings.Contains(got, "1 call site in 1 file, 1 unresolved") {
		t.Fatalf("hook = %q", got)
	}
}
