package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// Every refused query says its code, its cause and a fix for that cause.
func TestQueryErrorsCarryAFittingFix(t *testing.T) {
	e, _ := newEngine(t)
	seedIfaceGraph(t, e)
	for _, tc := range []struct {
		req        QueryRequest
		code       errs.ErrorCode
		cause, fix string
	}{
		{QueryRequest{}, errs.MissingParam, "query requires query text", "send query"},
		{QueryRequest{Action: "path", Query: iwSpec}, errs.MissingParam, "args.to", "send args.to"},
		{QueryRequest{Action: "callees", Query: iwSpec, Args: map[string]any{"depth": 3}}, errs.InvalidParam, "direct calls only", "drop depth"},
		{QueryRequest{Action: "callers", Query: iwSpec, Args: map[string]any{"scope": "bogus"}}, errs.InvalidParam, `unknown scope "bogus"`, "args.scope"},
		{QueryRequest{Query: "x", Args: map[string]any{"weight": "banana"}}, errs.InvalidParam, "banana", "args.weight"},
		{QueryRequest{Query: "x", Args: map[string]any{"depht": 1}}, errs.InvalidParam, `unknown args key "depht"`, "remove args.depht"},
		{QueryRequest{Query: "x", Args: map[string]any{"action": "callers"}}, errs.InvalidParam, `unknown args key "action"`, "send action as a top-level key"},
		{QueryRequest{Action: "callers", Query: iwSpec, Args: map[string]any{"depth": "deep"}}, errs.InvalidParam, "args.depth", "send args.depth as a whole number"},
		{QueryRequest{Query: "x", Args: map[string]any{"token_budget": -1}}, errs.InvalidParam, "token_budget", "args.token_budget"},
		{QueryRequest{Action: "pattern", Query: "x"}, errs.MissingParam, "args.pattern", "send args.pattern"},
	} {
		_, err := e.QueryAnswer(context.Background(), tc.req)
		var ce *errs.Error
		if !errors.As(err, &ce) {
			t.Errorf("%+v: %v is not a catalog error", tc.req, err)
			continue
		}
		if ce.Code() != tc.code.Code || !strings.Contains(ce.Cause, tc.cause) || !strings.Contains(ce.Fix, tc.fix) {
			t.Errorf("%+v:\n code %s\n cause %q\n fix %q", tc.req, ce.Code(), ce.Cause, ce.Fix)
		}
	}
}
