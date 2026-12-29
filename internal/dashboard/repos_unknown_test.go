package dashboard

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestAStateTheTimeRanOutOnIsUnknown(t *testing.T) {
	s := &Server{opts: Options{Probe: func() (func(context.Context, string) bool, func()) {
		return func(context.Context, string) bool { return false }, func() {}
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, err := json.Marshal(s.repos(ctx, t.TempDir(), []string{"a"}, nil))
	if err != nil || !strings.Contains(string(out), `"indexed":null`) {
		t.Errorf("%s %v", out, err)
	}
}
