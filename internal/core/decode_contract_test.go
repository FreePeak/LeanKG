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

// limit is the canonical name and args.limit its alias, for every action; the
// top-level value wins.
func TestDecodeQueryLiftsArgsLimit(t *testing.T) {
	for _, tc := range []struct {
		in   map[string]any
		want int
	}{
		{map[string]any{"args": map[string]any{"limit": float64(5)}}, 5},
		{map[string]any{"args": map[string]string{"limit": "7"}}, 7},
		{map[string]any{"limit": float64(2), "args": map[string]any{"limit": float64(9)}}, 2},
		{map[string]any{"args": map[string]any{"limit": ""}}, 0},
	} {
		got, err := DecodeQuery(tc.in)
		if err != nil || got.Limit != tc.want || got.Args["limit"] != nil {
			t.Errorf("%v: limit %d args %v err %v, want %d", tc.in, got.Limit, got.Args, err, tc.want)
		}
	}
	if _, err := DecodeQuery(map[string]any{"args": map[string]any{"limit": "many"}}); err == nil {
		t.Error("args.limit \"many\" was accepted")
	}
}
