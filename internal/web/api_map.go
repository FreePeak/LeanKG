package web

// GET /api/graph/map: one function, its callers on the left and its callees on
// the right. Every edge comes from the core callers and callees answers, so the
// map and an agent's answer cannot disagree.

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
)

const (
	mapNodeCap  = 60  // drawn; the rest are folded per level
	mapWalkCap  = 200 // walked per side before the map is marked truncated
	mapMaxDepth = 3
)

type mapNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Level      int    `json:"level"` // negative: callers, positive: callees
	EntryPoint bool   `json:"entry_point"`
	Test       bool   `json:"test"`
}

type mapEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type mapFold struct {
	Level  int `json:"level"`
	Hidden int `json:"hidden"`
}

type mapFile struct {
	Path     string `json:"path"`
	Relation string `json:"relation"`
}

type mapReach struct {
	Functions   int       `json:"functions"`
	EntryPoints int       `json:"entry_points"`
	Files       []mapFile `json:"files"`
}

type mapFocus struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

type callMap struct {
	Focus       mapFocus  `json:"focus"`
	Depth       int       `json:"depth"`
	Nodes       []mapNode `json:"nodes"`
	Edges       []mapEdge `json:"edges"`
	Folded      []mapFold `json:"folded"`
	Reach       mapReach  `json:"reach"`
	Unresolved  int       `json:"unresolved"`
	TestsHidden int       `json:"tests_hidden"`
	Truncated   bool      `json:"truncated"`
}

type mapWalk struct {
	engine *core.Engine
	find   func(context.Context, string) (core.Element, bool, error) // element by qualified name
	tests  bool
	nodes  map[string]*mapNode
	edges  map[mapEdge]bool
	hidden map[string]bool // test functions left out
	// answers caches one relation answer per action and symbol.
	answers map[[2]string]map[string]any
	cut     bool
}

// ask is one callers or callees answer for symbol.
func (m *mapWalk) ask(ctx context.Context, action, symbol string) (map[string]any, error) {
	key := [2]string{action, symbol}
	if a, ok := m.answers[key]; ok {
		return a, nil
	}
	a, err := m.engine.Query(ctx, core.QueryRequest{Action: action, Query: symbol, Limit: mapWalkCap})
	if err != nil {
		return nil, err
	}
	m.answers[key] = a
	return a, nil
}

// side walks depth steps from the start symbols; sign -1 follows callers, 1
// callees.
func (m *mapWalk) side(ctx context.Context, start []string, action string, sign, depth int) error {
	walked := 0
	frontier := start
	for d := 1; d <= depth && len(frontier) > 0; d++ {
		var next []string
		for _, qn := range frontier {
			a, err := m.ask(ctx, action, qn)
			if err != nil {
				return err
			}
			if t, ok := a[action+"_truncated"].(bool); ok && t {
				m.cut = true
			}
			names, _ := a[action].([]string)
			for _, n := range names {
				el, ok, err := m.find(ctx, n)
				if err != nil {
					return err
				}
				if !ok || n == qn {
					continue
				}
				test := core.IsTestPath(el.FilePath)
				if test && !m.tests {
					m.hidden[n] = true
					continue
				}
				if _, seen := m.nodes[n]; !seen {
					if walked == mapWalkCap {
						m.cut = true
						continue
					}
					walked++
					m.nodes[n] = &mapNode{ID: n, Name: el.Name, Path: el.FilePath, Line: el.LineStart, Level: sign * d, Test: test}
					next = append(next, n)
				}
				if sign < 0 {
					m.edges[mapEdge{From: n, To: qn}] = true
				} else {
					m.edges[mapEdge{From: qn, To: n}] = true
				}
			}
		}
		frontier = next
	}
	return nil
}

// result marks entry points, sums the reach and folds what does not fit.
func (m *mapWalk) result(ctx context.Context, focus string, depth int) (callMap, error) {
	all := make([]*mapNode, 0, len(m.nodes))
	for _, n := range m.nodes {
		all = append(all, n)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if x, y := max(a.Level, -a.Level), max(b.Level, -b.Level); x != y {
			return x < y
		}
		if a.Test != b.Test {
			return b.Test
		}
		return a.ID < b.ID
	})
	f := m.nodes[focus]
	out := callMap{
		Focus: mapFocus{ID: f.ID, Name: f.Name, Path: f.Path, Line: f.Line}, Depth: depth,
		Nodes: []mapNode{}, Edges: []mapEdge{}, Folded: []mapFold{}, Reach: mapReach{Files: []mapFile{}},
		TestsHidden: len(m.hidden), Truncated: m.cut,
	}
	relation := map[string]string{}
	folded := map[int]int{}
	kept := map[string]bool{}
	for _, n := range all {
		if n.Level <= 0 {
			// main starts a program; a caller nothing calls starts a path.
			n.EntryPoint = n.Name == "main"
			if n.Level < 0 && !n.EntryPoint {
				a, err := m.ask(ctx, "callers", n.ID)
				if err != nil {
					return callMap{}, err
				}
				callers, _ := a["callers"].([]string)
				n.EntryPoint = len(callers) == 0
			}
		}
		switch {
		case n.Level < 0:
			out.Reach.Functions++
			if n.EntryPoint {
				out.Reach.EntryPoints++
			}
			relation[n.Path] = "calls it"
		case n.Level > 0 && relation[n.Path] == "":
			relation[n.Path] = "called by it"
		}
		if len(out.Nodes) < mapNodeCap {
			out.Nodes = append(out.Nodes, *n)
			kept[n.ID] = true
		} else {
			folded[n.Level]++
		}
	}
	for level, hidden := range folded {
		out.Folded = append(out.Folded, mapFold{Level: level, Hidden: hidden})
	}
	sort.Slice(out.Folded, func(i, j int) bool { return out.Folded[i].Level < out.Folded[j].Level })
	for path, rel := range relation {
		out.Reach.Files = append(out.Reach.Files, mapFile{Path: path, Relation: rel})
	}
	sort.Slice(out.Reach.Files, func(i, j int) bool { return out.Reach.Files[i].Path < out.Reach.Files[j].Path })
	for e := range m.edges {
		if kept[e.From] && kept[e.To] {
			out.Edges = append(out.Edges, e)
		}
	}
	sort.Slice(out.Edges, func(i, j int) bool {
		a, b := out.Edges[i], out.Edges[j]
		return a.From < b.From || a.From == b.From && a.To < b.To
	})
	return out, nil
}

