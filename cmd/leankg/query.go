package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// cliQueryActions are the envelope actions the CLI can reach through the same
// wiring the MCP transports use. memory/session/ontology stay MCP-only: they
// need the memory subsystem and session roots the CLI does not construct.
var cliQueryActions = map[string]bool{
	"search": true, "exact": true, "fuzzy": true, "semantic": true, "element": true,
	"impact": true, "path": true, "callers": true, "callees": true, "context": true,
	"explain": true, "entrypoints": true, "implementers": true, "languages": true, "lsp": true, "pattern": true, "compress": true,
	"read":            true, // import{action:"read"}: the reader-mode compression path
	"prd":             true, // prdindex traceability rows (no extra subsystems needed)
	"incidents":       true, // orgknowledge reads
	"env_conflicts":   true,
	"service_context": true,
	"portfolio":       true, // #376 fleet read; --cmd summary picks the T0 manifest
	"findings":        true, // review points for the diff --base..--head
}

// cmdQuery is the direct CLI query path (Rust `leankg query` parity): the search
// ladder, plus the impact verb. Results print as JSON.
//
// Two forms:
//
//	leankg query <text> [--kind name|impact] [--depth N]        (local verbs)
//	leankg query <text> --action <a> [action flags]             (envelope passthrough)
//
// --action routes through core.Query/core.Import exactly like the MCP tool
// arguments do, so the CLI can reach path/callers/callees/context/explain/
// pattern/lsp/compress/read without a server. --kind is untouched.
func cmdQuery(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	kind := fs.String("kind", "name", "query type: name (the search ladder) | impact; with --action entrypoints: "+strings.Join(index.EntryKinds, "|"))
	action := fs.String("action", "", "envelope action: "+queryActionList())
	depth := fs.Int("depth", 2, "traversal depth: --kind impact and --action impact (default 2), --action callers (default 1, transitive above)")
	scope := fs.String("scope", "", "action callers|callees|impact and search: all (default) | code | prod; prod leaves tests out")
	compressOut := fs.Bool("compress", false, "compact output, one line per result; a search hit is path:line name | source; with --action callers|callees|impact: path:line symbol relation depth, then a summary line")
	project := fs.String("project", "", "project directory (default cwd, or LEANKG_PROJECT)")
	to := fs.String("to", "", "action path: target qualified name")
	lang := fs.String("lang", "", "action pattern/lsp: language id")
	pattern := fs.String("pattern", "", "action pattern: ast-grep pattern")
	cmd := fs.String("cmd", "", "action compress: command string the output came from")
	command := fs.String("command", "", "action lsp: workspace (default) | document")
	path := fs.String("path", "", "action read: file to compress; action lsp: file to inspect")
	mode := fs.String("mode", "", "action read: reader mode (adaptive, full, map, signatures, diff, aggressive, entropy, lines); callers and impact: full reads every script file that spells the name")
	lines := fs.String("lines", "", "action read: line spec for the lines mode")
	fresh := fs.Bool("fresh", false, "action read: bypass the session cache")
	service := fs.String("service", "", "action incidents/env_conflicts/service_context: service name")
	env := fs.String("env", "", "action incidents/service_context: environment (default production server-side)")
	base := fs.String("base", "", "action findings: git ref the diff starts from (required)")
	head := fs.String("head", "", "action findings: git ref the diff ends at (default HEAD)")
	limit := fs.Int("limit", 0, "result limit (args.limit for --action)")
	fs.Usage = func() { queryUsage(fs) }
	// clap semantics: flags may appear before or after the query text, and a
	// second positional is rejected rather than silently dropped (previously
	// `query --kind impact foo` looked up the literal "--kind").
	positional, err := parseInterspersed("query", fs, args, 1)
	if err != nil {
		return err
	}
	q := ""
	if len(positional) == 1 {
		q = positional[0]
	}
	provided := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { provided[f.Name] = true })

	// A query string is required for the local verbs; the envelope actions may
	// take everything from flags (e.g. `query --action languages`).
	if q == "" && *action == "" && *path == "" {
		fmt.Fprintln(os.Stderr, "query requires a query string")
		return cliexit.Code(2)
	}

	dir := resolveProjectDir(*project)

	if provided["scope"] && *action == "" {
		fmt.Fprintln(os.Stderr, "query: --scope needs --action")
		return cliexit.Code(2)
	}

	if *action == "" && !provided["kind"] {
		if a, symbol, target, hint, ok := relationQuery(ctx, dir, q); ok {
			if hint != "" {
				fmt.Println(hint)
				return nil
			}
			*action, q = a, symbol
			if target != "" {
				*to, provided["to"] = target, true
			}
		}
	}

	if *action != "" {
		*action = core.CanonicalAction(*action)
		if !cliQueryActions[*action] {
			fmt.Fprintf(os.Stderr, "query: unknown --action %q\nvalid: %s\n", *action, queryActionList())
			return cliexit.Code(2)
		}
		if core.Compactable(*action) {
			args := map[string]any{}
			for name, value := range map[string]string{"to": *to, "scope": *scope, "mode": *mode} {
				if provided[name] {
					args[name] = value
				}
			}
			if provided["depth"] {
				args["depth"] = *depth
			}
			if provided["kind"] && *action == "entrypoints" {
				args["kind"] = *kind
			}
			if handled, err := queryBelow(ctx, dir, core.QueryRequest{Action: *action, Query: q, Limit: *limit, Args: args}); handled {
				return err
			}
		}
		if *compressOut && core.IsRelationVerb(*action) {
			suffix := " --action " + *action + " --compress"
			asked := 0 // the verb's own default
			if provided["depth"] {
				asked = *depth
				suffix += " --depth " + strconv.Itoa(*depth)
			}
			if provided["scope"] {
				suffix += " --scope " + core.ShellQuote(*scope)
			}
			if provided["project"] {
				suffix += " --project " + core.ShellQuote(*project)
			}
			relArgs := map[string]any{}
			if asked != 0 {
				relArgs["depth"] = asked
			}
			if provided["scope"] {
				relArgs["scope"] = *scope
			}
			if provided["mode"] {
				relArgs["mode"] = *mode
			}
			return compactRelations(ctx, dir, core.QueryRequest{Action: *action, Query: q, Limit: *limit, Args: relArgs,
				Style: core.CompactStyle{CLI: true, Suffix: suffix}})
		}
		engine, st, err := openEngine(ctx, dir, store.RO)
		if err != nil {
			return fatalJSON(err)
		}
		defer st.Close()
		defer engine.Close()
		argMap := map[string]any{}
		for _, kv := range []struct{ name, value string }{
			{"to", *to}, {"lang", *lang}, {"pattern", *pattern}, {"cmd", *cmd},
			{"command", *command}, {"path", *path}, {"mode", *mode}, {"lines", *lines},
			{"service", *service}, {"env", *env}, {"base", *base}, {"head", *head}, {"scope", *scope},
		} {
			if provided[kv.name] {
				argMap[kv.name] = kv.value
			}
		}
		if provided["depth"] {
			argMap["depth"] = *depth
		}
		if provided["kind"] && *action == "entrypoints" {
			argMap["kind"] = *kind
		}
		if *fresh {
			argMap["fresh"] = "true"
		}
		if *action == "read" {
			target := *path
			if target == "" {
				target = q
			}
			// The reader takes only mode, lines and fresh; the other flags above
			// belong to query actions and would be refused as unknown args.
			readArgs := map[string]any{}
			for _, k := range []string{"mode", "lines", "fresh"} {
				if v, ok := argMap[k]; ok {
					readArgs[k] = v
				}
			}
			out, err := engine.Import(ctx, core.ImportRequest{Action: "read", Path: target, Args: readArgs})
			if err != nil {
				return fatalJSON(err)
			}
			printJSON(out)
			return nil
		}
		req := core.QueryRequest{Action: *action, Query: q, Limit: *limit, Args: argMap}
		if *compressOut && core.Compactable(*action) {
			req.Style = core.CompactStyle{CLI: true, SnippetOnly: true}
			text, _, err := engine.Compact(ctx, req)
			if err != nil {
				return fatalJSON(err)
			}
			fmt.Print(text)
			return nil
		}
		out, err := engine.Query(ctx, req)
		if err != nil {
			return fatalJSON(err)
		}
		printJSON(out)
		return nil
	}

	// From a parent folder, --kind impact answers as --action impact does.
	asked := core.QueryRequest{Query: q, Limit: *limit}
	if *kind == "impact" {
		asked.Action, asked.Args = "impact", map[string]any{"depth": *depth}
	}
	if *kind == "name" || *kind == "" || *kind == "impact" {
		if handled, err := queryBelow(ctx, dir, asked); handled {
			return err
		}
	}

	engine, st, err := openEngine(ctx, dir, store.RO)
	if err != nil {
		return fatalJSON(err)
	}
	defer st.Close()
	defer engine.Close()

	switch *kind {
	case "impact":
		hits, truncated, err := engine.ImpactHits(ctx, q, *depth)
		var unknown *core.UnknownSymbolError
		if errors.As(err, &unknown) || errors.Is(err, core.ErrFileNotIndexed) {
			return printNotFound(ctx, engine, q, unknown, *compressOut)
		}
		if err != nil {
			return fatalJSON(err)
		}
		if truncated {
			fmt.Fprintf(os.Stderr, "query: impact truncated: the graph node budget (%d) stopped the walk, so the result is partial\n", graph.NodeBudget)
		}
		if *compressOut {
			// RTK-style: one line per affected node — "qn depth"
			for _, h := range hits {
				fmt.Printf("%s %d\n", core.OneLine(h.QN), h.Depth)
			}
			return nil
		}
		printJSON(hits)
	case "name", "":
		// The search ladder, as --action search answers it.
		req := core.QueryRequest{Query: q, Limit: *limit, Style: core.CompactStyle{CLI: true}}
		if *compressOut {
			text, _, err := engine.Compact(ctx, req)
			if err != nil {
				return fatalJSON(err)
			}
			fmt.Print(text)
			return nil
		}
		els, notice, err := engine.SearchElements(ctx, req)
		if err != nil {
			return fatalJSON(err)
		}
		fmt.Fprint(os.Stderr, notice)
		printJSON(els)
	default:
		fmt.Fprintf(os.Stderr, "query: unknown kind %q (want name|impact)\n", *kind)
		return cliexit.Code(2)
	}
	return nil
}

