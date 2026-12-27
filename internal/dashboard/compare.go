package dashboard

// GET calls/{id}/compare: what LeanKG answered next to a plain text search over
// the files the index covers.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

const (
	rowCap      = 200
	basisSites  = "call sites"
	basisFiles  = "files"
	sourceSaved = "recorded"
	sourceAgain = "run again"

	// The bounds of one comparison. One runs at a time per server, and it
	// stops searching at compareBudget so the answer arrives within 5 s.
	compareBudget = 4 * time.Second
	maxQuestion   = 4096
	maxWords      = 12
	maxPattern    = 256
)

type leankgSide struct {
	Found  int    `json:"found"`
	Lines  int    `json:"lines"`
	Tokens int64  `json:"tokens"`
	Source string `json:"source"`
}

type plainSide struct {
	Found   int    `json:"found"`
	Lines   int    `json:"lines"`
	Tokens  int64  `json:"tokens"`
	Pattern string `json:"pattern"`
}

type compareRow struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Text   string `json:"text"`
	Leankg bool   `json:"leankg"`
	Plain  bool   `json:"plain"`
}

type comparison struct {
	Question   string       `json:"question"`
	Leankg     leankgSide   `json:"leankg"`
	Plain      plainSide    `json:"plain"`
	Rows       []compareRow `json:"rows"`
	OnlyLeankg int          `json:"only_leankg"`
	NoiseLines int          `json:"noise_lines"`
	Truncated  bool         `json:"truncated"`
	Basis      string       `json:"basis"`
}

func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	rc, _, ok := s.view(w, r)
	if !ok {
		return
	}
	if foreignPage(r) {
		httpx.WriteMessage(w, http.StatusForbidden, "cross-origin request refused")
		return
	}
	select {
	case s.comparing <- struct{}{}:
		defer func() { <-s.comparing }()
	default:
		w.Header().Set("Retry-After", "2")
		httpx.WriteMessage(w, http.StatusTooManyRequests, "busy with another comparison, try again in a few seconds")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), compareBudget)
	defer cancel()
	c, found, err := rc.st.Call(ctx, r.PathValue("id"))
	if err != nil {
		s.respond(w, nil, err)
		return
	}
	if !found || !metrics.IsLookup(c) {
		httpx.WriteMessage(w, http.StatusNotFound, "look-up not found")
		return
	}
	action, query := metrics.CallArgs(c)
	switch {
	case query == "":
		httpx.WriteMessage(w, http.StatusUnprocessableEntity, "the question was not recorded; capture level bodies records it")
		return
	case action == "callees":
		httpx.WriteMessage(w, http.StatusUnprocessableEntity, "a plain search by name cannot answer what a function calls, so there is nothing to compare")
		return
	case len(query) > maxQuestion:
		httpx.WriteMessage(w, http.StatusUnprocessableEntity, "this question is too long to compare")
		return
	}
	if s.opts.Open == nil || s.opts.Dirs == nil || !slices.Contains(s.opts.Dirs(), c.Project) {
		httpx.WriteMessage(w, http.StatusConflict, "the code of this look-up's project is not served here")
		return
	}
	code, release, err := s.opts.Open(ctx, c.Project)
	if err != nil {
		s.respond(w, nil, err)
		return
	}
	defer release()
	out, err := compareCall(ctx, code, c, action, query)
	if errors.Is(err, errNothingToSearch) {
		httpx.WriteMessage(w, http.StatusUnprocessableEntity, "there is no name in this question that a plain search can look for")
		return
	}
	if errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil {
		httpx.WriteMessage(w, http.StatusServiceUnavailable, "the comparison took too long, try again")
		return
	}
	if err != nil {
		s.respond(w, nil, err)
		return
	}
	s.remember(c.ID, out)
	respondJSON(w, http.StatusOK, out)
}

// foreignPage reports a browser request made for a page of another origin. A
// client that is no browser sends none of these headers.
func foreignPage(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return false
	case "":
		return (r.Header.Get("Origin") != "" || r.Header.Get("Referer") != "") && !sameOrigin(r)
	}
	return true
}

