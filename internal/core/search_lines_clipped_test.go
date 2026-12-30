package core_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

var bodyRow = regexp.MustCompile(`^  :(\d+) \| (.*)$`)

// filler is n lines that hold no query word, width bytes each with the break.
func filler(format string, n, width int) string {
	line := format + strings.Repeat(".", width-len(format)-1) + "\n"
	return strings.Repeat(line, n)
}

// Every body line printed is the whole line of the file at that number. The
// stored content of these elements was cut at its bound.
func TestSearchBodyLineOfAClippedElementIsCertain(t *testing.T) {
	// 8000 bytes of the function end after "return walrusgrant(user)".
	head := "func Check(user string) bool {\n" + filler("\t// ", 79, 100)
	pad := filler("\t// ", 1, 8000-len("\treturn walrusgrant(user)")-len(head))
	for _, c := range []struct{ name, file, src, query string }{
		{"cut last line", "a/a.go", "package a\n\n" + head + pad +
			"\treturn walrusgrant(user) && !walrusrevoked(user)\n}\n\nfunc walrusgrant(string) bool { return true }\n\nfunc walrusrevoked(string) bool { return false }\n",
			"Check walrusgrant"},
		{"markdown heading", "doc.md", "# Guide\n\none\ntwo\nthree\nthe zebrafish rule\n" + filler("text ", 100, 100), "Guide zebrafish"},
		{"c include", "a.c", "#include <stdio.h>\n\nstatic int one;\nstatic int two;\nstatic int zebrafish;\n" + filler("int pad; // ", 100, 100), "stdio zebrafish"},
		// The first line of these two cannot be told from the stored content.
		{"c# attribute", "a.cs", "class A {\n// SharpOne does things\n[Obsolete]\npublic void SharpOne() {\nvar x = quokka;\n" +
			filler("var pad = 0; // ", 100, 100) + "}\n}\n", "SharpOne quokka"},
		{"c comment after code", "b.c", "int handleTwo_count; /* handleTwo */\nvoid handleTwo(void) {\nint wombat;\n" +
			filler("int pad; // ", 100, 100) + "}\n", "handleTwo wombat"},
	} {
		e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n", c.file: c.src})
		got := compactText(t, e, core.QueryRequest{Query: c.query})
		lines := strings.Split(c.src, "\n")
		for _, l := range strings.Split(got, "\n") {
			m := bodyRow.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			if n, _ := strconv.Atoi(m[1]); n > len(lines) || strings.TrimSpace(lines[n-1]) != m[2] && !strings.HasSuffix(m[2], "...") {
				t.Errorf("%s: %q is no whole line %s of the file:\n%s", c.name, m[2], m[1], got)
			}
		}
	}
}
