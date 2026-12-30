package core

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// shownWrong reports a shown line that is not the file's; one marked as cut may
// be a half of it.
func shownWrong(got, want string) bool {
	half, marked := strings.CutSuffix(got, "…")
	return got != "" && got != cutSource(want) && !(marked && strings.HasPrefix(cutSource(want), half))
}

// A text cut at the index's bound is numbered from the line the index says it
// starts at, whatever stands above the declaration.
func TestShownLineOfACutText(t *testing.T) {
	for _, c := range []struct{ file, top, decl, stmt, foot string }{
		{"a.c", "#include <stdio.h>\n#define LIMIT 10\n", "int f_big(void) {", "\tint x = helper(1);", "}"},
		{"a.cpp", "#ifdef X\n#endif\n#pragma once\n", "int fBig() {", "\tint x = helper(1);", "}"},
		{"a.m", "@implementation Other\n/* Doc of go. */\n@synthesize name;\n", "- (void)goNow {", "\thelper(3);", "}\n@end"},
		{"a.cs", "class Q {\n  // Runs.\n  [Test]\n", "  public void Run() {", "    int y = Helper(1);", "  }\n}"},
		{"a.fs", "// Runs.\n[<EntryPoint>]\n", "let run argv =", "    let x = helper 1", "    0"},
		{"a.py", "# Routes.\n@route(\n    \"/x\",\n)\n", "def deco():", "    x = helper(1)", ""},
		{"a.rs", "/// Big.\n#[cfg_attr(\n    test,\n    allow(dead_code)\n)]\n", "pub fn attr_fn() {", "    let x = helper(1);", "}"},
		{"A.java", "class A {\n  // Old.\n  @Deprecated(\n      since = \"1\")\n", "  public void annotated() {", "    int x = helper(1);", "  }\n}"},
		{"a.sql", "-- Orders.\n-- One row each.\n", "CREATE TABLE orders (", "  c INT,", "  id INT);"},
		{"a.lua", "-- Big.\n", "local function luaBig()", "  local x = helper(1)", "end"},
		{"a.go", "package a\n\n// Plain does it.\n//\n", "func Plain() {", "\t_ = helper(1)", "}"},
	} {
		src := c.top + c.decl + "\n" + strings.Repeat(c.stmt+"\n", 600) + c.foot + "\n"
		disk, at := strings.Split(src, "\n"), strings.Count(c.top, "\n")+1
		dir := t.TempDir()
		gittest.WriteFile(t, dir, c.file, src)
		e := indexedEngine(t, dir)
		ctx, reads := context.Background(), e.graphReads()
		for n := 1; n <= at+2; n++ {
			got, err := reads.lineAt(ctx, c.file, n)
			if err != nil {
				t.Fatal(err)
			}
			if shownWrong(got, disk[n-1]) || n >= at && got != cutSource(disk[n-1]) {
				t.Errorf("%s:%d shows %q, the file has %q", c.file, n, got, disk[n-1])
			}
		}
		els, err := e.st.ElementsInFile(ctx, c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, el := range els {
			hit := shapeElement(el)
			hits, err := e.HitElements(ctx, []map[string]any{hit}, false)
			if err != nil {
				t.Fatal(err)
			}
			for n := max(el.LineStart-6, 1); n <= min(el.LineStart+8, el.LineEnd); n++ {
				if got := SourceLine(hits[0], n); shownWrong(got, disk[n-1]) {
					t.Errorf("%s: snippet shows %q at %d, the file has %q", el.QualifiedName, got, n, disk[n-1])
				}
			}
		}
	}
}

// Where a snippet starts is not part of a JSON answer, and no CR stays before
// the mark of a cut.
func TestHitAnswerHoldsNoTextLineAndNoCR(t *testing.T) {
	dir := t.TempDir()
	// The 200th byte of the function's text is the CR of its second line.
	long := "func probeHit() {\r\n\t// " + strings.Repeat("a", 200-len("func probeHit() {\r\n\t// ")-1) + "\r\n" +
		strings.Repeat("\t_ = 1\r\n", 1500) + "}\r\n"
	gittest.WriteFile(t, dir, "a.go", "package a\r\n\r\n"+long)
	e := indexedEngine(t, dir)
	ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: "search", Query: "probeHit"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ans.Body)
	if err != nil {
		t.Fatal(err)
	}
	if body := string(raw); !strings.Contains(body, "probeHit") || strings.Contains(body, "text_line") || strings.Contains(body, `\r…`) {
		t.Errorf("answer: %s", body)
	}
}

