package core

import (
	"cmp"
	"strings"
)

// Question is one question an agent asks and the query action that answers it,
// "" for the search.
type Question struct{ Ask, Action string }

// Questions is the table an agent is taught: the MCP tool description and
// `leankg query -h` are both written from it.
var Questions = []Question{
	{"find by words", ""},
	{"who calls X", "callers"},
	{"who implements X", "implementers"},
	{"what X calls", "callees"},
	{"what breaks if X or a file changes", "impact"},
	{"how A reaches B", "path"},
}

// QuestionTable is the table on one line, as the tool description carries it:
// action=question.
func QuestionTable() string {
	rows := make([]string, len(Questions))
	for i, q := range Questions {
		rows[i] = cmp.Or(q.Action, "empty") + "=" + q.Ask
	}
	return strings.Join(rows, ", ") + "."
}

// ReadRule is what an agent may take from an answer without looking again.
const ReadRule = "A shown line needs no reopening, `complete` no check or search."

// DepthRule is how an agent asks two levels of callers in one call.
const DepthRule = "Callers of the callers too: one call, callers with depth 2, no call per caller."

// BehaviourRule is how an agent searches for what code does, taught by the MCP
// instructions and `leankg query -h`: the agent's model is the semantic part.
const BehaviourRule = "For behaviour, not the question: send in English 4-8 likely names, 6-10 other words, " +
	"the doc line + signature you expect; pick rows by meaning, else retry in their naming style."
