// The typing of struct fields of a process that serves: `field-types --worker`
// in a child, so that go/types running without end, or past the memory ceiling,
// ends the child and not the server.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
)

const (
	fieldTypesVerb = "field-types"
	fieldMaxBytes  = 512 << 20 // the memory one child may use
	fieldGCPercent = 30        // golang/go needs hundreds of packages
	fieldMaxReply  = 64 << 20
)

// fieldDeadline is how long one child may run; a variable for tests.
var fieldDeadline = 10 * time.Second

// fieldSlots lets at most two such children run at once in a serving process.
var fieldSlots = make(chan struct{}, 2)

// childFields is the core.FieldRunner of every engine of this binary.
func childFields(ctx context.Context, req core.FieldRequest) (reply core.FieldReply, err error) {
	input, err := json.Marshal(req)
	if err != nil {
		return reply, err
	}
	exe, err := indexExe()
	if err != nil {
		return reply, err
	}
	select {
	case fieldSlots <- struct{}{}:
		defer func() { <-fieldSlots }()
	case <-ctx.Done():
		return reply, ctx.Err()
	}
	bound, cancel := context.WithTimeout(ctx, fieldDeadline)
	defer cancel()
	cmd := exec.CommandContext(bound, exe, fieldTypesVerb, "--worker="+Version())
	whole := &bytes.Buffer{}
	cmd.Stdout = &limitedWriter{whole, fieldMaxReply}
	_, err = runStoppable(cmd, input)
	switch {
	case ctx.Err() != nil:
		return reply, ctx.Err()
	case bound.Err() != nil:
		return reply, fmt.Errorf("type checking passed %s", fieldDeadline)
	case err != nil:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return reply, errors.New("the type checker crashed")
		}
		return reply, err
	}
	if err := json.Unmarshal(whole.Bytes(), &reply); err != nil {
		return reply, fmt.Errorf("read the places the type checker found: %w", err)
	}
	return reply, nil
}

// limitedWriter keeps at most left bytes; a reply past that does not parse.
type limitedWriter struct {
	to   *bytes.Buffer
	left int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	p = p[:min(n, w.left)]
	w.left -= len(p)
	w.to.Write(p)
	return n, nil
}

// cmdFieldTypes is `field-types --worker=<version>`, internal: it reads one
// request from standard input, which then stays open while its parent lives and
// wants the answer.
func cmdFieldTypes(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(fieldTypesVerb, flag.ContinueOnError)
	version := fs.String("worker", "", "internal: the version of the process that asks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version != Version() {
		return fmt.Errorf("the leankg binary is version %s and the server is %s: restart the server", Version(), *version)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	signal.Ignore(syscall.SIGPIPE)
	in := json.NewDecoder(os.Stdin)
	var req core.FieldRequest
	if err := in.Decode(&req); err != nil {
		return fmt.Errorf("read the request: %w", err)
	}
	// go/types asks no context: the process ends at once.
	go endWithParent(io.MultiReader(in.Buffered(), os.Stdin), 0, cancel, os.Exit)
	time.AfterFunc(fieldDeadline+stopGrace, func() { os.Exit(1) })
	debug.SetGCPercent(fieldGCPercent)
	memoryTick = 10 * time.Millisecond
	defer guardIndexMemory(fieldMaxBytes, func(string) {
		fmt.Fprintf(os.Stderr, "type checking passed %d MB of memory\n", fieldMaxBytes>>20)
		os.Exit(1)
	})()
	reply, err := core.FieldUses(ctx, req)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(reply)
}
