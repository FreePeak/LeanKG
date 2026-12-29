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
	// The memory one child may hold. One allocation step and pages not yet given
	// back put the process well past it: with 512 MB generic types that double
	// reached 750 MB, with 384 MB under 500.
	fieldMaxBytes  = 384 << 20
	fieldGCPercent = 30 // golang/go needs hundreds of packages
	fieldMaxReply  = 64 << 20
)

// fieldDeadline is how long one child may run; a variable for tests.
var fieldDeadline = 10 * time.Second

// In a serving process two such children run at once and eight questions wait
// for one; the next is told at once.
var (
	fieldSlots   = make(chan struct{}, 2)
	fieldWaiting = make(chan struct{}, 8)
)

// takeFieldSlot holds a place for one child; the caller gives it back.
func takeFieldSlot(ctx context.Context) error {
	select {
	case fieldSlots <- struct{}{}:
		return nil
	default:
	}
	select {
	case fieldWaiting <- struct{}{}:
		defer func() { <-fieldWaiting }()
	default:
		return fmt.Errorf("busy: %d field questions are waiting", cap(fieldWaiting))
	}
	select {
	case fieldSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// fieldEnvironment is all a child is given: what the Go build rules and the
// temporary folder need, and none of the server's secrets.
func fieldEnvironment() []string {
	env := []string{} // nil would hand down every variable
	for _, name := range []string{"HOME", "PATH", "TMPDIR", "LEANKG_HOME"} {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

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
	if err := takeFieldSlot(ctx); err != nil {
		return reply, err
	}
	defer func() { <-fieldSlots }()
	bound, cancel := context.WithTimeout(ctx, fieldDeadline)
	defer cancel()
	cmd := exec.CommandContext(bound, exe, fieldTypesVerb, "--worker="+Version())
	cmd.Env = fieldEnvironment()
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
