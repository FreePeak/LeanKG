package core_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A method that the interface declares unexported is had only from its package.
// Vendored code that imports no package of the project cannot implement it, also
// where some directory of the project has no go.mod to say its import path.
func TestVendoredCodeCannotReachAnUnexportedMethod(t *testing.T) {
	files := map[string]string{
		"app/go.mod":             "module example.com/app\n\ngo 1.22\n",
		"app/vendor/modules.txt": "# other.org/dep v1.0.0\n## explicit\nother.org/dep\n",
		"app/m/m.go": `package m

type Reader interface {
	Read() string
	seal()
}

type File struct{}

func (File) Read() string { return "" }
func (File) seal()        {}

type Kind int

type Sink interface{ Put(Kind) }

type Disk struct{}

func (Disk) Put(Kind) {}
`,
		"app/vendor/other.org/dep/dep.go": `package dep

import "io"

type Wrapper struct{ io.Reader }

type Cache struct{}

func (Cache) Put(int) {}
`,
		"tools/gen.go": "package main\n\nfunc main() {}\n",
	}
	const marked = "vendored code is not indexed and may implement it"
	ask := func(t *testing.T, more map[string]string, name string) string {
		all := maps.Clone(files)
		maps.Copy(all, more)
		return compactText(t, indexed(t, all), core.QueryRequest{Action: "implementers", Query: name})
	}
	if got := ask(t, nil, "Reader"); strings.Contains(got, marked) || !strings.Contains(got, ", complete") {
		t.Errorf("no vendored file can implement Reader:\n%s", got)
	}
	// A method that names a type of the project may name an alias: not told apart.
	if got := ask(t, nil, "Sink"); !strings.Contains(got, marked) {
		t.Errorf("Sink:\n%s", got)
	}
	for name, more := range map[string]map[string]string{
		"a vendored file imports the project":    {"app/vendor/other.org/dep/use.go": "package dep\n\nimport \"example.com/app/m\"\n\ntype Own struct{ m.File }\n"},
		"a project package that is not indexed":  {"app/vendor/other.org/dep/use.go": "package dep\n\nimport \"example.com/app/gen\"\n\ntype Own struct{ gen.Reader }\n"},
		"a vendored copy of the project":         {"tools/vendor/example.com/app/m/more.go": "package m\n\ntype Reader struct{}\n\nfunc (Reader) Read() string { return \"\" }\nfunc (Reader) seal()        {}\n\ntype Own struct{ Reader }\n"},
		"a go.mod that no path can be told from": {"tools/go.mod": "go 1.22\n"},
	} {
		if got := ask(t, more, "Reader"); strings.Contains(got, ", complete") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}
