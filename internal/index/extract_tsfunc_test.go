package index

import (
	"slices"
	"strings"
	"testing"
)

// The TS/JS function matcher must require a word boundary after the keyword.
// Without it, any identifier that merely starts with "function" is matched and
// the tail becomes a phantom element (name "ality" from "functionality:"),
// which then gets embedded, indexed and ranked like a real declaration.
func TestScriptFunctionKeywordNeedsWordBoundary(t *testing.T) {
	src := strings.Join([]string{
		"const o = {",
		"      functionality: `tool choice type: ${toolChoice.type}`,",
		"}",
		"  functionDefs.push(x)",
		"  functionName = 'x'",
		"export async function prepareTools(tools) {}",
		"function* gen() {}",
	}, "\n")
	var names []string
	for _, e := range scriptElements("a.js", "js", []byte(src), strings.Split(src, "\n")).elements {
		names = append(names, e.name)
	}
	if want := []string{"prepareTools", "gen"}; !slices.Equal(names, want) {
		t.Fatalf("definitions = %v, want %v", names, want)
	}
}
