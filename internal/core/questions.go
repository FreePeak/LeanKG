package core

import "strings"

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

// QuestionTable is the table on one line, as the tool description carries it.
func QuestionTable() string {
	rows := make([]string, len(Questions))
	for i, q := range Questions {
		action := q.Action
		switch action {
		case "":
			action = "empty action"
		case "path":
			action = "path (query=A, args.to=B)"
		}
		rows[i] = q.Ask + ": " + action
	}
	return strings.Join(rows, "; ") + "."
}

// ReadRule is what an agent may take from an answer without looking again.
const ReadRule = "A shown line needs no reopening; `complete` needs no check."
