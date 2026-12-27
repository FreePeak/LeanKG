package harnesssource

import (
	"os"
	"path/filepath"
)

// doMCP adds or updates one entry of a harness config file. The file itself is
// never copied or kept: it may hold tokens and history.
func (r *run) doMCP(it *item, target string) error {
	want, err := r.o.MCP.Hash(it.Harness, *it.server)
	if err != nil {
		return err
	}
	_, present, err := r.o.MCP.Read(it.Harness, it.Name)
	if err != nil {
		return err
	}
	change := op{Target: target, Type: priorNone, Harness: it.Harness, Name: it.Name,
		NewFile: !exists(target), Made: record{Hash: want, Server: it.server}, Dirs: missingDirs(filepath.Dir(target))}
	key := mcpKey(it.Harness, it.Name)
	if before, ok := r.l.Targets[key]; ok {
		change.Before = &before
	}
	if present {
		change.Type = priorMCP // only an entry LeanKG wrote gets this far
	}
	if err := r.open(); err != nil {
		return err
	}
	if err := r.note(change); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := r.o.MCP.Write(it.Harness, *it.server); err != nil {
		return err
	}
	r.l.Targets[key] = change.Made
	return writeRecords(r.o.statePath(), r.l)
}

// undoMCP takes the entry out, or writes the previous one back.
func (r *run) undoMCP(change op) (bool, error) {
	got, present, err := r.o.MCP.Read(change.Harness, change.Name)
	if err != nil {
		return false, err
	}
	restore := change.Type == priorMCP && change.Before != nil && change.Before.Server != nil
	switch {
	case !present && !restore, present && restore && got == change.Before.Hash:
		return true, nil // the change was never made
	case present && got != change.Made.Hash:
		return false, nil
	case restore:
		return true, r.o.MCP.Write(change.Harness, *change.Before.Server)
	}
	return true, r.o.MCP.Remove(change.Harness, change.Name, change.NewFile)
}
