package core

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// enclosingName is the name of the outermost function or method that qn is
// declared inside, "" for one declared by the module or a class.
func enclosingName(ctx context.Context, reads qnReads, qn string) (string, error) {
	el, ok, err := elementByQN(ctx, reads, qn)
	if err != nil || !ok || el.ElementType == "file" {
		return "", err
	}
	els, err := inFile(ctx, reads.heads, el.FilePath, reads.ElementsInFile)
	if err != nil {
		return "", err
	}
	name, from, to := "", el.LineStart, el.LineEnd
	for _, o := range els {
		// A wider range only: two of one range do not say which holds which.
		if (o.ElementType == "function" || o.ElementType == "method") &&
			o.LineStart <= from && to <= o.LineEnd && (o.LineStart < from || to < o.LineEnd) {
			from, to = o.LineStart, o.LineEnd
			name = strings.TrimPrefix(o.QualifiedName, el.FilePath+"::")
		}
	}
	return name, nil
}

// enclosingNames is enclosingName of those of qns that have one.
func (e *Engine) enclosingNames(ctx context.Context, qns []string) (map[string]string, error) {
	reads, out := e.graphReads(), map[string]string{}
	for _, qn := range qns {
		name, err := enclosingName(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		if name != "" {
			out[qn] = name
		}
	}
	return out, nil
}

// outerName is the name a row lists el under: its own, after "outer > " when a
// function declares it.
func outerName(ctx context.Context, reads qnReads, file, qn string) (string, error) {
	outer, err := enclosingName(ctx, reads, qn)
	name := strings.TrimPrefix(qn, file+"::")
	if outer != "" {
		name = outer + " > " + name
	}
	return name, err
}

// declaredAround is the name of the innermost function or method of file around
// line, "" when no one is: two of one range do not say which the line is in.
func declaredAround(ctx context.Context, reads qnReads, file string, line int) (string, error) {
	els, err := inFile(ctx, reads.heads, file, reads.ElementsInFile)
	if err != nil {
		return "", err
	}
	qn, size, tied := "", 0, false
	for _, o := range els {
		if o.ElementType != "function" && o.ElementType != "method" && o.ElementType != "constructor" ||
			o.LineStart > line || line > o.LineEnd {
			continue
		}
		switch n := o.LineEnd - o.LineStart; {
		case qn == "" || n < size:
			qn, size, tied = o.QualifiedName, n, false
		case n == size && o.QualifiedName != qn:
			tied = true
		}
	}
	if qn == "" || tied {
		return "", nil
	}
	return outerName(ctx, reads, file, qn)
}

// asIndexed reports whether a file still has the lines the index read: what is
// found by line number holds only then.
func (e *Engine) asIndexed(ctx context.Context) (func(file string) bool, error) {
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	unchanged, byPath := e.unchanged(ctx), map[string]store.FileRecord{}
	for _, f := range records {
		byPath[f.Path] = f
	}
	return func(file string) bool {
		f, ok := byPath[file]
		return ok && unchanged(f)
	}, nil
}

// moduleText ends the name of a row whose use is in a script module's own text.
const moduleText = "::(module)"

// nameHolders gives each such row the module's variable around its lines, where
// the parsed file is certain of one. The row keeps its symbol, which the rest
// of the answer knows it by.
func (e *Engine) nameHolders(ctx context.Context, res *Relations) error {
	var asIndexed func(string) bool
	parsed := map[string]*jsts.File{}
	for i := range res.Rows {
		r := &res.Rows[i]
		if r.Symbol != r.File+moduleText || !index.IsScriptPath(r.File) {
			continue
		}
		if asIndexed == nil {
			var err error
			if asIndexed, err = e.asIndexed(ctx); err != nil {
				return err
			}
		}
		f, ok := parsed[r.File]
		if !ok && asIndexed(r.File) {
			if src, err := e.readFile(r.File); err == nil {
				jsx, typed := index.ScriptFlags(r.File)
				f = jsts.Parse(src, jsx, typed)
			}
			parsed[r.File] = f
		}
		if f != nil {
			lines := r.Lines
			if r.uncut != nil {
				lines = r.uncut
			}
			r.holder = f.Holder(lines)
		}
	}
	return nil
}

// namePossible names the declaration of each possible site of res.
func (e *Engine) namePossible(ctx context.Context, res *Relations) error {
	if len(res.Possible) == 0 {
		return nil
	}
	asIndexed, err := e.asIndexed(ctx)
	if err != nil {
		return err
	}
	reads := e.graphReads()
	for _, site := range res.Possible {
		at, _, _ := strings.Cut(site, " | ")
		file, line := splitSite(at)
		if !asIndexed(file) {
			continue
		}
		name, err := declaredAround(ctx, reads, file, line)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		if res.possibleIn == nil {
			res.possibleIn = map[string]string{}
		}
		res.possibleIn[at] = name
		res.possibleBytes += len(" " + name)
	}
	return nil
}

// nameRows gives the rows of a callers or impact answer the names they are
// listed under: "outer > inner" for a function declared inside another.
func (e *Engine) nameRows(ctx context.Context, verb string, res *Relations) error {
	for i := range res.Groups {
		if err := e.nameRows(ctx, verb, &res.Groups[i]); err != nil {
			return err
		}
	}
	if err := e.namePossible(ctx, res); err != nil {
		return err
	}
	if verb == "callees" {
		return e.markConstructed(ctx, res)
	}
	if verb != "callers" && verb != "impact" {
		return nil
	}
	if verb == "callers" {
		if err := e.nameHolders(ctx, res); err != nil {
			return err
		}
	}
	reads := e.graphReads()
	for i := range res.Rows {
		r := &res.Rows[i]
		name, err := outerName(ctx, reads, r.File, r.Symbol)
		if err != nil {
			return err
		}
		if name != strings.TrimPrefix(r.Symbol, r.File+"::") {
			r.Symbol = r.File + "::" + name
		}
	}
	return nil
}

// markBuilds gives the rows of a Go file that not every build takes its
// constraint. read holds, by file, what this answer has read already, so no
// file is read twice. A file that cannot be read is not marked.
func (e *Engine) markBuilds(res *Relations, read map[string]string) {
	for i := range res.Groups {
		e.markBuilds(&res.Groups[i], read)
	}
	if e.projectDir == "" {
		return
	}
	// A row whose source came from its file says it already.
	for _, r := range res.Rows {
		if r.built {
			read[r.File] = r.build
		}
	}
	for i := range res.Rows {
		r := &res.Rows[i]
		if !strings.HasSuffix(r.File, ".go") {
			continue
		}
		build, ok := read[r.File]
		if !ok {
			if src, err := e.readFile(r.File); err == nil {
				build = index.Constraint(r.File, src)
			}
			read[r.File] = build
		}
		r.build = build
	}
}

// calledAmong is, for each function that calls or uses one of targets, those it
// does, as the callers answer of each target lists them.
func (e *Engine) calledAmong(ctx context.Context, targets []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, target := range targets {
		walk, bySeed, _, err := e.walkSites(ctx, []string{target}, true, "")
		if err != nil {
			return nil, err
		}
		for _, seed := range walk {
			for _, site := range bySeed[seed] {
				if !slices.Contains(out[site.QN], target) {
					out[site.QN] = append(out[site.QN], target)
				}
			}
		}
	}
	return out, nil
}

// calledBelow is what each caller listed calls of the callers above the last
// level: level1 and more, the rows past it.
func (e *Engine) calledBelow(ctx context.Context, level1 []string, more []Relation, depth int) (map[string][]string, error) {
	targets, listed := slices.Clone(level1), map[string]bool{}
	for _, qn := range level1 {
		listed[qn] = true
	}
	for _, r := range more {
		listed[r.Symbol] = true
		if r.Depth < depth {
			targets = append(targets, r.Symbol)
		}
	}
	called, err := e.calledAmong(ctx, targets)
	if err != nil {
		return nil, err
	}
	for qn, of := range called {
		of = slices.DeleteFunc(of, func(t string) bool { return t == qn })
		if called[qn] = of; !listed[qn] || len(of) == 0 {
			delete(called, qn)
		}
	}
	return called, nil
}

// rowKey is one row of the answer for seed, by the name it is listed under.
type rowKey struct{ seed, file, symbol string }

// deepWords is what a callers answer with a depth says beside the rows of the
// plain one.
type deepWords struct {
	rows     map[rowKey]string // what follows a row's level
	oneWhole map[string]bool   // the seeds whose level one is whole, the deeper not
}

// level ends the state line of an answer with a depth.
func (d deepWords) level(res Relations, whole bool) string {
	switch {
	case res.Depth < 2:
		return ""
	case whole && res.Depth == 2:
		return "both levels"
	case whole:
		return "all " + strconv.Itoa(res.Depth) + " levels"
	case d.oneWhole[res.Seed]:
		return "level 1 " + stateComplete
	}
	return ""
}

// wholeAnswer reports that nothing of res is left open.
func wholeAnswer(res Relations) bool {
	return !res.Partial && len(res.openWords(CompactStyle{})) == 0 && res.indexState() == indexFresh
}

// deepWords says, for a callers answer with a depth, which listed functions
// each row calls, and whether level one is whole where the answer is not. It
// opens an answer whose upper row is no function and is not whole on its own:
// the walk's one check of all levels does not settle such a row.
func (e *Engine) deepWords(ctx context.Context, verb, scope, relType string, limit int, res *Relations) (deepWords, error) {
	out := deepWords{rows: map[rowKey]string{}, oneWhole: map[string]bool{}}
	if verb != "callers" {
		return out, nil
	}
	answers := []*Relations{res}
	if len(res.Groups) > 0 {
		answers = nil
		for i := range res.Groups {
			answers = append(answers, &res.Groups[i])
		}
	}
	reads := e.graphReads()
	for _, a := range answers {
		if a.Depth < 2 || len(a.Rows) == 0 {
			continue
		}
		var level1 []string
		var more []Relation
		names, count := map[string]string{}, map[string]int{}
		for _, r := range a.Rows {
			if r.Rel == relImplements {
				continue
			}
			if r.Depth == 1 {
				level1 = append(level1, r.Symbol)
			} else {
				more = append(more, r)
			}
		}
		called, err := e.calledBelow(ctx, level1, more, a.Depth)
		if err != nil {
			return out, err
		}
		// The names as the rows print them, told apart by file where two agree.
		short := map[string]string{}
		for _, r := range a.Rows {
			name, err := outerName(ctx, reads, r.File, r.Symbol)
			if err != nil {
				return out, err
			}
			short[r.Symbol], names[r.Symbol] = name, name
			count[name]++
		}
		for qn, name := range names {
			if count[name] > 1 {
				names[qn] = name + " in " + fileOfQN(qn)
			}
		}
		back, err := e.calledAmong(ctx, level1)
		if err != nil {
			return out, err
		}
		for _, r := range a.Rows {
			said := ""
			if of := called[r.Symbol]; len(of) > 0 && r.Rel != relImplements {
				via := make([]string, len(of))
				for i, t := range of {
					via[i] = names[t]
				}
				said = " via " + strings.Join(via, ",")
			}
			// The seed is no row, so that it calls a level one function is said there.
			if r.Depth == 1 && slices.Contains(back[a.Seed], r.Symbol) && r.Symbol != a.Seed {
				said += " (" + bareName(a.Seed) + " calls it back)"
			}
			out.rows[rowKey{a.Seed, r.File, short[r.Symbol]}] += said
		}
		alone := func(qn string) (bool, error) {
			one, err := e.Relations(ctx, "callers", qn, 1, limit, scope, relType)
			return err == nil && wholeAnswer(one), err
		}
		for _, r := range a.Rows {
			if !wholeAnswer(*a) || r.Depth >= a.Depth || r.Rel == relImplements {
				continue
			}
			el, ok, err := elementByQN(ctx, reads, r.Symbol)
			if err != nil {
				return out, err
			}
			if ok && !slices.Contains([]string{"function", "method", "class"}, el.ElementType) {
				whole, err := alone(r.Symbol)
				if err != nil {
					return out, err
				}
				a.Unverified = !whole
			}
		}
		if !wholeAnswer(*a) {
			whole, err := alone(a.Seed)
			if err != nil {
				return out, err
			}
			out.oneWhole[a.Seed] = whole
		}
	}
	return out, nil
}

// wordNew is how a callee row reads when every call it lists is a new
// expression of it.
const wordNew = "new"

// markConstructed says new on the script callee rows that construct.
func (e *Engine) markConstructed(ctx context.Context, res *Relations) error {
	file, reads := fileOfQN(res.Seed), e.graphReads()
	if !index.IsScriptPath(file) {
		return nil
	}
	for i := range res.Rows {
		r := &res.Rows[i]
		if r.Rel != "calls" || len(r.At) == 0 {
			continue
		}
		name := r.Symbol[strings.LastIndex(r.Symbol, "::")+len("::"):]
		built := regexp.MustCompile(`\bnew\s+(?:[\w$]+\.)*` + regexp.QuoteMeta(bareName(name)) + `(?:[^\w$]|$)`)
		every := true
		for _, n := range r.At {
			text, err := reads.wholeLine(ctx, file, n)
			if err != nil {
				return err
			}
			every = every && built.MatchString(text)
		}
		if every {
			r.Rel = wordNew
		}
	}
	return nil
}