// remember keeps what a comparison showed, so every page reads the same
// verdict. A file that only mentions a name is not a missed place, so a file
// comparison can only confirm. It confirms a full answer only when the plain
// search found something, the recorded answer named places and none was
// missed; a new run says nothing about what was answered then.
func (s *Server) remember(id string, c comparison) {
	missed := slices.ContainsFunc(c.Rows, func(r compareRow) bool { return r.Plain && !r.Leankg })
	confirmed := !c.Truncated && c.Plain.Found > 0 && c.Leankg.Found > 0 && c.Leankg.Source == sourceSaved
	if missed && c.Basis != basisSites || !missed && !confirmed {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.compared == nil {
		s.compared = map[string]bool{}
	}
	s.compared[id] = missed
}

func compareCall(ctx context.Context, code Code, c telemetry.CallEvent, action, query string) (comparison, error) {
	out := comparison{Question: metrics.Question(action, query), Rows: []compareRow{}, Basis: basisFiles}
	if action == "callers" {
		out.Basis = basisSites
	}
	out.Leankg.Source = sourceSaved
	sites, files, cut, ok := metrics.Named(c)
	out.Leankg.Tokens = c.OutTokensPost
	if !ok {
		var err error
		if sites, files, cut, out.Leankg.Tokens, err = runAgain(ctx, code, c, action, query); err != nil {
			return out, err
		}
		out.Leankg.Source = sourceAgain
	}

	els, err := code.GraphElements(ctx)
	if err != nil {
		return out, err
	}
	covered := map[string]bool{}
	for _, e := range els {
		covered[e.FilePath] = true
	}
	name, re, short, err := plainPattern(query)
	if err != nil {
		return out, err
	}
	search, err := plainSearch(ctx, code.ProjectDir(), sortedPaths(covered), re)
	if err != nil {
		return out, err
	}
	out.Plain.Pattern, out.Plain.Lines, out.Truncated = re.String(), len(search.matches), search.truncated || cut || short
	bytes := 0
	for _, m := range search.matches {
		bytes += len(m.Path) + len(m.Text)
	}
	out.Plain.Tokens = int64(bytes / 4)

	rows := map[metrics.Place]*compareRow{}
	row := func(p metrics.Place) *compareRow {
		if rows[p] == nil {
			rows[p] = &compareRow{Path: p.Path, Line: p.Line, Text: strings.TrimSpace(search.line(p))}
		}
		return rows[p]
	}
	if out.Basis == basisSites {
		calls := newCallLines(name)
		for _, m := range search.matches {
			if calls.is(m) {
				row(metrics.Place{Path: m.Path, Line: m.Line}).Plain = true
				out.Plain.Found++
			}
		}
		out.NoiseLines = len(search.matches) - out.Plain.Found
		for _, p := range sites {
			row(p).Leankg = true
		}
		out.Leankg.Found, out.Leankg.Lines = len(sites), len(sites)
	} else {
		first := map[string]metrics.Place{}
		for _, m := range search.matches {
			if _, seen := first[m.Path]; !seen {
				first[m.Path] = metrics.Place{Path: m.Path, Line: m.Line}
				row(first[m.Path]).Plain = true
			}
		}
		out.Plain.Found = len(first)
		for _, f := range files {
			p, seen := first[f]
			if !seen {
				p = metrics.Place{Path: f}
			}
			row(p).Leankg = true
		}
		out.Leankg.Found, out.Leankg.Lines = len(files), len(files)
	}
	for _, r := range rows {
		if r.Leankg && !r.Plain {
			out.OnlyLeankg++
		}
		out.Rows = append(out.Rows, *r)
	}
	slices.SortFunc(out.Rows, func(a, b compareRow) int {
		if d := strings.Compare(a.Path, b.Path); d != 0 {
			return d
		}
		return a.Line - b.Line
	})
	if len(out.Rows) > rowCap {
		out.Rows, out.Truncated = out.Rows[:rowCap], true
	}
	return out, nil
}

// runAgain asks the recorded question of the index as it is now.
func runAgain(ctx context.Context, code Code, c telemetry.CallEvent, action, query string) ([]metrics.Place, []string, bool, int64, error) {
	ans, err := code.QueryAnswer(ctx, core.QueryRequest{Action: action, Query: query})
	if err != nil {
		return nil, nil, false, 0, err
	}
	body, err := json.Marshal(ans.Body)
	if err != nil {
		return nil, nil, false, 0, err
	}
	c.BodyRedacted, c.HitFiles = string(body), ""
	sites, files, cut, ok := metrics.Named(c)
	if !ok && len(files) == 0 {
		cut = true
	}
	return sites, files, cut, int64(len(body) / 4), nil
}

// plainPattern is what an agent would grep for: the symbol's own name, the
// file's base name, or the words of a sentence. A long sentence is searched by
// its first words only, and cut reports that.
func plainPattern(query string) (name string, re *regexp.Regexp, cut bool, err error) {
	name = query
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+2:]
	}
	if words := strings.Fields(name); len(words) > 1 {
		var alts []string
		size := 0
		for _, w := range words {
			q := regexp.QuoteMeta(w)
			if slices.Contains(alts, q) {
				continue
			}
			if len(alts) == maxWords || size+len(q) >= maxPattern {
				cut = true
				continue
			}
			alts, size = append(alts, q), size+len(q)+1
		}
		if len(alts) == 0 {
			return "", nil, false, errNothingToSearch
		}
		re, err = regexp.Compile("(?i)(" + strings.Join(alts, "|") + ")")
		return name, re, cut, err
	}
	if strings.Contains(name, "/") {
		name = strings.TrimSuffix(path.Base(name), filepath.Ext(name))
	} else {
		name = name[strings.LastIndex(name, ".")+1:]
	}
	if name == "" || len(name) > maxPattern {
		return "", nil, false, errNothingToSearch
	}
	re, err = regexp.Compile(`\b` + regexp.QuoteMeta(name) + `\b`)
	return name, re, false, err
}

var errNothingToSearch = errors.New("dashboard: no name short enough to search for")

// callLines tells the lines that call name from those that only mention it.
type callLines struct{ call, definition *regexp.Regexp }

func newCallLines(name string) callLines {
	n := regexp.QuoteMeta(name)
	return callLines{
		call: regexp.MustCompile(`\b` + n + `\s*(\[[^\]]*\])?\(`),
		// A declaration, including an interface method: a call is never
		// followed by a result type.
		definition: regexp.MustCompile(`^\s*((export|pub|public|private|static|async)\s+)*(func|def|function|fn)\s+(\([^)]*\)\s*)?` + n + `\b|^\s*` + n + `\([^()]*\)\s+[\w*\[(]`),
	}
}

func (c callLines) is(m plainMatch) bool {
	switch path.Ext(m.Path) {
	case ".md", ".mdx", ".rst", ".txt":
		return false
	}
	t := strings.TrimSpace(m.Text)
	for _, comment := range []string{"//", "#", "*", "/*", "--"} {
		if strings.HasPrefix(t, comment) {
			return false
		}
	}
	return c.call.MatchString(m.Text) && !c.definition.MatchString(m.Text)
}

func sortedPaths(covered map[string]bool) []string {
	out := make([]string, 0, len(covered))
	for p := range covered {
		if p != "" {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}
