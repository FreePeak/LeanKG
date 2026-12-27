package index

import (
	"context"
	"slices"
	"testing"
)

// The standard library's module is named std, and its packages are imported
// without that prefix: "fmt" is the directory fmt under the std go.mod.
func TestStdModuleImportsResolve(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"src/go.mod":          "module std\n",
		"src/fmt/print.go":    "package fmt\n\nfunc Println() {}\n",
		"src/cmd/go.mod":      "module cmd\n",
		"src/cmd/tool/run.go": "package tool\n\nimport \"fmt\"\n\nfunc Run() { fmt.Println() }\n",
		"src/log/log.go":      "package log\n\nimport \"fmt\"\n\nfunc Print() { fmt.Println() }\n",
	})
	st := newParityStore(t)
	index(t, st, dir)

	in, err := st.Incoming(context.Background(), "src/fmt/print.go::Println")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range in {
		if r.RelType == "calls" {
			got = append(got, r.Source)
		}
	}
	slices.Sort(got)
	want := []string{"src/cmd/tool/run.go::Run", "src/log/log.go::Print"}
	if !slices.Equal(got, want) {
		t.Fatalf("callers = %v, want %v", got, want)
	}
}
