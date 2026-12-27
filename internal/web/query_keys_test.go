package web

import (
	"net/http"
	"strings"
	"testing"
)

// TestQueryRefusesUnknownTopLevelKeys: /api/query refuses what MCP and REST
// refuse, naming where the value belongs, instead of answering another question.
func TestQueryRefusesUnknownTopLevelKeys(t *testing.T) {
	srv, _ := newServer(t)
	for _, tc := range []struct{ body, want string }{
		{`{"query":"auth","depth":2}`, "send it as params.depth"},
		{`{"query":"auth","limit":1}`, "send it as params.limit"},
		{`{"query":"auth","action":"fuzzy"}`, "send it as params.action"},
		{`{"query":"auth","args":{"depth":2}}`, "send it as params"},
		{`{"qurey":"auth"}`, "did you mean query?"},
		{`{"query":"auth","params":3}`, "params must be an object"},
	} {
		var env envelope
		code := postJSON(t, srv.URL+"/api/query", tc.body, &env)
		if code != http.StatusBadRequest || env.Error == nil || !strings.Contains(*env.Error, tc.want) ||
			!strings.Contains(*env.Error, "LEANKG_ERROR_INVALID_PARAM") {
			msg := ""
			if env.Error != nil {
				msg = *env.Error
			}
			t.Errorf("%s: status %d error %q, want 400 with %q", tc.body, code, msg, tc.want)
		}
	}
}
