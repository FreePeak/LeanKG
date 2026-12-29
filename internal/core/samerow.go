package core

import "github.com/FreePeak/LeanKG/internal/index"

// A certain row names a declaration and a line. Another use on that line is
// still open, and an answer that dropped it must not pass as complete. This
// file is the one rule of which use a row says already.

// scriptUse is where a row of a script file uses the name asked: the line and
// the element holding the use.
type scriptUse struct {
	file string
	line int
	in   string
}

// said reports that u is the use of a row: it resolved to a target of the row,
// in the declaration and on the line of the row. An open use never is.
func (a *scriptAsk) said(file string, u index.TSUse) bool {
	return a.wanted[u.Target] && a.attributed[scriptUse{file, u.Line, u.Source}]
}

// goRows is what the rows say of Go uses. An edge has no column, so of the uses
// of one name on a line it answers for one method call, or for all that are
// spelled alike without a receiver, which resolve alike.
type goRows struct {
	at    map[useKey]bool
	first map[useKey]string // the spelling of the use a key answered for
}

func newGoRows(at map[useKey]bool) goRows { return goRows{at, map[useKey]string{}} }

// said reports that a row says u. It is asked once of each use.
func (r goRows) said(file string, u index.GoUse) bool {
	k := useKey{file, u.Line, u.Name}
	if !r.at[k] {
		return false
	}
	spelled := "" // a method call, which another receiver may run elsewhere
	if !u.Method {
		spelled = "." + u.Import
	}
	first, again := r.first[k]
	if !again {
		r.first[k] = spelled
		return true
	}
	return spelled != "" && spelled == first
}
