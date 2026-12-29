package archtest

import (
	"go/ast"
	"testing"
)

// directRead is a read of a file by its path: a query must read the text of a
// project file with Engine.readFile, which takes no link and no FIFO.
func directRead(f *sourceFile, n ast.Node) bool {
	if isPkgCall(f, n, "os", "ReadFile", "Open", "OpenFile") {
		return true
	}
	// parser.ParseFile reads the file itself when it is given no source.
	if !isPkgCall(f, n, "go/parser", "ParseFile") {
		return false
	}
	call := n.(*ast.CallExpr)
	src, ok := call.Args[2].(*ast.Ident)
	return ok && src.Name == "nil"
}

func TestCoreReadsNoFileByPath(t *testing.T) {
	fset, files := scanLibrary(t)
	for _, f := range files {
		if f.Dir != "internal/core" {
			continue
		}
		ast.Inspect(f.AST, func(n ast.Node) bool {
			if n != nil && directRead(&f, n) {
				t.Errorf("%s:%d reads a file by its path: use Engine.readFile", f.Rel, fset.Position(n.Pos()).Line)
			}
			return true
		})
	}
}

func TestDirectReadIsCaught(t *testing.T) {
	f := parseFixture(t, "package p\nimport (\"os\"; \"go/parser\")\nfunc f() { os.ReadFile(\"a\"); os.Open(\"a\"); parser.ParseFile(nil, \"a\", nil, 0); parser.ParseFile(nil, \"a\", src, 0) }\n")
	hits := 0
	ast.Inspect(f.AST, func(n ast.Node) bool {
		if n != nil && directRead(f, n) {
			hits++
		}
		return true
	})
	if hits != 3 {
		t.Errorf("hits = %d, want 3", hits)
	}
}
