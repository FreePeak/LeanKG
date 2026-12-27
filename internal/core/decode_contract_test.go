package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// An unknown top-level key is refused and the fix names the right place.
func TestDecodeQueryRefusesUnknownKeys(t *testing.T) {
	for key, fix := range map[string]string{
		"depth":   "send it as args.depth",
		"Scope":   "send it as args.scope",
		"to":      "send it as args.to",
		"command": "send it as args.command",
		"qeury":   "did you mean query?",
		"extra":   "action, query, limit, format, args, project",
	} {
		_, err := DecodeQuery(map[string]any{"query": "x", key: 1})
		var ce *errs.Error
		if !errors.As(err, &ce) || ce.Code() != errs.InvalidParam.Code || !strings.Contains(ce.Fix, fix) {
			t.Errorf("%s: err = %v, want a fix with %q", key, err, fix)
		}
	}
	// The routing selector and an explicit null are not unknown keys.
	if _, err := DecodeQuery(map[string]any{"query": "x", "project": "p", "depth": nil}); err != nil {
		t.Error(err)
	}
}
