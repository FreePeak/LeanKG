package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// TestCallerMistakesCarryCodeCauseAndFix: contract point 6. A failure the
// caller can cause is a catalog error whose fix fits the cause.
func TestCallerMistakesCarryCodeCauseAndFix(t *testing.T) {
	seeded, mem := newEngine(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(seeded.st, Options{Memory: mem, ProjectDir: dir})
	bare := New(seeded.st, Options{})
	ctx := context.Background()
	imp := func(eng *Engine, req ImportRequest) error {
		_, err := eng.Import(ctx, req)
		return err
	}
	query := func(eng *Engine, action string, args map[string]any) error {
		_, err := eng.Query(ctx, QueryRequest{Action: action, Query: "x", Args: args})
		return err
	}
	_, readCmd := e.MemoryRead(ctx, "nope", "", "", 0)
	_, sessCmd := e.SessionMemoryRead(ctx, "nope", "", 0, "", "", "")
	_, sessRead := e.SessionRead("nope", "", "")
	_, noDir := New(seeded.st, Options{Memory: mem}).SessionRead("recall", "", "")
	cases := map[string]struct {
		err  error
		code errs.ErrorCode
	}{
		"unknown import action":  {imp(e, ImportRequest{Action: "explode"}), errs.UnknownAction},
		"no import action":       {imp(e, ImportRequest{}), errs.MissingParam},
		"repo without path":      {imp(e, ImportRequest{Action: "repo"}), errs.MissingParam},
		"docs without path":      {imp(e, ImportRequest{Action: "docs"}), errs.MissingParam},
		"prd without path":       {imp(e, ImportRequest{Action: "prd"}), errs.MissingParam},
		"ontology without path":  {imp(e, ImportRequest{Action: "ontology"}), errs.MissingParam},
		"read without path":      {imp(e, ImportRequest{Action: "read"}), errs.MissingParam},
		"invalid read mode":      {imp(e, ImportRequest{Action: "read", Path: "a.go", Args: map[string]any{"mode": "nope"}}), errs.InvalidParam},
		"memory write disabled":  {imp(bare, ImportRequest{Action: "memory", Command: "create"}), errs.InvalidParam},
		"unknown memory command": {imp(e, ImportRequest{Action: "memory", Command: "nope"}), errs.InvalidParam},
		"delete without id":      {imp(e, ImportRequest{Action: "memory", Command: "delete_document"}), errs.MissingParam},
		"retain unknown scope":   {imp(e, ImportRequest{Action: "memory", Command: "session_retain", Args: map[string]any{"scope": "nope"}}), errs.InvalidParam},
		"delete unknown scope":   {imp(e, ImportRequest{Action: "memory", Command: "delete_document", Args: map[string]any{"scope": "nope", "document_id": "d"}}), errs.InvalidParam},
		"session without dir":    {imp(bare, ImportRequest{Action: "session", Command: "lesson"}), errs.InvalidParam},
		"unknown session write":  {imp(e, ImportRequest{Action: "session", Command: "nope"}), errs.InvalidParam},
		"empty lesson":           {imp(e, ImportRequest{Action: "session", Command: "lesson"}), errs.MissingParam},
		"memory read disabled":   {query(bare, "memory", map[string]any{"command": "search"}), errs.InvalidParam},
		"session memory off":     {query(bare, "memory", map[string]any{"command": "session_recall"}), errs.InvalidParam},
		"recall unknown scope":   {query(e, "memory", map[string]any{"command": "session_recall", "scope": "nope"}), errs.InvalidParam},
		"agent_recall off":       {query(e, "memory", map[string]any{"command": "agent_recall"}), errs.InvalidParam},
		"unknown memory read":    {readCmd, errs.InvalidParam},
		"unknown memory session": {sessCmd, errs.InvalidParam},
		"unknown session read":   {sessRead, errs.InvalidParam},
		"session read, no dir":   {noDir, errs.InvalidParam},
		"both weights zero":      {query(e, "semantic", map[string]any{"weight": "0,0"}), errs.InvalidParam},
	}
	for name, tc := range cases {
		var coded *errs.Error
		if !errors.As(tc.err, &coded) {
			t.Errorf("%s: %v carries no code", name, tc.err)
			continue
		}
		if coded.Code() != tc.code.Code || coded.Cause == "" || coded.Fix == tc.code.Fix {
			t.Errorf("%s: %v, want %s with a fix of its own", name, coded, tc.code.Code)
		}
	}
}
