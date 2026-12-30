package jsts

import "testing"

// A name is given only to lines that lie whole inside one variable's parsed
// declaration, whose end is certain.
func TestHolderNamesOnlyWhatADeclarationContains(t *testing.T) {
	for _, c := range []struct {
		src  string
		line int
		want string
	}{
		{"const a = [K];", 1, "a"},
		{"export const loaders = [\n  () => {\n    return K;\n  },\n];", 3, "loaders"},
		{"const m = new Map(\n  list\n    .map((x) => K)\n)\nrun(2)", 3, "m"},
		{"const x = K\n\nrun(2)", 1, "x"},
		{"const a = 1,\n  b = [K]", 2, "b"},
		{"const a = 1; run(K);", 1, ""},
		{"const cfg = {\n  a: 1,\n}; run(K);", 3, ""},
		{"const found = run(1)!\nfor (const x of y) {\n  run(K)\n}", 3, ""},
		{"let n = i++\nrun(K)", 2, ""},
		{"let a: string\nfoo = K", 2, ""},
		{"const a = 1, b = [K]", 1, ""},
		{"const { a } = use(K)", 1, ""},
		{"const a = [K];\n/* open", 1, ""},
		{"const a = x\rrun(K)", 1, ""},
		{"const a = x\u2028run(K)", 1, ""},
		{"const a = [\r\n  K,\r\n]\r\nrun(2)", 2, "a"},
	} {
		if got := Parse([]byte(c.src), false, true).Holder([]int{c.line}); got != c.want {
			t.Errorf("%q line %d: holder %q, want %q", c.src, c.line, got, c.want)
		}
	}
}