// A store written before the index said where a cut text starts is read as
// v0.44.0 read it.
func TestCutTextWithoutItsFirstLine(t *testing.T) {
	long := strings.Repeat("x := 1234567890\n", clippedContent/16+1)
	el := store.Element{Name: "f", Language: "c", LineStart: 10, LineEnd: 900, Content: "#define A\nint f() {\n" + long}
	if got := SourceLine(el, 10); got != "int f() {" {
		t.Errorf("line 10 = %q", got)
	}
}

// A line that only a larger element holds is added text, and so is the line of
// an element whose text stops at its declaration.
func TestLineOfALargerElementIsAdded(t *testing.T) {
	member := store.Element{Name: "m", Language: "ts", LineStart: 3, LineEnd: 5, Content: "  m() {",
		Metadata: map[string]any{index.TextLineKey: 3}}
	outer := store.Element{Name: "make", Language: "ts", LineStart: 1, LineEnd: 7,
		Content: "function make() {\n  return {\n  m() {\n    probe()\n  },\n  }\n}"}
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "a.ts", outer.Content)
	reads, rows := indexedEngine(t, dir).graphReads(), addedLines{}
	reads.texts["a.ts"] = []store.Element{outer, member}
	ctx := context.WithValue(context.Background(), addedKey{}, rows)
	for line, want := range map[int]string{1: "row | function make() {", 3: "row | m() {", 4: "row | probe()"} {
		if got, err := reads.withLine(ctx, "row", "a.ts", line, nil); err != nil || got != want {
			t.Errorf("line %d = %q, %v", line, got, err)
		}
	}
	if len(rows) != 2 || rows["row | probe()"] != "row" || rows["row | m() {"] != "row" {
		t.Errorf("added rows %v, want lines 3 and 4", rows)
	}
}

// An answer over its cap is cut as if no line had been added, and the engine is
// asked once.
func TestCutAnswerGivesUpAddedLines(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("a long remark ", 6)
	gittest.WriteFile(t, dir, "a.js", "export function probe() {}\n")
	gittest.WriteFile(t, dir, "b.js", "import { probe } from './a.js'\n"+strings.Repeat("probe() // "+long+"\n", 40)+
		"export function run() {\n"+strings.Repeat("  probe() // "+long+"\n", 5)+"}\n")
	e := indexedEngine(t, dir)
	ctx, added := context.Background(), addedLines{}
	req := QueryRequest{Action: "callers", Query: "probe", Limit: 45}
	out, err := e.Query(context.WithValue(ctx, addedKey{}, added), req)
	if err != nil || len(added) == 0 {
		t.Fatalf("no line was added: %v", err)
	}
	for _, tokens := range []int{700, 900, 1200, 100000} {
		req.Args = map[string]any{"token_budget": tokens}
		ans, err := e.QueryAnswer(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		body, st := EnforceBudget(out, "callers", tokens)
		if st.Truncated != (tokens < 100000) {
			t.Fatalf("budget %d: truncated %v", tokens, st.Truncated)
		}
		if st.Truncated {
			body, _ = EnforceBudget(added.without(out), "callers", tokens)
		}
		var got, want struct{ Sites []string }
		for v, into := range map[*struct{ Sites []string }]any{&got: ans.Body, &want: body} {
			raw, _ := json.Marshal(into)
			if err := json.Unmarshal(raw, v); err != nil {
				t.Fatal(err)
			}
		}
		if len(want.Sites) == 0 || !slices.Equal(got.Sites, want.Sites) {
			t.Errorf("budget %d: sites %q, want %q", tokens, got.Sites, want.Sites)
		}
	}
}

// A hit of a long interface method is still a declaration only.
func TestCutHitStaysAnInterfaceSpec(t *testing.T) {
	el := store.Element{Name: "Put", ElementType: "method", Language: "go", LineStart: 30, LineEnd: 30,
		Content:  strings.Repeat("// words of the comment\n", 20) + "Put()",
		Metadata: map[string]any{"interface_spec": true}}
	hits, err := (&Engine{}).HitElements(context.Background(), []map[string]any{shapeElement(el)}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, said := textLine(hits[0]); !said || !graph.IsInterfaceSpec(hits[0]) {
		t.Errorf("metadata %v, want both marks", hits[0].Metadata)
	}
}
