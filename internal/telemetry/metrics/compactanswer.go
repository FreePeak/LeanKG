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
	// "<file>:<line>[,<line>] ...": a hit, a relation row or a possible site.
	compactRow = regexp.MustCompile(`^([^ ]+?):(\d+(?:,\d+)*)(?: (.*))?$`)
	// A relation row of a symbol whose lines are unknown: "<file> ... d<n>".
	compactUnlined = regexp.MustCompile(`^([^ :]+\.\w+) .+ d\d+`)
	compactFooter  = regexp.MustCompile(`^-- (callers|callees|impact|context) of .*?: (.*)$`)
	compactTotal   = regexp.MustCompile(`^(?:at least )?(\d+)`)
	compactForAll  = regexp.MustCompile(`(?:limit=|--limit )(\d+) for all`)
	compactMany    = regexp.MustCompile(`^ambiguous: (\d+) symbols match `)
)

// state reads a state line, "<words>[; detail]; index <state>".
func (a *answer) state(s string) {
	words, index := s, ""
	if i := strings.LastIndex(s, "; index "); i >= 0 {
		words, index = s[:i], s[i+len("; index "):]
	}
	words, _, _ = strings.Cut(words, ";")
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
	out := a
	var rows []row
	var verb string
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
			said := m[2]
			if n := compactTotal.FindStringSubmatch(said); n != nil {
				count, _ := strconv.Atoi(n[1])
				total += count
			}
			if n := compactForAll.FindStringSubmatch(said); n != nil {
				count, _ := strconv.Atoi(n[1])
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
		case strings.HasPrefix(line, "uncommitted: "):
			other = true
		default:
			if m := compactRow.FindStringSubmatch(line); m != nil {
				if strings.HasPrefix(m[3], "possible | ") {
					out.open = true
					continue
				}
				r := row{file: m[1]}
				for _, n := range strings.Split(m[2], ",") {
					at, _ := strconv.Atoi(n)
					r.lines = append(r.lines, at)
				}
				out.stale = out.stale || strings.Contains(m[3], "(file changed)")
				rows = append(rows, r)
			} else if m := compactUnlined.FindStringSubmatch(line); m != nil {
				rows = append(rows, row{file: m[1]})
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
		switch verb {
		case "callees":
			out.unit = "callees"
		case "callers":
			// A callers line is a call site; the others are declarations.
			for _, r := range rows {
				for _, at := range r.lines {
					out.sites = append(out.sites, Place{Path: r.file, Line: at})
				}
			}
			out.count, out.unit = max(len(out.sites), allLines), "call sites"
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
