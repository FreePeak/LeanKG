package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// memCentralWrite serves import{action:"memory"} remember, forget and
// supersede: writes to the central memory agent_recall reads. They follow
// agent_recall's rules (the banks span every repository, and hosted serving
// wires none) and also need the Contributor role. args.cwd names the caller's
// repository; the default is the engine's project.
func (e *Engine) memCentralWrite(ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error) {
	if auth.ProjectLimited(ctx) {
		return nil, auth.SpanningDenied()
	}
	if ac, ok := auth.AuthFrom(ctx); ok && !ac.CanWrite() {
		return nil, errs.NewError(errs.PermissionDenied, "forbidden: a memory write requires contributor or admin role", "")
	}
	if err := CheckAgentIdentity("cwd", a.Cwd); err != nil {
		return nil, err
	}
	if e.agentMem == nil {
		return nil, errors.New(req.Command + ": central memory is not configured on this server")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("%s: resolve home: %w", req.Command, err)
	}
	mem, err := e.agentMem.Create(ctx)
	if err != nil {
		return nil, err
	}
	e.wireVectors(mem)
	cwd := a.Cwd
	if cwd == "" {
		cwd = e.projectDir
	}
	res, err := ccmemory.Write(ctx, mem, req.Command, ccmemory.NoteRequest{
		Projects: claudecode.ProjectsRoot(home), Cwd: cwd,
		Name: a.Name, ID: a.ID, Old: a.Old, Content: a.Content,
		Type: a.Type, Description: a.Description, Scope: a.Scope,
	})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["ok"] = true
	return out, nil
}
