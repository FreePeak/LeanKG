package mcp

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// renderContract renders docs/mcp-tool-contract.md from the LIVE tool registry
// (the same ListTools the client sees), so the document cannot drift from the
// surface it claims to describe.
//
// It replaces the Rust-era generator: that one read src/mcp/tools.rs, a file
// the Go rewrite deleted, and its output still advertised the 76-tool Rust
// registry (mcp_index, get_dependencies, ...) long after the engine served
// import/query/status. A doc generated from a file that no longer exists can
// only get staler.
func renderContract(t *testing.T) string {
	t.Helper()
	session := newTestServer(t)
	res, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var b strings.Builder
	b.WriteString("<!-- GENERATED-BY: go test ./internal/mcp -run TestToolContractDoc -->\n")
	b.WriteString("<!-- DO NOT EDIT BY HAND -->\n\n")
	b.WriteString("# MCP Tool Contract\n\n")
	fmt.Fprintf(&b, "Generated from the live tool registry (`leankgmcp.New(...).registerTools`, via `ListTools`). **%d tools.**\n", len(res.Tools))
	b.WriteString("To change the surface: edit the registry, run `go test ./internal/mcp -run TestToolContractDoc`, commit both.\n\n")
	b.WriteString("## Stability tiers\n\n")
	b.WriteString("- **stable** — input schema and output shape are contractual; breaking changes follow the deprecation policy below.\n")
	b.WriteString("- **beta** — may change or be removed in any minor release; feedback welcome.\n")
	b.WriteString("- New tools enter as **beta** and are promoted after one minor release without schema change.\n\n")
	b.WriteString("## Deprecation policy\n\n")
	b.WriteString("- Tool removal requires **2 minor releases** of deprecation notices (doc + tool description marked deprecated).\n")
	b.WriteString("- A breaking input-schema change to a stable tool requires a **minor version bump treated as major-equivalent**, plus a release notice.\n")
	b.WriteString("- Additive optional properties do not break the contract.\n\n")
	b.WriteString("## Deprecation history\n\n")
	b.WriteString("_None. The Go registry's tool count shrank from 76 Rust tools to 3, which is a rewrite, not a deprecation; authenticate is the one tool added since (3 to 4)._\n\n")
	b.WriteString("## Input and output (`contract: 1`)\n\n")
	b.WriteString("`status` and the `query` schema (`x-contract`) state the version.\n\n")
	b.WriteString("- `query` takes the top-level keys `action`, `query`, `limit`, `format`, `args` and `project`; any other is refused and the error names the right place (`depth` is `args.depth`). `args.limit` is an alias of `limit`, `args.cmd` of `args.command`.\n")
	b.WriteString("- Over MCP, search, callers, callees, implementers, impact and context answer one line per result, and path one line per call; `format: \"json\"` gives the full structure. REST, RPC and web answer JSON unless asked for `format: \"compact\"`, which is `{\"text\": ...}`.\n")
	b.WriteString("- An `impact` row that starts with `:line` is in the file of the row before it; no relation means `calls`, no `dN` means depth 1. Other rows are whole.\n")
	b.WriteString("- State line: `complete`, `cut`, `possible=N` or `not verified`; `index fresh`, `behind`, `dirty` or `unchecked, <why>` (`git status failed`, `git status took over 1 s`; never with `complete`). A search says nothing when it is whole and fresh. `possible=N near` with `X also in up to M other files, not read` means only the script files nearest the symbol were read ([how they are chosen](cli-reference.md#common-names-in-typescript-and-javascript)); `args.mode` `full` reads all.\n")
	b.WriteString("- `entrypoints` answers one line per registered handler, compact over MCP ([entry points](cli-reference.md#entry-points)); its state line says `complete for known forms` at most.\n")
	b.WriteString("- A search of several words leaves weak matches out and says `N weaker hits left out`; no option returns them (a one-word search keeps every match). The compact form of a search of 8 words or more with no `limit` is the exception: it lists up to 30 rows, weak matches too.\n")
	b.WriteString("- A callers line is a call site. A callees line is where the callee is declared, and `@60,72` are the lines of the asked symbol that call it (JSON `sites`). A symbol that calls itself is no caller of itself: `also calls itself at line N`, in JSON `self_calls`.\n")
	b.WriteString("- An unknown name is an answer, not an error: `not found`, up to 3 suggestions (JSON `did_you_mean`).\n")
	b.WriteString("- Errors carry a code, the cause and a fix for that cause.\n\n")
	b.WriteString("## Uncommitted changes (`worktree`)\n\n")
	b.WriteString("A git-backed project is indexed from HEAD, so uncommitted work is not in the graph; `head_sync` still reads `match`. When indexable files differ from HEAD (modified, staged, deleted, or untracked and not ignored), `status` and every `query` answer that carries `freshness` add:\n\n")
	b.WriteString("`\"worktree\": {\"dirty\": true, \"files\": 2, \"sample\": [\"a.go\", \"b.go\"], \"guidance\": \"...\"}`\n\n")
	b.WriteString("- `files` is the total; `sample` holds up to 5 repo-relative paths.\n")
	b.WriteString("- A search hit (`hits[].file_path`) in a changed file has `file_changed: true`: its line numbers may be wrong. Graph verb answers carry the block only.\n")
	b.WriteString("- `freshness` reads `possibly_stale` instead of `fresh` on `status` whenever the field is present, and on a `query` answer only when the answer names a changed file (a path, qualified name or site). An edit to any other file leaves the answer `fresh`, even if a new result would come from it.\n")
	b.WriteString("- The index's file rules apply, so ignored files, build output directories and other unindexed files do not count.\n")
	b.WriteString("- The field is absent on a clean tree and on a non-git project. When git is missing, fails or takes over 1 s the tree is not known: an answer that would read `fresh` reads `possibly_stale` and adds `\"index_unchecked\": \"git status failed\"` (or `\"git status took over 1 s\"`); its state line says `not verified; index unchecked, <why>`. `behind` and `dirty` outrank it. One `git status` answers for 3 s per project, without taking the index lock; after a failed or timed-out run the next one waits 60 s.\n\n")
	b.WriteString("## The `project` property\n\n")
	b.WriteString("Optional on a server that serves ONE project: a single-project server, a stdio session, or a `?project=` handler.\n")
	b.WriteString("REQUIRED on a multi-project server (`LEANKG_PROJECT_DIRS`): that server serves several repositories and refuses a call that does not name one.\n")
	b.WriteString("The refusal is the point — an omitted project used to be answered from the server's own cwd, so a question about another repository got a confident answer built from the WRONG graph.\n")
	b.WriteString("Name it with the absolute path of the repository you are working in (a path inside a registered project resolves to that project) or the project's name.\n\n")
	b.WriteString("## Tools\n\n")
	b.WriteString("| Tool | Description | Input properties |\n|---|---|---|\n")
	for _, tool := range res.Tools {
		props := tool.InputSchema
		var names []string
		if props != nil {
			if raw, ok := props.(map[string]any); ok {
				if p, ok := raw["properties"].(map[string]any); ok {
					for k := range p {
						names = append(names, k)
					}
				}
			}
		}
		desc := strings.ReplaceAll(tool.Description, "\n", " ")
		desc = strings.Join(strings.Fields(desc), " ")
		if len(desc) > 2000 {
			desc = desc[:1997] + "..."
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", tool.Name, desc, strings.Join(sortedStrings(names), ", "))
	}
	return b.String()
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// TestToolContractDoc is the drift guard. It fails when
// docs/mcp-tool-contract.md is not exactly what the live registry renders, so
// a tool added to the registry without the doc following it breaks the build
// instead of quietly lying. Re-render with the same test and commit both:
//
//	LEANKG_UPDATE_CONTRACT_DOC=1 go test ./internal/mcp -run TestToolContractDoc
func TestToolContractDoc(t *testing.T) {
	want := renderContract(t)
	const path = "../../docs/mcp-tool-contract.md"
	if os.Getenv("LEANKG_UPDATE_CONTRACT_DOC") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		t.Logf("%s re-rendered", path)
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s is stale (%d bytes on disk, %d bytes live).\n"+
			"First divergence:\n%s\n"+
			"Re-render with LEANKG_UPDATE_CONTRACT_DOC=1 go test ./internal/mcp -run TestToolContractDoc and commit both.",
			path, len(got), len(want), firstDiff(string(got), want))
	}
}

// firstDiff reports the first differing line pair, which is the useful part of
// a 200-line document that no longer matches.
func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			return fmt.Sprintf("line %d:\n  doc:  %q\n  live: %q", i+1, gl, wl)
		}
	}
	return "(no line difference — trailing content)"
}