// queryUsage is `query -h`: the question table, then the flags.
func queryUsage(fs *flag.FlagSet) {
	out := fs.Output()
	fmt.Fprint(out, "Usage: query <text> [flags]\n\nQuestion, then the command that answers it:\n")
	for _, q := range core.Questions {
		command := "X --action " + q.Action
		switch q.Action {
		case "":
			command = `"words"`
		case "path":
			command = "A --action path --to B"
		}
		if q.Depth > 0 {
			command += " --depth " + strconv.Itoa(q.Depth)
		}
		fmt.Fprintf(out, "  %-35s leankg query %s --compress\n", q.Ask, command)
	}
	fmt.Fprintf(out, "X is a name, Type.Method or a qualified name. %s %s\n%s\n\nFlags:\n", core.ReadRule, core.GlobRule, core.BehaviourRule)
	fs.PrintDefaults()
}

// queryActionList renders the sorted --action vocabulary for usage strings.
func queryActionList() string {
	out := make([]string, 0, len(cliQueryActions))
	for a := range cliQueryActions {
		out = append(out, a)
	}
	sort.Strings(out)
	return strings.Join(out, "|")
}

func printJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

func fatalJSON(err error) error {
	enc := json.NewEncoder(os.Stderr)
	enc.SetEscapeHTML(false) // a fix names <dir>; print it as written
	_ = enc.Encode(map[string]string{"error": err.Error()})
	return cliexit.Code(1)
}

