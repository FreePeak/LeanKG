package index

import (
	"path"
	"regexp"
	"strings"

	"github.com/FreePeak/LeanKG/internal/mdmeta"
	"github.com/FreePeak/LeanKG/internal/store"
)

// documentsRelType is the edge a markdown section draws to the indexed file it
// links to. It is not a call edge: callEdgeTypes never carries it.
const documentsRelType = "documents"

// mdLinkRE matches the inline markdown link [text](target), with an optional
// quoted title. Image links match too; they resolve only to indexed files.
var mdLinkRE = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

// DocSection is one markdown section: the element qn owning the 1-based
// inclusive line range Start..End.
type DocSection struct {
	QN         string
	Start, End int
}

// DocLinkSeed is one link found in a markdown file: the section it sits in, the
// root-relative paths it may point to (first indexed one wins), and its line.
type DocLinkSeed struct {
	Source  string
	Targets []string
	Line    int
}

// DocLinkSeeds returns the relative markdown links ([x](path)) and wiki links
// ([[target]]) of the file rel, each attributed to the innermost section that
// contains its line. External URLs, anchor-only links and absolute paths are
// skipped, as is anything inside a fenced code block (the same toggle
// docindex.parseSections uses for headings). Wiki targets resolve against the file's directory, with ".md"
// appended when the target has no extension.
func DocLinkSeeds(rel string, lines []string, secs []DocSection) []DocLinkSeed {
	dir := path.Dir(rel)
	var out []DocLinkSeed
	fenced := false
	for i, line := range lines {
		n := i + 1
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		src := sectionAt(secs, n)
		if src == "" {
			continue
		}
		for _, m := range mdLinkRE.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "/") {
				continue
			}
			if j := strings.IndexAny(target, "#?"); j >= 0 {
				target = target[:j]
			}
			if target == "" {
				continue
			}
			out = append(out, DocLinkSeed{Source: src, Targets: []string{path.Clean(path.Join(dir, target))}, Line: n})
		}
		for _, t := range mdmeta.WikiLinks(line) {
			base := path.Join(dir, t)
			targets := []string{base}
			if path.Ext(base) == "" {
				targets = append(targets, base+".md")
			}
			out = append(out, DocLinkSeed{Source: src, Targets: targets, Line: n})
		}
	}
	return out
}

// DocLinkEdges turns link seeds into documents edges from a section to the
// first of its targets that is an indexed file (known). A seed with no indexed
// target produces no edge, and each (section, file) pair is written once.
func DocLinkEdges(seeds []DocLinkSeed, known map[string]bool) []store.Relationship {
	seen := map[[2]string]bool{}
	var out []store.Relationship
	for _, s := range seeds {
		for _, t := range s.Targets {
			if !known[t] {
				continue
			}
			key := [2]string{s.Source, t}
			if !seen[key] {
				seen[key] = true
				out = append(out, store.Relationship{
					Source: s.Source, Target: t, RelType: documentsRelType, Confidence: 1.0,
					Metadata: map[string]any{"line": s.Line},
				})
			}
			break
		}
	}
	return out
}

// sectionAt returns the qualified name of the innermost section containing
// line n, or "" when no section does.
func sectionAt(secs []DocSection, n int) string {
	best := -1
	for i, s := range secs {
		if s.Start <= n && n <= s.End && (best < 0 || s.Start > secs[best].Start) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return secs[best].QN
}

// indexedSections maps the markdown elements of a file to DocSections.
func indexedSections(els []indexedElem) []DocSection {
	out := make([]DocSection, len(els))
	for i, e := range els {
		out[i] = DocSection{QN: e.qn, Start: e.start, End: e.end}
	}
	return out
}
