package core

import (
	"cmp"
	"strconv"
	"strings"
)

// Question is one question an agent asks and the query action that answers it,
// "" for the search. Depth is the args.depth (--depth) the question needs, 0
// for none.
type Question struct {
	Ask, Action string
	Depth       int
}

// Questions is the table an agent is taught: the MCP tool description and
// `leankg query -h` are both written from it.
var Questions = []Question{
	{Ask: "find by words"},
	{Ask: "who calls X", Action: "callers"},
	{Ask: "their callers", Action: "callers", Depth: 2},
	{Ask: "who implements X", Action: "implementers"},
	{Ask: "what X calls", Action: "callees"},
	{Ask: "what breaks if X or a file changes", Action: "impact"},
	{Ask: "how A reaches B", Action: "path"},
}

// QuestionTable is the table on one line, as the tool description carries it:
// action=question, and "+args.depth:n" for the action before it.
func QuestionTable() string {
	rows := make([]string, len(Questions))
	for i, q := range Questions {
		call := cmp.Or(q.Action, "empty")
		if q.Depth > 0 {
			call = "+args.depth:" + strconv.Itoa(q.Depth)
		}
		rows[i] = call + "=" + q.Ask
	}
	return strings.Join(rows, ", ") + "."
}

// ReadRule is what an agent may take from an answer without looking again.
const ReadRule = "A shown line needs no reopening, `complete` no check."

// GlobRule is for the guide of the command line alone: zsh refuses
// "--include=*.ts" with no match and drops the whole line, the LeanKG command
// beside that search too.
const GlobRule = "Quote file globs."

// BehaviourRule is how an agent searches for what code does, taught by the MCP
// instructions and `leankg query -h`: the agent's model is the semantic part.
const BehaviourRule = "For behaviour, not the question: send in English 4-8 likely names, 6-10 other words, " +
	"the doc line + signature you expect; pick rows by meaning, else retry in their naming style."
