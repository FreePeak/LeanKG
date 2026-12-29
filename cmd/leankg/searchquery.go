// What a harness's search looked for: `hook search` answers only for one plain
// identifier, taken from a search tool's pattern or from a simple rg, grep,
// bgrep or git grep command.
package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// searchHookInput is the hook JSON: Claude Code's PostToolUse shape, or the same
// keys without hook_event_name from another harness.
type searchHookInput struct {
	Event     string `json:"hook_event_name"`
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
	AgentID   string `json:"agent_id"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Command string `json:"command"`
	} `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
}

var (
	searchToolNames = []string{"Grep", "grep", "grep_search"}
	shellToolNames  = []string{"Bash", "bash", "shell", "run_shell_command"}
	identifierRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{2,}$`)
)

// searchedIdentifier is the one identifier the search looked for, else "".
func searchedIdentifier(in searchHookInput) string {
	var pattern string
	switch {
	case slices.Contains(searchToolNames, in.ToolName):
		pattern = in.ToolInput.Pattern
	case slices.Contains(shellToolNames, in.ToolName):
		pattern = shellSearchPattern(in.ToolInput.Command)
	}
	// The decorations that still name one identifier: \bX\b, \.X and X\(.
	pattern = strings.TrimSuffix(strings.TrimPrefix(pattern, `\b`), `\b`)
	pattern = strings.TrimPrefix(pattern, `\.`)
	if p, ok := strings.CutSuffix(pattern, `(`); ok {
		pattern = strings.TrimSuffix(p, `\`)
	}
	if !identifierRe.MatchString(pattern) {
		return ""
	}
	return pattern
}

// resultWasCut reports whether the harness showed only part of the result: Grep's
// appliedLimit, Bash's persisted output, or the plain shape's truncated.
func resultWasCut(response json.RawMessage) bool {
	var r struct {
		AppliedLimit        *int   `json:"appliedLimit"`
		PersistedOutputPath string `json:"persistedOutputPath"`
		Truncated           bool   `json:"truncated"`
	}
	// A failed call's response is a string: not a cut result.
	if json.Unmarshal(response, &r) != nil {
		return false
	}
	return r.AppliedLimit != nil || r.PersistedOutputPath != "" || r.Truncated
}

// searchFlags is the option letters and long names of one search command. A
// command with an option listed in neither set is not read: guessing whether it
// takes a value would take the value for the pattern.
type searchFlags struct {
	bare, valued         string
	bareLong, valuedLong []string
}

var grepFlags = searchFlags{
	bare: "rRniIwxHhoclsqEFGPaz", valued: "ABCm",
	bareLong:   []string{"recursive", "line-number", "ignore-case", "word-regexp", "fixed-strings", "extended-regexp", "files-with-matches", "count", "no-messages", "color"},
	valuedLong: []string{"include", "exclude", "exclude-dir", "after-context", "before-context", "context", "max-count"},
}

var rgFlags = searchFlags{
	bare: "niIwxHoclsqFSsPuUNz.", valued: "ABCmtTgjMd",
	bareLong:   []string{"line-number", "no-line-number", "ignore-case", "smart-case", "case-sensitive", "word-regexp", "fixed-strings", "files-with-matches", "count", "hidden", "no-ignore", "no-heading", "heading", "column", "cache", "stats", "color"},
	valuedLong: []string{"type", "type-not", "glob", "after-context", "before-context", "context", "max-count", "max-depth", "threads", "sort"},
}

var gitGrepFlags = searchFlags{
	bare: "niIwhHoclqEFGPa", valued: "ABCm",
	bareLong:   []string{"line-number", "ignore-case", "word-regexp", "fixed-strings", "extended-regexp", "perl-regexp", "files-with-matches", "count", "untracked", "recurse-submodules", "heading", "break", "column"},
	valuedLong: []string{"max-depth", "max-count", "after-context", "before-context", "context", "threads"},
}

// shellSearchPattern is the pattern of a simple search command, else "".
func shellSearchPattern(command string) string {
	words, ok := simpleShellWords(command)
	if !ok || len(words) < 2 {
		return ""
	}
	var flags searchFlags
	switch words[0] {
	case "rg", "bgrep":
		flags, words = rgFlags, words[1:]
	case "grep":
		flags, words = grepFlags, words[1:]
	case "git":
		if words[1] != "grep" {
			return ""
		}
		flags, words = gitGrepFlags, words[2:]
	default:
		return ""
	}
	var patterns, operands []string
	for i := 0; i < len(words); i++ {
		word := words[i]
		if word == "--" {
			operands = append(operands, words[i+1:]...)
			break
		}
		if long, ok := strings.CutPrefix(word, "--"); ok {
			name, _, inline := strings.Cut(long, "=")
			switch {
			case slices.Contains(flags.valuedLong, name):
				if !inline {
					i++
				}
			case !slices.Contains(flags.bareLong, name):
				return ""
			}
			continue
		}
		if len(word) < 2 || word[0] != '-' {
			operands = append(operands, word)
			continue
		}
		// A cluster: -rn, -A3, -tgo, -eName.
		for j := 1; j < len(word); j++ {
			c := word[j]
			rest := word[j+1:]
			if c == 'e' || strings.IndexByte(flags.valued, c) >= 0 {
				if rest == "" {
					if i++; i >= len(words) {
						return ""
					}
					rest = words[i]
				}
				if c == 'e' {
					patterns = append(patterns, rest)
				}
				break
			}
			if strings.IndexByte(flags.bare, c) < 0 {
				return ""
			}
		}
	}
	switch {
	case len(patterns) == 1:
		return patterns[0]
	case len(patterns) == 0 && len(operands) > 0:
		return operands[0]
	}
	return ""
}

// simpleShellWords splits one plain command. A pipe, list, redirection,
// substitution, expansion or newline makes it not one.
func simpleShellWords(command string) ([]string, bool) {
	var words []string
	var word strings.Builder
	var quote byte
	open := false
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case quote == '\'':
			if c == quote {
				quote = 0
			} else {
				word.WriteByte(c)
			}
		case c == '$' || c == '`':
			return nil, false
		case quote == '"':
			switch {
			case c == quote:
				quote = 0
			case c == '\\' && i+1 < len(command) && strings.IndexByte("\"\\$`", command[i+1]) >= 0:
				i++
				word.WriteByte(command[i])
			default:
				word.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, open = c, true
		case c == '\\' && i+1 < len(command):
			i++
			word.WriteByte(command[i])
			open = true
		case c == ' ' || c == '\t':
			if open {
				words = append(words, word.String())
				word.Reset()
				open = false
			}
		case strings.IndexByte("|&;<>()\n", c) >= 0:
			return nil, false
		default:
			word.WriteByte(c)
			open = true
		}
	}
	if open {
		words = append(words, word.String())
	}
	return words, quote == 0
}