// compactRelations is `query --action callers|callees|impact --compress`. It
// reads the store only, so it starts no language detection and no embedder.
func compactRelations(ctx context.Context, dir string, req core.QueryRequest) error {
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		return fatalJSON(err)
	}
	defer st.Close()
	engine := core.New(st, core.Options{ProjectDir: dir, Fields: childFields})
	defer engine.Close()
	text, _, err := engine.Compact(ctx, req)
	if err != nil {
		return fatalJSON(err)
	}
	fmt.Print(text)
	return nil
}

// holdsIndex reports whether dir is an indexed project itself.
func holdsIndex(ctx context.Context, dir string) bool {
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		return false
	}
	defer st.Close()
	held, err := store.HoldsIndex(ctx, st)
	return err != nil || held // an unreadable store is the folder's own to report
}

// repoParent reports whether dir only holds repositories: it is none itself and
// has no index. Nothing that runs by itself may index it or write into it.
func repoParent(ctx context.Context, dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || holdsIndex(ctx, dir) {
		return false
	}
	return len(index.FindRepos(ctx, dir).Paths) > 0
}

// belowFolder is the indexed repositories under dir when dir is no indexed
// project itself.
func belowFolder(ctx context.Context, dir string) (*core.Below, bool) {
	if holdsIndex(ctx, dir) {
		return nil, false
	}
	return core.FindBelow(ctx, dir, "", core.Options{Fields: childFields})
}

// queryBelow answers a question asked in a parent folder of repositories, in
// the compact form, and reports whether it did.
func queryBelow(ctx context.Context, dir string, req core.QueryRequest) (bool, error) {
	below, ok := belowFolder(ctx, dir)
	if !ok {
		return false, nil
	}
	req.Style = core.CompactStyle{CLI: true, SnippetOnly: true}
	if req.Action != "" {
		req.Style.Suffix = " --action " + req.Action + " --compress"
	}
	text, _, err := below.Compact(ctx, req)
	if err != nil {
		return true, fatalJSON(err)
	}
	fmt.Print(text)
	return true, nil
}

// printNotFound answers a name `--kind impact` does not hold: a result, not an
// error. The JSON form stays a list, with the notice beside it.
func printNotFound(ctx context.Context, engine *core.Engine, name string, unknown *core.UnknownSymbolError, compact bool) error {
	notice, err := engine.MissName(ctx, name, unknown, nil, core.CompactStyle{CLI: true})
	if err != nil {
		return fatalJSON(err)
	}
	if compact {
		fmt.Print(notice)
		return nil
	}
	fmt.Fprint(os.Stderr, notice)
	fmt.Println("[]")
	return nil
}
