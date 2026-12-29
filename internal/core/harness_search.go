package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/harnessdocs"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// harnessMemoryKind is the args.kinds value that asks for agent memory too.
const harnessMemoryKind = "memory"

// harnessSearchArgs are the args of command=harness_search.
type harnessSearchArgs struct {
	memoryBaseArgs
	Kinds   []string `json:"kinds"`
	Harness string   `json:"harness"`
}

// queryHarnessSearch serves args.command=harness_search: which rule, skill,
// agent, command or memory covers the query. The indexed files and the
// agent_recall rows are separate groups, never ranked against each other. The
// permissions are those of agent_recall.
func (e *Engine) queryHarnessSearch(ctx context.Context, req QueryRequest, _ queryMemoryArgs) (map[string]any, error) {
	a, err := decodeArgs[harnessSearchArgs](req.Args)
	if err != nil {
		return nil, err
	}
	if auth.ProjectLimited(ctx) {
		return nil, auth.SpanningDenied()
	}
	if err := CheckAgentIdentity("cwd", a.Cwd); err != nil {
		return nil, err
	}
	if e.agentMem == nil {
		return nil, errors.New("harness_search: central memory is not configured on this server")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("harness_search: resolve home: %w", err)
	}
	query := req.Query
	if query == "" {
		query = a.Query
	}
	dir := a.Cwd
	if dir == "" {
		dir = e.projectDir
	}
	wantMemory := len(a.Kinds) == 0 || slices.Contains(a.Kinds, harnessMemoryKind)
	kinds := slices.DeleteFunc(slices.Clone(a.Kinds), func(k string) bool { return k == harnessMemoryKind })
	search := harnessdocs.Request{Home: home, Dir: dir, Query: query, Kinds: kinds, Harness: a.Harness, Limit: req.Limit}
	if err := search.Validate(); err != nil {
		return nil, err
	}

	out := map[string]any{"command": harnessdocs.SearchCommand, "note": harnessdocs.DataNote}
	results := []harnessdocs.Result{}
	if len(a.Kinds) == 0 || len(kinds) > 0 {
		mem, err := harnessdocs.Open(ctx, home)
		switch {
		case errors.Is(err, harnessdocs.ErrNotSynced) && wantMemory:
			out["results_note"] = err.Error()
		case err != nil:
			return nil, err
		default:
			// Keyword only, as on the CLI: no embedder is wired for these rows.
			defer mem.Close()
			if results, err = harnessdocs.Search(ctx, mem, search); err != nil {
				return nil, err
			}
		}
	}
	out["results"], out["count"] = results, len(results)
	if !wantMemory {
		return out, nil
	}
	// No memory yet is a note, not a failure of the file search.
	mem, err := e.agentMem.Get(ctx)
	if err != nil {
		out["memory_note"] = err.Error()
		return out, ctx.Err()
	}
	e.wireVectors(mem)
	caller := ""
	if dir != "" {
		caller = ccmemory.ProjectKey(claudecode.ProjectsRoot(home), dir)
	}
	res, err := ccmemory.Recall(ctx, mem, ccmemory.RecallRequest{Query: query, Limit: req.Limit, Caller: caller})
	if err != nil {
		out["memory_note"] = err.Error()
		return out, ctx.Err()
	}
	out["memory"] = res
	return out, nil
}
