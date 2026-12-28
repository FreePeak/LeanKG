// The index run the dashboard starts: `index` in a child process.
//
// A child, not this process: an index run holds several times the memory the
// server does and hands it back by ending, it lowers its collector's target for
// the whole process, and it stops cleanly when its input closes, which also
// happens when the dashboard dies.
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// stopGrace is how long a stopped child may take to finish its directory.
var stopGrace = 30 * time.Second

var filesRead = regexp.MustCompile(` files=(\d+) `)

// tailBuffer keeps the end of what a child writes.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-4096):]
	return len(p), nil
}

// lastLine is the last line a child wrote, without the verb's prefixes.
func (t *tailBuffer) lastLine() string {
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	line := lines[len(lines)-1]
	for _, p := range []string{"error: ", "leankg: ", "index: "} {
		line = strings.TrimPrefix(line, p)
	}
	return line
}

func childIndex(exe string) dashboard.IndexFunc {
	return func(ctx context.Context, dir string, rebuild bool) (int, error) {
		args := []string{exe, "index", "--stop-on-eof"}
		if rebuild {
			args = append(args, "--rebuild")
		}
		args = append(args, dir)
		if nice, err := exec.LookPath("nice"); err == nil {
			args = append([]string{nice, "-n", "10"}, args...)
		}
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		// A folder chosen on the page does not choose where its index is written,
		// nor what runs: its repository's settings for that are ignored.
		cmd.Env = append(os.Environ(), setupcfg.NoRepoExecEnv+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl-C reaches it as a stop
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return 0, err
		}
		cmd.Cancel = func() error {
			_ = stdin.Close()
			return os.ErrProcessDone // Wait reports how the child ended
		}
		cmd.WaitDelay = stopGrace
		var out, errOut tailBuffer
		cmd.Stdout, cmd.Stderr = &out, io.MultiWriter(os.Stderr, &errOut)
		if err := cmd.Run(); err != nil {
			if line := errOut.lastLine(); line != "" {
				return 0, errors.New(line)
			}
			return 0, err
		}
		n := 0
		if m := filesRead.FindSubmatch(out.b); m != nil {
			n, _ = strconv.Atoi(string(m[1]))
		}
		return n, nil
	}
}
