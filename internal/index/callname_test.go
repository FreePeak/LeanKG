package index

import (
	"slices"
	"testing"
)

func TestCallLinesReadCodeOnly(t *testing.T) {
	for _, c := range []struct {
		file, src string
		name      CalledName
		want      []int
	}{
		{"a.kt", "val a = \"\"\"\n  go() ${go()}\n\"\"\"\ngo()\n", CalledName{Name: "go"}, []int{2, 4}},
		{"a.dart", "var a = r'${go()}';\nvar b = '''\ngo() ${go()}''';\n", CalledName{Name: "go"}, []int{3}},
		{"a.swift", "let a = #\"go() \\#(go())\"#\nlet b = \"\\(go())\"\n", CalledName{Name: "go"}, []int{1, 2}},
		{"a.java", "char q = '\"';\ngo(); // go()\nString s = \"\"\"\n  go()\"\"\";\n", CalledName{Name: "go"}, []int{2}},
		{
			"a.java", "class Pot {\n    public Pot() {}\n    Pot make() {\n        return new Pot<>();\n    }\n}\n",
			CalledName{Name: "Pot", Constructor: true}, []int{4},
		},
		{
			"a.dart", "class Pot {\n  const Pot({this.a});\n  factory Pot.of() => const Pot();\n}\n",
			CalledName{Name: "Pot", Constructor: true}, []int{3},
		},
		{
			"a.m", "[s load:blog success:^{ done(); }\n    failure:nil];\n[s load:blog];\nfailure:;\n",
			CalledName{Name: "load:success:failure:"}, []int{1},
		},
		{"a.swift", "show(.positive)\nrun(x.positive)\n", CalledName{Name: "positive"}, []int{2}},
		{"a.dart", "class Pot {\n  Pot({required this.a});\n  make() {\n    Pot(1);\n  }\n}\n", CalledName{Name: "Pot", Constructor: true}, []int{4}},
		{"a.swift", "enum E {\n  case fail(site: Int)\n}\nif case .fail(let s) = e {}\nsend(E.fail(site: 1))\n", CalledName{Name: "fail"}, []int{5}},
	} {
		if got := CallLines(c.file, []byte(c.src), []CalledName{c.name}); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: lines = %v, want %v", c.file, c.src, got, c.want)
		}
	}
}
