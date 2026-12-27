package index

// callOwner returns the index of the element owning a call site inside a file:
// the element named by the enclosing definition that covers the call line,
// else the innermost element covering it (a C function wrapping the call, or
// the only candidate). Returns -1 when no element covers the line — the
// grammar tier drops such calls, since the Go engine has no file element.
func callOwner(els []indexedElem, line int, caller string) int {
	owner, ownerSpan := -1, 0
	for i := range els {
		if els[i].start > line || els[i].end < line {
			continue
		}
		span := els[i].end - els[i].start
		if caller != "" && els[i].name == caller {
			return i
		}
		if owner == -1 || span < ownerSpan {
			owner, ownerSpan = i, span
		}
	}
	return owner
}

// attributeCalls gives each call of a parsed file to the element it is in.
func attributeCalls(els []indexedElem, calls []parsedCall) {
	for i := range els {
		els[i].parsed = true
	}
	// A directory's calls are held until it is written, so an element keeps each
	// name once, with its lines.
	type called struct {
		element int
		name    string
	}
	at := map[called]int{}
	for _, c := range calls {
		i := callOwner(els, c.line, c.caller)
		// A short name is noise here too; an objc selector is exact.
		if i < 0 || els[i].lang != "objc" && len(c.callee) < minCallNameLen {
			continue
		}
		k := called{i, c.callee}
		n, ok := at[k]
		if !ok {
			n = len(els[i].calls)
			at[k] = n
			els[i].calls = append(els[i].calls, elemCall{name: c.callee})
		}
		els[i].calls[n].lines = append(els[i].calls[n].lines, int32(c.line))
	}
}
