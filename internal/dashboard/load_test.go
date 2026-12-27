package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// A recorded question may be as long as a body. It must not become a search
// that holds the server.
func TestCompareHostileQuestionIsBounded(t *testing.T) {
	words := make([]string, 3000)
	for i := range words {
		words[i] = fmt.Sprintf("w%d", i)
	}
	for _, q := range []string{strings.Join(words, " "), strings.Repeat("x", 20000), strings.Join(words[:600], " ")} {
		_, re, _, err := plainPattern(q)
		if err == nil && len(re.String()) > maxPattern+len(`(?i)()`) {
			t.Errorf("pattern of %d bytes from a question of %d", len(re.String()), len(q))
		}
		srv := compareServer(t)
		st, err := telemetry.OpenStore(t.Context(), srv.opts.Home, false)
		if err != nil {
			t.Fatal(err)
		}
		c := telemetry.CallEvent{ID: "hostile", TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "search",
			Project: srv.opts.Dirs()[0], Outcome: "ok", ArgsRedacted: `{"action":"search","query":"` + q + `"}`}
		if err := st.InsertCalls(t.Context(), []telemetry.CallEvent{c}); err != nil {
			t.Fatal(err)
		}
		_ = st.Close()
		start := time.Now()
		rec := do(t, srv.Handler(), http.MethodGet, "/api/dashboard/v1/calls/hostile/compare", nil, "")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("question of %d bytes took %v", len(q), d)
		}
		if rec.Code != http.StatusOK && rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("question of %d bytes: %d %s", len(q), rec.Code, rec.Body.String())
		}
	}
}

func TestCompareRunsOneAtATime(t *testing.T) {
	srv := compareServer(t)
	open := srv.opts.Open
	entered, leave := make(chan struct{}), make(chan struct{})
	srv.opts.Open = func(ctx context.Context, dir string) (Code, func(), error) {
		entered <- struct{}{}
		<-leave
		return open(ctx, dir)
	}
	const path = "/api/dashboard/v1/calls/recorded/compare"
	first := make(chan int)
	go func() { first <- do(t, srv.Handler(), http.MethodGet, path, nil, "").Code }()
	<-entered
	second := do(t, srv.Handler(), http.MethodGet, path, nil, "")
	if second.Code != http.StatusTooManyRequests || !strings.Contains(second.Body.String(), "try again") || second.Header().Get("Retry-After") == "" {
		t.Errorf("second comparison: %d %s", second.Code, second.Body.String())
	}
	close(leave)
	if code := <-first; code != http.StatusOK {
		t.Errorf("first comparison: %d", code)
	}
	go func() { <-entered }()
	if code := do(t, srv.Handler(), http.MethodGet, path, nil, "").Code; code != http.StatusOK {
		t.Errorf("after it: %d", code)
	}
}

// expiring is a context whose deadline passes after a number of looks at it.
type expiring struct {
	context.Context
	left *int
}

func (e expiring) Err() error {
	if *e.left--; *e.left < 0 {
		return context.DeadlineExceeded
	}
	return nil
}

func TestPlainSearchStopsInsideAFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("long.txt", strings.Repeat("needle\n", 1000))
	write("big.txt", "needle\n"+strings.Repeat(strings.Repeat("x", 99)+"\n", plainFileCap/100+10))
	re := regexp.MustCompile("needle")
	left := 10
	got, err := plainSearch(expiring{t.Context(), &left}, dir, []string{"long.txt"}, re)
	if err != nil || !got.truncated || len(got.matches) == 0 || len(got.matches) >= 100 {
		t.Errorf("deadline inside a file: %d matches, truncated %v, err %v", len(got.matches), got.truncated, err)
	}
	got, err = plainSearch(t.Context(), dir, []string{"big.txt"}, re)
	if err != nil || !got.truncated || len(got.matches) != 1 {
		t.Errorf("file over the size limit: %d matches, truncated %v, err %v", len(got.matches), got.truncated, err)
	}
}
