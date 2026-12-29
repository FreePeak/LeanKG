package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
)

// hostileRequest is a project of one file that go/types cannot finish, and the
// request about its field Other.Field.
func hostileRequest(t *testing.T, body string) core.FieldRequest {
	t.Helper()
	dir := t.TempDir()
	src := "package h\n\ntype Other struct{ Field int }\n\n" + body
	for name, text := range map[string]string{"go.mod": "module h\n\ngo 1.24\n", "a.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return core.FieldRequest{Root: dir, Files: []string{"a.go"}, Name: "Field", Type: "Other",
		Decls: []core.FieldDecl{{File: "a.go", Owner: "Other", Line: 3, Offset: strings.Index(src, "Field"), Fields: []string{"Field"}}}}
}

// endless is a generic type that embeds itself: its field lookup never returns.
const endless = "type S[X any] struct{ *S[S[X]] }\n\nfunc F() {\n\tvar s S[int]\n\t_ = s.Field\n}\n"

// doubling is types that double in size with each line.
func doubling() string {
	var b strings.Builder
	b.WriteString("type P[A, B any] struct {\n\ta A\n\tb B\n}\n\nfunc D[X any](x X) P[X, X] { return P[X, X]{x, x} }\n\nfunc F(x0 Other) {\n")
	for i := 1; i <= 60; i++ {
		b.WriteString("\tx" + strconv.Itoa(i) + " := D(x" + strconv.Itoa(i-1) + ")\n")
	}
	b.WriteString("\t_ = x60\n\t_ = x0.Field\n}\n")
	return b.String()
}

// TestFieldTypesChild: what go/types cannot do in bounds ends the child, with a
// reason, and the process that asked goes on.
func TestFieldTypesChild(t *testing.T) {
	if testing.Short() {
		t.Skip("needs the built binary")
	}
	old := fieldDeadline
	defer func() { fieldDeadline = old }()
	ctx := context.Background()
	ok := hostileRequest(t, "func F(o Other) int { return o.Field }\n")
	answers := func() {
		t.Helper()
		reply, err := childFields(ctx, ok)
		if err != nil || len(reply.Fields) != 1 || len(reply.Fields[0].Rows) != 1 {
			t.Fatalf("after it: %+v, %v", reply, err)
		}
	}
	answers()

	fieldDeadline = 2 * time.Second
	for _, c := range []struct{ name, body, want string }{
		{"endless", endless, "type checking passed 2s"},
		{"doubling", doubling(), "type checking passed"},
	} {
		start := time.Now()
		_, err := childFields(ctx, hostileRequest(t, c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) || time.Since(start) > 10*time.Second {
			t.Errorf("%s: %v after %s, want %q", c.name, err, time.Since(start), c.want)
		}
	}
	answers()

	// A request given up ends the child at once: it is not waited out.
	fieldDeadline = old
	gone, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := childFields(gone, hostileRequest(t, endless)); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Errorf("cancelled: %v after %s", err, time.Since(start))
	}

	// Two children at once; a third waits, and gives up with its request.
	for range cap(fieldSlots) {
		fieldSlots <- struct{}{}
	}
	wait, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if _, err := childFields(wait, ok); !errors.Is(err, context.DeadlineExceeded) || cap(fieldSlots) != 2 {
		t.Errorf("with every slot taken: %v", err)
	}
	for range cap(fieldSlots) {
		<-fieldSlots
	}

	// A crash of the child is an answer that says so.
	crash := filepath.Join(t.TempDir(), "crash")
	if err := os.WriteFile(crash, []byte("#!/bin/sh\necho 'panic: nil pointer' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := indexExe
	defer func() { indexExe = real }()
	indexExe = func() (string, error) { return crash, nil }
	if _, err := childFields(ctx, ok); err == nil || !strings.Contains(err.Error(), "crashed") {
		t.Errorf("a child that crashed: %v", err)
	}
	indexExe = real
	answers()
}
