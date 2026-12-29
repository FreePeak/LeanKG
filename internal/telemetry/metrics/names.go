package metrics

// How clients, projects and recorded reasons are named on screen. Real ledgers
// hold HTTP libraries next to agents, folder names that encode a whole path and
// raw error payloads.

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// ScriptsClient groups every client that is not a coding agent.
const ScriptsClient = "scripts"

var agentClients = []string{"claude", "claude-code", "codex", "cursor", "opencode", "agy", "antigravity", "gemini", "copilot",
	"vscode", "visual studio code", "windsurf", "cline", "roo", "zed", "continue", "goose", "kiro", "amp", "aider", "jetbrains",
	"omp", "pi", "xdev", "grok"}

// ClientGroup is name for a coding agent or an unnamed client, else scripts.
func ClientGroup(name string) string {
	n := strings.ToLower(name)
	if n == "" || n == "unknown" || slices.ContainsFunc(agentClients, func(a string) bool {
		return n == a || strings.HasPrefix(n, a+"-") || strings.HasPrefix(n, a+" ")
	}) {
		return name
	}
	return ScriptsClient
}

// The kinds of client a view may be narrowed to.
const (
	KindAgents  = "agents"
	KindScripts = ScriptsClient
)

// shows reports whether the client group belongs to the view.
func (v View) shows(group string) bool {
	return (v.Client == "" || group == v.Client) && (v.Kind == "" || (group == ScriptsClient) == (v.Kind == KindScripts))
}

// memory is the memory events of f for the view's client group.
func (v View) memory(ctx context.Context, st telemetry.Store, f telemetry.CallFilter) ([]telemetry.MemoryEvent, error) {
	f.Client = ""
	all, err := st.MemoryEvents(ctx, f)
	if err != nil || v.Client == "" && v.Kind == "" {
		return all, err
	}
	return slices.DeleteFunc(all, func(m telemetry.MemoryEvent) bool { return !v.shows(ClientGroup(m.ClientName)) }), nil
}

// ProjectName is the last folder of path. An agent stores a working directory
// as one folder name with "-" for every other character; that name is read
// back against the folders that exist, else its last part is used.
func ProjectName(path string) string {
	base := filepath.Base(path)
	rest, encoded := strings.CutPrefix(base, "-")
	if !encoded {
		return base
	}
	dir := string(filepath.Separator)
	for rest != "" {
		entries, err := os.ReadDir(dir)
		if err != nil {
			break
		}
		best, length := "", 0
		for _, e := range entries {
			enc := encodeFolder(e.Name())
			if (e.IsDir() || e.Type()&fs.ModeSymlink != 0) && len(enc) > length && (rest == enc || strings.HasPrefix(rest, enc+"-")) {
				best, length = e.Name(), len(enc)
			}
		}
		if best == "" {
			break
		}
		dir, rest = filepath.Join(dir, best), strings.TrimPrefix(rest[length:], "-")
	}
	if rest == "" {
		return filepath.Base(dir)
	}
	return rest[strings.LastIndex(rest, "-")+1:]
}

func encodeFolder(name string) string {
	return strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '-'
	}, name)
}

// reasonKey groups a recorded reason: by error code, else by the words before
// any payload.
func reasonKey(c telemetry.CallEvent) string {
	if c.OutcomeReason == "" {
		return ""
	}
	if c.ErrorCode != "" {
		return c.ErrorCode
	}
	short := c.OutcomeReason
	if i := strings.IndexAny(short, "{[\n"); i >= 0 {
		short = short[:i]
	}
	short = strings.TrimRight(short, " :=(")
	if r := []rune(short); len(r) > 60 {
		short = string(r[:60]) + "..."
	}
	if short == "" {
		return c.Outcome
	}
	return short
}

// reasonLabel writes an error code in words.
func reasonLabel(key string) string {
	if key != strings.ToUpper(key) || !strings.Contains(key, "_") {
		return key
	}
	words := strings.ReplaceAll(strings.TrimPrefix(strings.TrimPrefix(key, "LEANKG_"), "E"+"_"), "ERROR_", "")
	words = strings.ToLower(strings.ReplaceAll(words, "_", " "))
	return strings.ToUpper(words[:1]) + words[1:]
}

// pairedRuns are the valid runs of the questions that have both arms.
func pairedRuns(runs []telemetry.ABRun) []telemetry.ABRun {
	arms := map[string]map[string]bool{}
	for _, r := range runs {
		if !r.Valid {
			continue
		}
		if arms[r.Task] == nil {
			arms[r.Task] = map[string]bool{}
		}
		arms[r.Task][r.Arm] = true
	}
	var out []telemetry.ABRun
	for _, r := range runs {
		if r.Valid && len(arms[r.Task]) == 2 {
			out = append(out, r)
		}
	}
	return out
}