func (h *apiH) graphMap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	symbol := q.Get("symbol")
	depth := 1
	if v := q.Get("depth"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > mapMaxDepth {
			respondEnvelope(w, http.StatusBadRequest, failEnvelope("depth must be 1, 2 or 3"))
			return
		}
		depth = n
	}
	if symbol == "" {
		respondEnvelope(w, http.StatusBadRequest, failEnvelope("symbol is required"))
		return
	}
	m := h.newWalk(q.Get("tests") == "1")
	first, err := m.ask(ctx, "callers", symbol)
	if err != nil {
		respondErr(w, err)
		return
	}
	focus := symbol
	el, found, err := m.find(ctx, focus)
	if err != nil {
		respondErr(w, err)
		return
	}
	if !found {
		// A bare name: the seed with the most callers.
		seeds, _ := first["seeds"].([]string)
		counts, _ := first["seed_counts"].(map[string]int)
		focus = ""
		for _, s := range seeds {
			seed, ok, err := m.find(ctx, s)
			if err != nil {
				respondErr(w, err)
				return
			}
			if ok && (focus == "" || counts[s] > counts[focus]) {
				focus, el = s, seed
			}
		}
	}
	if resolved, _ := first["resolved"].(bool); !resolved || focus == "" {
		names, _ := first["did_you_mean"].([]string)
		msg := "no indexed symbol is called " + strconv.Quote(symbol)
		if len(names) > 0 {
			msg += "; did you mean " + strings.Join(names, ", ") + "?"
		}
		respondEnvelope(w, http.StatusNotFound, failEnvelope(msg))
		return
	}
	m.nodes[focus] = &mapNode{ID: focus, Name: el.Name, Path: el.FilePath, Line: el.LineStart, Test: core.IsTestPath(el.FilePath)}
	for _, side := range []struct {
		action string
		sign   int
	}{{"callers", -1}, {"callees", 1}} {
		if err := m.side(ctx, []string{focus}, side.action, side.sign, depth); err != nil {
			respondErr(w, err)
			return
		}
	}
	out, err := m.result(ctx, focus, depth)
	if err != nil {
		respondErr(w, err)
		return
	}
	a, err := m.ask(ctx, "callers", focus)
	if err != nil {
		respondErr(w, err)
		return
	}
	out.Unresolved, _ = a["uncertain_sites"].(int)
	respondEnvelope(w, http.StatusOK, okEnvelope(out))
}

func (h *apiH) newWalk(tests bool) *mapWalk {
	return &mapWalk{engine: h.engine, find: h.engine.ElementLookup(), tests: tests, nodes: map[string]*mapNode{},
		edges: map[mapEdge]bool{}, hidden: map[string]bool{}, answers: map[[2]string]map[string]any{}}
}

type fileHit struct {
	QualifiedName string `json:"qualified_name"`
	Depth         int    `json:"depth"`
}

type fileImpact struct {
	Impact      []fileHit `json:"impact"`
	TestsHidden int       `json:"tests_hidden"`
	Truncated   bool      `json:"truncated"`
}

// fileImpactDepth matches the impact verb's default.
const fileImpactDepth = 2

// graphFile is GET /api/graph/file: what depends on a file, as the callers of
// its functions. The impact verb takes a symbol, so it cannot answer for one.
func (h *apiH) graphFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	path := r.URL.Query().Get("path")
	if path == "" {
		respondEnvelope(w, http.StatusBadRequest, failEnvelope("path is required"))
		return
	}
	els, err := h.engine.ElementsInFile(ctx, path)
	if err != nil {
		respondErr(w, err)
		return
	}
	if len(els) == 0 {
		respondEnvelope(w, http.StatusNotFound, failEnvelope("no indexed file is at "+strconv.Quote(path)))
		return
	}
	m := h.newWalk(false)
	var start []string
	for _, el := range els {
		if el.ElementType == "function" || el.ElementType == "method" {
			start = append(start, el.QualifiedName)
			m.nodes[el.QualifiedName] = &mapNode{ID: el.QualifiedName}
		}
	}
	// The walk is capped, so which callers it reaches follows the start order.
	sort.Strings(start)
	if err := m.side(ctx, start, "callers", -1, fileImpactDepth); err != nil {
		respondErr(w, err)
		return
	}
	out := fileImpact{Impact: []fileHit{}, TestsHidden: len(m.hidden), Truncated: m.cut}
	for id, n := range m.nodes {
		if n.Level != 0 {
			out.Impact = append(out.Impact, fileHit{QualifiedName: id, Depth: -n.Level})
		}
	}
	sort.Slice(out.Impact, func(i, j int) bool {
		a, b := out.Impact[i], out.Impact[j]
		return a.Depth < b.Depth || a.Depth == b.Depth && a.QualifiedName < b.QualifiedName
	})
	respondEnvelope(w, http.StatusOK, okEnvelope(out))
}
