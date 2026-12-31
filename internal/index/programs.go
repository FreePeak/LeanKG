package index

// Which Go files can be one program. A directory is not always one package: some
// hold many programs side by side, and build constraints give one name a file a
// platform. A name links from one file to another only when both can be built
// into the same program.

import (
	"bytes"
	"context"
	"go/build/constraint"
	"path"
	"slices"
	"strings"
	"sync"
)

var (
	knownOS  = strings.Fields("aix android darwin dragonfly freebsd illumos ios js linux netbsd openbsd plan9 solaris wasip1 windows zos hurd nacl")
	unixOS   = strings.Fields("aix android darwin dragonfly freebsd illumos ios linux netbsd openbsd solaris hurd")
	knownCPU = strings.Fields("386 amd64 arm arm64 loong64 mips mipsle mips64 mips64le ppc64 ppc64le riscv64 s390x wasm")
	// impliedOS maps an OS to the one whose tag it also satisfies.
	impliedOS = map[string]string{"android": "linux", "illumos": "solaris", "ios": "darwin"}
)

// NoBuildTakes reports that no build takes the Go file with this text: its
// name starts with "_" or ".", or its //go:build line asks for the tag
// "ignore" whatever else is set.
func NoBuildTakes(file string, src []byte) bool {
	if base := path.Base(file); strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return true
	}
	line := buildLine(src)
	if line == "" {
		return false
	}
	expr, err := constraint.Parse("//go:build " + line)
	return err == nil && slices.Contains(freeTags(buildRule{expr: expr}), "ignore") &&
		!expr.Eval(func(t string) bool { return t != "ignore" }) && !expr.Eval(func(string) bool { return false })
}

// buildLine is the expression of the //go:build line of src, "" without one.
// As in go/build, the line counts only before the first code and outside a
// /* */ comment.
func buildLine(src []byte) string {
	inComment := false
	for line := range bytes.Lines(bytes.TrimPrefix(src, []byte("\ufeff"))) {
		line = bytes.TrimSpace(line)
		if !inComment && bytes.HasPrefix(line, []byte("//go:build")) && constraint.IsGoBuild(string(line)) {
			// A copy of the line alone, so that an expression a run holds does
			// not keep the text of the whole file alive.
			return strings.TrimSpace(strings.TrimPrefix(string(line), "//go:build"))
		}
		for len(line) > 0 {
			if inComment {
				_, rest, closed := bytes.Cut(line, []byte("*/"))
				if !closed {
					break
				}
				inComment, line = false, bytes.TrimSpace(rest)
				continue
			}
			if bytes.HasPrefix(line, []byte("//")) {
				break
			}
			rest, opens := bytes.CutPrefix(line, []byte("/*"))
			if !opens {
				return ""
			}
			inComment, line = true, rest
		}
	}
	return ""
}

// nameTags are the OS and architecture a file name asks for, as go/build reads
// it: name_GOOS_GOARCH before the first dot, "_test" left out.
func nameTags(rel string) []string {
	base := rel[strings.LastIndex(rel, "/")+1:]
	base, _, _ = strings.Cut(base, ".")
	base = strings.TrimSuffix(base, "_test")
	if !strings.Contains(base, "_") {
		return nil // asked for every link: no allocation for the common name
	}
	parts := strings.Split(base, "_")
	if len(parts) < 2 {
		return nil
	}
	last := parts[len(parts)-1]
	switch {
	case slices.Contains(knownCPU, last):
		if len(parts) > 2 && slices.Contains(knownOS, parts[len(parts)-2]) {
			return []string{parts[len(parts)-2], last}
		}
		return []string{last}
	case slices.Contains(knownOS, last):
		return []string{last}
	}
	return nil
}

// Constraint is what the Go file rel, whose text is src, asks of a build: its
// //go:build expression with the tags of its name, cut to constraintShown, and
// "" for a file every build takes. No build takes a file whose name starts with
// "_" or ".": it says "ignore".
func Constraint(rel string, src []byte) string {
	if base := rel[strings.LastIndex(rel, "/")+1:]; strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return "ignore"
	}
	r := ruleOf(rel, buildLine(src))
	expr := r.expr
	for _, tag := range slices.Backward(r.name) {
		switch {
		case expr == nil:
			expr = &constraint.TagExpr{Tag: tag}
		case !requires(expr, tag):
			expr = &constraint.AndExpr{X: &constraint.TagExpr{Tag: tag}, Y: expr}
		}
	}
	if expr == nil {
		return ""
	}
	said := expr.String()
	if len(said) > constraintShown {
		said = strings.ToValidUTF8(said[:constraintShown-len("...")], "") + "..."
	}
	return said
}

