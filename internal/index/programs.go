package index

// Which Go files can be one program. A directory is not always one package: some
// hold many programs side by side, and build constraints give one name a file a
// platform. A name links from one file to another only when both can be built
// into the same program.

import (
	"context"
	"go/build/constraint"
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

// buildLine is the expression of the //go:build line of src, "" without one.
func buildLine(src []byte) string {
	for line := range strings.Lines(string(src)) {
		line = strings.TrimSpace(line)
		if constraint.IsGoBuild(line) {
			return strings.TrimSpace(strings.TrimPrefix(line, "//go:build"))
		}
		if strings.HasPrefix(line, "package ") {
			break
		}
	}
	return ""
}

// nameTags are the OS and architecture a file name asks for (name_GOOS_GOARCH.go).
func nameTags(rel string) []string {
	base := rel[strings.LastIndex(rel, "/")+1:]
	base = strings.TrimSuffix(strings.TrimSuffix(base, ".go"), "_test")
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
	ra, rb := ruleOf(a, aBuild), ruleOf(b, bBuild)
	if (ra.expr == nil && ra.name == nil) && (rb.expr == nil && rb.name == nil) {
		return true
	}
	key := [4]string{strings.Join(ra.name, "_"), aBuild, strings.Join(rb.name, "_"), bBuild}
	if v, ok := coexistCache.Load(key); ok {
		return v.(bool)
	}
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
	if isTestFile(to) && !isTestFile(from) {
		return false
	}
	return coexist(from, fd.builds[from], to, td.builds[to])
}

// Linker is linkable over the directory records of an index, for queries.
func Linker(ctx context.Context, st Store) func(from, to string) bool {
	read := map[string]goDecls{}
	decls := func(dir string) goDecls {
		d, ok := read[dir]
		if !ok {
			v, _, err := st.KVGet(ctx, declKVNamespace, dir)
			if err != nil {
				v = "" // nothing is known: nothing is ruled out
			}
			d = parseDeclLines(v)
			read[dir] = d
		}
		return d
	}
	return func(from, to string) bool { return linkable(from, to, decls(dirOf(from)), decls(dirOf(to))) }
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
