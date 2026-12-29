package metrics

// The reader of the compact answer, the default of the MCP query tool. It is
// the only one: internal/core/compact.go writes that form, and compact_test.go
// holds this reader to the engine's own output.

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

var (
	// "<file>:<line>[,<line>] ...": a hit, a relation row or a possible site. An
	// impact row of the file of the row before it has no "<file>".
	compactRow = regexp.MustCompile(`^((?:[^ :][^:]*)?):(\d+(?:,\d+)*)(?: (.*))?$`)
	// A relation row of a symbol whose lines are unknown: "<file> <symbol>",
	// then the relation and the depth, each left out of an impact row when it is
	// calls and 1.
	compactUnlined = regexp.MustCompile(`^([^ :]+\.\w+) (?:.+ d\d+|[^ ]+(?: [a-z_\-]+)?(?: \?\w+)?(?: \(file changed\))?$)`)
	// What a search says under a row: a body line of it, or what it calls.
	compactUnder = regexp.MustCompile(`^  (?::\d+ \| |calls: )`)
	// The lines of the asked symbol that call a callee, at the end of its row.
	compactCalls = regexp.MustCompile(` @(\d+(?:,\d+)*)$`)
	// What follows the lines of a possible site, with the declaration they are
	// in or without it.
	compactSite   = regexp.MustCompile(`^(?:[^|]* )?possible \| `)
	compactFooter = regexp.MustCompile(`^-- (callers|callees|impact|implementers|context|path) of (.*?): (.*)$`)
	compactTotal  = regexp.MustCompile(`^(?:at least )?(\d+)`)
	compactForAll = regexp.MustCompile(`(?:limit=|--limit )(\d+) for all`)
	// The limit that lists all counts the possible sites too.
	compactPossible = regexp.MustCompile(`possible>?=(\d+)`)
	compactMany     = regexp.MustCompile(`^ambiguous: (?:at least )?(\d+) symbols match `)
)

// state reads a state line, "<words>[; detail]; index <state>".
func (a *answer) state(s string) {
	words, index := s, ""
	if i := strings.LastIndex(s, "; index "); i >= 0 {
		words, index = s[:i], s[i+len("; index "):]
	}
	fresh := strings.HasPrefix(index, "fresh")
	a.stale = a.stale || !fresh
	a.incomplete = a.incomplete || strings.Contains(words, "cut")
	// Beside an index that is not fresh, "not verified" says only that.
	a.open = a.open || strings.Contains(words, "possible") || fresh && strings.Contains(words, "not verified")
}

// readCompact adds what a compact answer says to a. It returns a unchanged for
// any other body, and for one cut at the capture cap.
func readCompact(a answer, action, body string) answer {
	if strings.HasSuffix(body, telemetry.CapMarker) {
		return a
	}
	type row struct {
		file  string
		lines []int
	}
	numbers := func(list string) (lines []int) {
		for _, n := range strings.Split(list, ",") {
			at, _ := strconv.Atoi(n)
			lines = append(lines, at)
		}
		return lines
	}
	out := a
	var rows []row
	var verb, path string
	var calls []int // the call lines of the callee rows of the symbol being read
	var notFound, other bool
	total, allLines := 0, 0
	for line := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
		if m := compactMany.FindStringSubmatch(line); m != nil {
			// Candidates are no answer yet: the agent has to ask again.
			out.count, _ = strconv.Atoi(m[1])
			out.known, out.incomplete, out.ambiguous, out.unit = true, true, true, "candidates"
			return out
		}
		if rest, ok := strings.CutPrefix(line, "-- not found: "); ok {
			notFound = true
			if i := strings.LastIndex(rest, "; index "); i >= 0 {
				out.stale = !strings.HasPrefix(rest[i:], "; index fresh")
			}
			continue
		}
		if m := compactFooter.FindStringSubmatch(line); m != nil {
			verb = m[1]
			said := m[3]
			// A callees footer names the symbol whose lines made the calls.
			if seed, _, ok := strings.Cut(m[2], "::"); ok {
				for _, at := range calls {
					out.sites = append(out.sites, Place{Path: seed, Line: at})
				}
			}
			calls = nil
			if n := compactTotal.FindStringSubmatch(said); n != nil {
				count, _ := strconv.Atoi(n[1])
				total += count
			}
			if n := compactForAll.FindStringSubmatch(said); n != nil {
				count, _ := strconv.Atoi(n[1])
				if p := compactPossible.FindStringSubmatch(said); p != nil {
					open, _ := strconv.Atoi(p[1])
					count -= open
				}
				allLines += count
			}
			out.state(said)
			continue
		}
		switch {
		case strings.HasPrefix(line, "-- low confidence"), strings.HasPrefix(line, "-- project "),
			strings.HasPrefix(line, "-- nothing is indexed"):
		case strings.HasPrefix(line, "-- ") && strings.Contains(line, "; index "):
			out.state(line[len("-- "):])
		case compactUnder.MatchString(line): // a line under a search row is no row
		case strings.HasPrefix(line, "uncommitted: "):
			other = true
		default:
			if m := compactRow.FindStringSubmatch(line); m != nil {
				if compactSite.MatchString(m[3]) {
					out.open = true
					continue
				}
				if m[1] != "" {
					path = m[1]
				} else if path == "" {
					other = true
					continue
				}
				r := row{file: path, lines: numbers(m[2])}
				if at := compactCalls.FindStringSubmatch(m[3]); at != nil {
					calls = append(calls, numbers(at[1])...)
				}
				out.stale = out.stale || strings.Contains(m[3], "(file changed)")
				rows = append(rows, r)
			} else if m := compactUnlined.FindStringSubmatch(line); m != nil {
				path = m[1]
				rows = append(rows, row{file: path})
			} else {
				other = true
			}
		}
	}

	switch {
	case notFound:
		out.known, out.count = true, 0
		out.unresolved = action == "context" || action == "callers" || action == "callees" || action == "impact"
		if action == "callers" || action == "callees" {
			out.unit = "call sites"
		}
		return out
	case verb == "context":
		// As for a JSON context answer, it lists no results to count.
		out.count = max(a.count, -1)
		out.known = out.incomplete || out.open
		return out
	case verb != "":
		out.relation = len(rows) > 0
		out.count, out.unit = total, "results"
		if verb == "callers" {
			// A callers line is a call site; the others are declarations.
			for _, r := range rows {
				for _, at := range r.lines {
					out.sites = append(out.sites, Place{Path: r.file, Line: at})
				}
			}
		}
		if verb != "impact" {
			// A cut answer lists fewer sites than its state line counts.
			out.count, out.unit = max(len(out.sites), allLines, total), "call sites"
		}
	case len(rows) == 0 || other || action == "callers" || action == "callees" || action == "impact":
		return a // not a compact answer
	default:
		out.count, out.unit = len(rows), "results"
	}
	out.known = true
	for _, r := range rows {
		out.files = append(out.files, r.file)
	}
	slices.Sort(out.files)
	out.files = slices.Compact(out.files)
	return out
}
