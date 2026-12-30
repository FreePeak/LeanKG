package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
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

// The cap takes the text of a site before it takes the site.
func TestSitesOutlastTheirText(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nfunc probe() {}\n\nfunc run() {\n" +
		strings.Repeat("\tprobe() // "+strings.Repeat("a long remark ", 6)+"\n", 40) + "}\n"
	gittest.WriteFile(t, dir, "main.go", src)
	e := indexedEngine(t, dir)
	for _, tokens := range []int{700, 900, 1100} {
		ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: "callers",
			Query: "probe", Args: map[string]any{"token_budget": tokens}})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(ans.Body)
		if err != nil {
			t.Fatal(err)
		}
		var body struct{ Sites []string }
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		all := strings.Join(body.Sites, "\n") + "\n"
		// Each site whole, and no text cut to nothing.
		if len(body.Sites) != 40 || strings.Count(all, "main.go::run ") != 40 || strings.Contains(all, "| …\n") {
			t.Errorf("budget %d: sites %d: %s", tokens, len(body.Sites), raw)
		}
		if tokens == 1100 && !strings.Contains(all, " | ") {
			t.Errorf("budget %d leaves no text: %s", tokens, raw)
		}
	}
}
