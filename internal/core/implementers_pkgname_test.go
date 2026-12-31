package core_test

import (
	"strconv"
	"strings"
	"testing"
)

const pkgLib = `package CLAUSE

type Base struct{}

func (Base) M() {}

type G[T any] struct {
	Base
	v T
}

type Mid struct{ Base }

type Al = Mid

type I interface{ M() }

type Wrap interface{ I }

type Own struct{ *Base }
`

// pkgUse writes every type through the qualifier Q, "" behind a dot import.
const pkgUse = `package use

import IMPORT

type D Q.G[int]

type E Q.Mid

type F E

type SD struct{ D }

type SF struct{ *F }

type J Q.Wrap

type SJ struct{ J }

type K interface{ Q.I }

type SK struct{ K }

type A = E

type SA struct{ A }

type P (Q.Own)

type R Q.Al

type SR struct{ R }
`

const pkgUp = `package up

import "MOD/use"

type H use.E

type SH struct{ H }
`

// A package may be called otherwise than its folder: what is defined from its
// types, or embeds them in an interface, has what they embed all the same.
func TestImplementersThroughAPackageNotNamedLikeItsFolder(t *testing.T) {
	const all = "Base G Mid Own D E F SD SF SJ SK SA P R SR H SH"
	for name, c := range map[string]struct{ mod, dir, clause, imp, q string }{
		"major version, the same name": {"ex", "p/v2", "p", `"ex/p/v2"`, "p."},
		"major version":                {"ex", "p/v2", "other", `"ex/p/v2"`, "other."},
		"go- prefix":                   {"ex", "go-foo", "foo", `"ex/go-foo"`, "foo."},
		"gopkg.in form":                {"ex", "foo.v3", "foo", `"ex/foo.v3"`, "foo."},
		"renamed import":               {"ex", "p/v2", "other", `x "ex/p/v2"`, "x."},
		"dot import":                   {"ex", "p/v2", "other", `. "ex/p/v2"`, ""},
		"module ending in v2":          {"ex/v2", "kernel", "engine", `"ex/v2/kernel"`, "engine."},
		"folder of the same name":      {"ex", "same", "same", `"ex/same"`, "same."},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"go.mod":          "module " + c.mod + "\n\ngo 1.24\n",
				c.dir + "/lib.go": strings.Replace(pkgLib, "CLAUSE", c.clause, 1),
				"use/use.go":      strings.ReplaceAll(strings.Replace(pkgUse, "IMPORT", c.imp, 1), "Q.", c.q),
				"up/up.go":        strings.Replace(pkgUp, "MOD", c.mod, 1),
			})
			want := len(strings.Fields(all))
			wantImplementers(t, e, c.dir+"/lib.go::I", all, ": "+strconv.Itoa(want)+", complete;")
		})
	}
}

// Two folders whose packages have one name: each file means the one it imports.
func TestImplementersThroughTwoPackagesOfOneName(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":       "module ex\n\ngo 1.24\n",
		"a/one/lib.go": strings.Replace(pkgLib, "CLAUSE", "util", 1),
		"b/two/lib.go": strings.ReplaceAll(strings.Replace(pkgLib, "CLAUSE", "util", 1), "M()", "N()"),
		"c/c.go":       "package c\n\nimport \"ex/a/one\"\n\ntype First util.Mid\n",
		"c/d.go":       "package c\n\nimport \"ex/b/two\"\n\ntype Second util.Mid\n",
	})
	wantImplementers(t, e, "a/one/lib.go::I", "Base G Mid Own First", ": 5, complete;")
	wantImplementers(t, e, "b/two/lib.go::I", "Base G Mid Own Second", ": 5, complete;")
}

// A package of two names has none for certain: the answer stays open.
func TestImplementersThroughAPackageOfTwoNamesStayOpen(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":     "module ex\n\ngo 1.24\n",
		"p/v2/a.go":  strings.Replace(pkgLib, "CLAUSE", "other", 1),
		"p/v2/b.go":  "//go:build windows\n\npackage more\n",
		"use/use.go": "package use\n\nimport \"ex/p/v2\"\n\ntype D other.Mid\n",
	})
	text := implementersOf(t, e, "p/v2/a.go::I")
	if strings.Contains(text, ", complete") || !strings.Contains(text, "could not be resolved") {
		t.Errorf("want an open answer:\n%s", text)
	}
}

// A package from outside may be called otherwise than its path ends: that takes
// nothing from a complete answer.
func TestImplementersStayCompleteBesideAnOutsidePackage(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":     "module ex\n\ngo 1.24\n\nrequire example.org/go-redis v1.0.0\n",
		"p/v2/a.go":  strings.Replace(pkgLib, "CLAUSE", "other", 1),
		"use/use.go": "package use\n\nimport (\n\t\"ex/p/v2\"\n\t\"example.org/go-redis\"\n)\n\ntype D redis.Mid\n\ntype C interface{ redis.I }\n\nvar _ other.Mid\n",
	})
	wantImplementers(t, e, "p/v2/a.go::I", "Base G Mid Own", ": 4, complete;")
}
