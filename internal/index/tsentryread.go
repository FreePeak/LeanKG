package index

// The entry points of the index: the records of the files, joined.

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// EntryPoint is one registration of a handler.
type EntryPoint struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	File  string `json:"file"`
	Line  int    `json:"line"`
	// Handler is the qualified name of the handler; of an inline one, the
	// definition around it, "" at the top of a file.
	Handler string `json:"handler,omitempty"`
	Inline  bool   `json:"inline,omitempty"`
	// HandlerFile and HandlerLine are set when the handler is given elsewhere
	// than the label.
	HandlerFile string `json:"handler_file,omitempty"`
	HandlerLine int    `json:"handler_line,omitempty"`
	// Open says why the handler is not known; Unresolved that a part of the
	// label stands as it is written.
	Open       string `json:"handler_unresolved,omitempty"`
	Unresolved bool   `json:"label_unresolved,omitempty"`
}

// EntryReport is the entry points and what was not read for them.
type EntryReport struct {
	Points   []EntryPoint
	NotRead  []string // frameworks that the files import and that are not read
	Unproven int      // calls like a route whose receiver no import proves
	Mounted  bool     // a router of another file is mounted: its prefix is not joined
	Failed   int      // files whose registrations were not read to their end
	Timers   int      // intervals not proven to last as long as the process
	Seen     []string // forms seen outside tests and not read
}

