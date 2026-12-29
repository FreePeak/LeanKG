// The text of a memory write is never captured. It travels in the arguments,
// which a failed call has as much as a successful one.

package telemetry

import (
	"encoding/json"
	"strings"
)

// memoryTextRedaction replaces the text of a memory write.
const memoryTextRedaction = "[redacted: memory text]"

// memoryArgLabels are the argument keys that say which memory a call is about.
// Every other string of a memory write is masked, so a key nobody listed is
// masked too.
var memoryArgLabels = map[string]bool{
	"action": true, "command": true, "tool": true, "method": true, "name": true, "type": true, "scope": true,
	"id": true, "document_id": true, "session_id": true, "bank": true, "project": true, "cwd": true,
	"path": true, "file": true, "new_path": true,
}

// isMemoryWrite reports whether the call may carry text to remember. Recall
// goes through query, and its arguments are kept.
func isMemoryWrite(c CallEvent) bool {
	switch {
	case c.Command == "remember" || c.Command == "supersede":
		return true
	case c.Tool == "query":
		return false
	}
	return c.Action == "memory" || strings.Contains(strings.ToLower(c.Tool+" "+c.Method), "memory")
}

// maskMemoryArgs keeps the labels of a memory write's arguments and masks every
// other string. Arguments that are not JSON (cut at a cap) are masked whole.
func maskMemoryArgs(raw string) string {
	if raw == "" {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return memoryTextRedaction
	}
	b, err := json.Marshal(maskText("", v))
	if err != nil {
		return memoryTextRedaction
	}
	return string(b)
}

// maskText masks the strings of v, found under key, that no label key names.
func maskText(key string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = maskText(k, e)
		}
	case []any:
		for i, e := range x {
			x[i] = maskText(key, e)
		}
	case string:
		if x != "" && !memoryArgLabels[key] {
			return memoryTextRedaction
		}
	}
	return v
}