const constraintShown = 48

// requires reports that x holds only where tag is set, as far as its
// conjunction says.
func requires(x constraint.Expr, tag string) bool {
	switch x := x.(type) {
	case *constraint.TagExpr:
		return x.Tag == tag
	case *constraint.AndExpr:
		return requires(x.X, tag) || requires(x.Y, tag)
	}
	return false
}

// buildRule is what one file asks of a build.
type buildRule struct {
	expr constraint.Expr // nil: nothing
	name []string        // tags of the file name
}

func ruleOf(rel, build string) buildRule {
	r := buildRule{name: nameTags(rel)}
	if build != "" {
		r.expr, _ = constraint.Parse("//go:build " + build)
	}
	return r
}

func (r buildRule) holds(tag func(string) bool) bool {
	for _, t := range r.name {
		if !tag(t) {
			return false
		}
	}
	return r.expr == nil || r.expr.Eval(tag)
}

// freeTags are the tags of the rules that no platform decides.
func freeTags(rules ...buildRule) []string {
	var out []string
	var walk func(constraint.Expr)
	walk = func(x constraint.Expr) {
		switch x := x.(type) {
		case *constraint.NotExpr:
			walk(x.X)
		case *constraint.AndExpr:
			walk(x.X)
			walk(x.Y)
		case *constraint.OrExpr:
			walk(x.X)
			walk(x.Y)
		case *constraint.TagExpr:
			t := x.Tag
			if t != "unix" && t != "gc" && !strings.HasPrefix(t, "go1.") && !slices.Contains(knownOS, t) &&
				!slices.Contains(knownCPU, t) && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	for _, r := range rules {
		if r.expr != nil {
			walk(r.expr)
		}
	}
	return out
}

var coexistCache sync.Map // [4]string -> bool

// coexist reports whether some build takes both files.
func coexist(a, aBuild, b, bBuild string) bool {
	na, nb := nameTags(a), nameTags(b)
	if aBuild == "" && bBuild == "" && na == nil && nb == nil {
		return true
	}
	key := [4]string{strings.Join(na, "_"), aBuild, strings.Join(nb, "_"), bBuild}
	if v, ok := coexistCache.Load(key); ok {
		return v.(bool)
	}
	ra, rb := ruleOf(a, aBuild), ruleOf(b, bBuild)
	free := freeTags(ra, rb)
	free = free[:min(len(free), 8)]
	found := false
	for _, goos := range knownOS {
		for _, cpu := range knownCPU {
			for set := 0; set < 1<<len(free) && !found; set++ {
				tag := func(t string) bool {
					switch {
					case t == goos || t == cpu || impliedOS[goos] == t:
						return true
					case t == "unix":
						return slices.Contains(unixOS, goos)
					case t == "gc":
						return !(slices.Contains(free, "gccgo") && set&(1<<slices.Index(free, "gccgo")) != 0)
					case strings.HasPrefix(t, "go1."):
						return true
					}
					i := slices.Index(free, t)
					return i >= 0 && set&(1<<i) != 0
				}
				found = ra.holds(tag) && rb.holds(tag)
			}
		}
	}
	coexistCache.Store(key, found)
	return found
}

// separatePrograms are the files among the Go files of one directory that are
// programs of their own: the generators (//go:build ignore), and every file of a
// package clause that cannot be one package (two mains, or one name declared
// twice by files that every build takes).
func separatePrograms(files []fileElements) map[string]bool {
	out := map[string]bool{}
	mains := map[string][]fileElements{}
	declared := map[[2]string]string{} // (package, name) -> the unconstrained file that declares it
	broken := map[string]bool{}
	for _, fe := range files {
		if fe.pkg == "" {
			continue
		}
		if r := ruleOf(fe.rel, fe.build); r.expr != nil && slices.Contains(freeTags(r), "ignore") &&
			!r.expr.Eval(func(t string) bool { return t != "ignore" }) {
			out[fe.rel] = true
			continue
		}
		unconstrained := fe.build == "" && nameTags(fe.rel) == nil
		for _, e := range fe.elements {
			if e.etype == "method" || e.name == "_" || e.name == "init" {
				continue
			}
			if e.name == "main" && e.etype == "function" && fe.pkg == "main" {
				for _, o := range mains[fe.pkg] {
					if coexist(o.rel, o.build, fe.rel, fe.build) {
						broken[fe.pkg] = true
					}
				}
				mains[fe.pkg] = append(mains[fe.pkg], fe)
			}
			if !unconstrained {
				continue
			}
			key := [2]string{fe.pkg, e.name}
			if first, ok := declared[key]; ok && first != fe.rel {
				broken[fe.pkg] = true
			}
			declared[key] = fe.rel
		}
	}
	for _, fe := range files {
		if broken[fe.pkg] {
			out[fe.rel] = true
		}
	}
	return out
}

// linkable reports whether a name of file from can mean a declaration of file
// to, given the declarations of their directories.
func linkable(from, to string, fd, td goDecls) bool {
	if from == to || !strings.HasSuffix(from, ".go") || !strings.HasSuffix(to, ".go") {
		return true
	}
	if td.solo[to] || (fd.solo[from] && dirOf(from) == dirOf(to)) {
		return false
	}
	// Nor can the package under test name what its external test package holds.
	if isTestFile(to) && !isTestFile(from) || td.xtest[to] && !fd.xtest[from] {
		return false
	}
	return coexist(from, fd.builds[from], to, td.builds[to])
}

// Programs answers, from the directory records of an index, what the build of
// its Go files allows.
type Programs struct {
	read   map[string]goDecls
	load   func(dir string) goDecls
	sealed bool // no more reads: an unread directory is taken to rule nothing out
}

// ProgramsOf reads the records of st as they are asked for.
func ProgramsOf(ctx context.Context, st Store) *Programs {
	return &Programs{read: map[string]goDecls{}, load: func(dir string) goDecls {
		v, _, err := st.KVGet(ctx, declKVNamespace, dir)
		if err != nil {
			v = "" // nothing is known: nothing is ruled out
		}
		return parseDeclLines(v)
	}}
}

func (p *Programs) decls(dir string) goDecls {
	d, ok := p.read[dir]
	if !ok && !p.sealed {
		d = p.load(dir)
		p.read[dir] = d
	}
	return d
}

// Seal reads what Links needs to judge calls from the files of sources into
// targets, and reads nothing after it: a caller that holds the store's only
// connection while it asks must seal first. The sources' records matter only
// when a target is not in every build.
func (p *Programs) Seal(sources, targets []string) {
	restricted := false
	for _, to := range targets {
		d := p.decls(dirOf(to))
		restricted = restricted || d.builds[to] != "" || nameTags(to) != nil
	}
	if restricted {
		for _, from := range sources {
			p.decls(dirOf(from))
		}
	}
	p.sealed = true
}

// Links reports whether a name of file from can mean a declaration of file to.
func (p *Programs) Links(from, to string) bool {
	return linkable(from, to, p.decls(dirOf(from)), p.decls(dirOf(to)))
}

// LinksSource is Links from a file the index does not hold, whose source gives
// its build rule.
func (p *Programs) LinksSource(from string, src []byte, to string) bool {
	return linkable(from, to, goDecls{builds: map[string]string{from: buildLine(src)}}, p.decls(dirOf(to)))
}

// Variant reports whether a and b are files of one package that no build takes
// together, so that a declaration of one stands in for the other's.
func (p *Programs) Variant(a, b string) bool {
	d := p.decls(dirOf(a))
	return a != b && dirOf(a) == dirOf(b) && !d.solo[a] && !d.solo[b] && !coexist(a, d.builds[a], b, d.builds[b])
}

// markPrograms gives each program of its own among a directory's n files a
// package clause no other file has, so that the name tables keep it apart.
func markPrograms(n int, file func(int) *fileElements) {
	files := make([]fileElements, n)
	for i := range files {
		files[i] = *file(i)
	}
	solo := separatePrograms(files)
	for i := range files {
		if fe := file(i); solo[fe.rel] {
			fe.setPackage(fe.pkg + "\x00" + fe.rel)
		}
	}
}
