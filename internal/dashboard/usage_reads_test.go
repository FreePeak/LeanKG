package dashboard

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// wholeReads counts the reads of the ledger's calls with no filter.
type wholeReads struct {
	telemetry.Store
	n atomic.Int32
}

func (s *wholeReads) Calls(ctx context.Context, q telemetry.CallFilter) ([]telemetry.CallEvent, error) {
	if q == (telemetry.CallFilter{}) {
		s.n.Add(1)
	}
	return s.Store.Calls(ctx, q)
}

func TestOverviewOfAProjectReadsTheWholeLedgerOnce(t *testing.T) {
	srv, _ := grouped(t, []string{"os/a", "os/b"}, nil, map[string]int{"os/a": 2, "os/b": 1}, nil)
	folder := strings.ReplaceAll(folderList(t, srv).Folders[0].ID, "/", "%2F")
	st, err := srv.led.store(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	reads := &wholeReads{Store: st}
	srv.led.st = reads
	for _, id := range []string{"a", folder} {
		reads.n.Store(0)
		rec := do(t, srv.Handler(), http.MethodGet, apiPrefix+"overview?project="+id, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body)
		}
		if n := reads.n.Load(); n != 1 {
			t.Errorf("overview?project=%s read the whole ledger %d times, want 1", id, n)
		}
	}
}