// ReadEntryPoints joins the records of the files that have holds. read gives
// the source of a file, for the constants that a label names.
func ReadEntryPoints(ctx context.Context, kv store.KV, have map[string]bool, read func(string) ([]byte, bool), isTest func(string) bool) (EntryReport, error) {
	var out EntryReport
	stored, _, err := kv.KVGet(ctx, rootKVNamespace, tsEntryKVKey)
	if err != nil {
		return out, err
	}
	records := map[string]entryRecord{}
	type handle struct {
		entryFact
		file string
	}
	handles := map[string][]handle{} // by endpoint name
	var keys []string                // the files, in the order of the lines: sorted
	for _, line := range splitLines(stored) {
		file, v, _ := strings.Cut(line, "\t")
		if !have[file] {
			continue
		}
		var r entryRecord
		if json.Unmarshal([]byte(v), &r) != nil {
			continue
		}
		keys = append(keys, file)
		records[file] = r
		for _, h := range r.Handles {
			handles[h.Endpoint] = append(handles[h.Endpoint], handle{h, file})
		}
		for _, u := range r.Unread {
			if !slices.Contains(out.NotRead, u) {
				out.NotRead = append(out.NotRead, u)
			}
		}
		out.Unproven += r.Unproven
		if !isTest(file) {
			out.Timers += r.Timers
			for _, form := range r.Seen {
				if !slices.Contains(out.Seen, form) {
					out.Seen = append(out.Seen, form)
				}
			}
		}
		out.Mounted = out.Mounted || r.Mounted
		if r.Failed {
			out.Failed++
		}
	}
	slices.Sort(out.NotRead)
	slices.Sort(out.Seen)
	constants := map[string]map[string]string{}
	lookup := func(part entryPart) (string, bool) {
		of, ok := constants[part.File]
		if !ok {
			of = map[string]string{}
			if src, ok := read(part.File); ok {
				jsx, typed := scriptFlags(part.Lang)
				of = jsts.Constants(src, jsx, typed)
			}
			constants[part.File] = of
		}
		v, ok := of[part.Key]
		return v, ok
	}
	// What a subclass passes to a class that registers by it is an entry.
	classes := map[string][]classFact{}
	for _, r := range records {
		for _, c := range r.Classes {
			classes[c.QN] = append(classes[c.QN], c)
		}
	}
	for file, r := range records {
		for _, s := range r.Supers {
			for _, c := range classes[s.Base] {
				if c.Place > len(s.Args) || s.Args[c.Place-1].Text+s.Args[c.Place-1].Name == "" && s.Args[c.Place-1].Sub == nil {
					continue
				}
				r.Entries = append(r.Entries, entryFact{Kind: c.Kind, Line: s.Line, Handler: s.Class, Via: s.Base,
					Parts: append(slices.Clip(c.Prefix), s.Args[c.Place-1])})
			}
		}
		records[file] = r
	}
	// A registrar that is called somewhere has its calls as its entries.
	// A caller whose name is not proven is no entry of its own: the row of the
	// registrar stays for all of them.
	unproven := func(f entryFact) bool {
		if f.Via == "" || f.Registrar != "" {
			return false
		}
		return slices.ContainsFunc(f.Parts, func(part entryPart) bool {
			open := false
			render(part, lookup, &open)
			return open && part.local()
		})
	}
	called, loose := map[string]bool{}, map[string]bool{}
	for file, r := range records {
		for _, f := range r.Entries {
			switch {
			case f.Via == "" || isTest(file):
			case unproven(f):
				loose[f.Via] = true
			default:
				called[f.Via] = true
			}
		}
	}
	// The words of each command that a map of handlers covers.
	covered := map[string]bool{}
	for file, r := range records {
		for _, f := range r.Entries {
			if f.Lazy && !isTest(file) {
				covered[commandWords(f.Parts)] = true
			}
		}
	}
	for _, file := range keys {
		for _, f := range records[file].Entries {
			if f.Registrar != "" && called[f.Registrar] && !loose[f.Registrar] || unproven(f) {
				continue
			}
			// A declaration without a handler repeats the command of the map.
			if !f.Lazy && f.Kind == EntryCommand && f.Open == noHandler && covered[commandWords(f.Parts)] {
				continue
			}
			p := EntryPoint{Kind: f.Kind, File: file, Line: f.Line, Handler: f.Handler, Inline: f.Inline, Open: f.Open}
			var parts []string
			for _, part := range f.Parts {
				v := render(part, lookup, &p.Unresolved)
				if v != "" {
					parts = append(parts, part.Pre+v+part.Suf)
				}
			}
			p.Label = label(f, parts)
			if f.Action != 0 {
				p.HandlerFile, p.HandlerLine = file, f.Action
			}
			if f.Endpoint != "" {
				var match []handle
				for _, h := range handles[f.Endpoint] {
					// What a test gives handles nothing outside the tests.
					if (h.Group == f.Group || f.Group == "" || h.Group == "") && (isTest(file) || !isTest(h.file)) {
						match = append(match, h)
					}
				}
				if len(match) == 1 {
					h := match[0]
					p.Handler, p.Inline, p.Open = h.Handler, h.Inline, h.Open
					p.HandlerFile, p.HandlerLine = h.file, h.Line
				} else if len(match) == 0 {
					p.Open = "no handler found"
				} else {
					p.Open = "more than one handler of this name"
				}
			}
			out.Points = append(out.Points, p)
		}
	}
	slices.SortStableFunc(out.Points, func(a, b EntryPoint) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Label, b.Label), cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	out.Points = slices.Compact(out.Points)
	return out, nil
}

// commandWords are the parts of a command as written.
func commandWords(parts []entryPart) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.Text + p.Name
	}
	return strings.Join(out, " ")
}

// render is the text of one part of a label. A constant that the repository does
// not hold stays as written and sets open.
func render(part entryPart, lookup func(entryPart) (string, bool), open *bool) string {
	switch {
	case part.Sub != nil:
		var b strings.Builder
		for _, s := range part.Sub {
			b.WriteString(render(s, lookup, open))
		}
		return b.String()
	case part.Name == "":
		return part.Text
	}
	if v, ok := lookup(part); ok {
		return v
	}
	*open = true
	if part.Tmpl {
		return "${" + part.Name + "}"
	}
	return "{" + part.Name + "}"
}

// label is the words of an entry point. A path is its parts joined by one slash
// each.
func label(f entryFact, parts []string) string {
	if f.Kind == EntryHTTP {
		var path []string
		for _, p := range parts {
			if p = strings.Trim(p, "/"); p != "" {
				path = append(path, p)
			}
		}
		return f.Verb + " /" + strings.Join(path, "/")
	}
	if f.Verb != "" {
		parts = append([]string{f.Verb}, parts...)
	}
	return strings.Join(parts, " ")
}
