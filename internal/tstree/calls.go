//go:build tstree

package tstree

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	sitter "github.com/smacker/go-tree-sitter"
)

// Call is one call site found by the tree-sitter tier.
type Call struct {
	// Caller is the name of the definition that encloses the call site: for
	// objective-c the selector of the enclosing method_definition
	// ("sayHello", "setName:age:"). Empty at file scope (a C function body
	// resolved through its own element, or a call outside every definition).
	Caller string
	// Callee is the call target as spelled at the call site: for
	// objective-c the message selector ("setup", "log:level:").
	Callee string
	// Line is the 1-based line of the call site.
	Line int
}

// ExtractCalls returns the call sites of a Java, Kotlin, Swift, Objective-C or
// Dart source, nil for another language.
func ExtractCalls(ctx context.Context, src []byte, lang string) ([]Call, error) {
	tree, err := parse(ctx, src, lang)
	if err != nil || tree == nil {
		return nil, err
	}
	defer tree.Close()
	return calls(tree.RootNode(), src, lang), nil
}

// callPatterns matches, per language, the names that are called (@name) and the
// objective-c messages (@message). Dart writes a call as a name followed by its
// arguments, as siblings.
var callPatterns = map[string]string{
	"java": `(method_invocation name: (identifier) @name)
		(object_creation_expression type: (type_identifier) @name)
		(object_creation_expression type: (generic_type (type_identifier) @name))
		(object_creation_expression type: (scoped_type_identifier (type_identifier) @name .))
		(method_reference (_) (identifier) @name .)`,
	"kotlin": `(call_expression . (simple_identifier) @name)
		(call_expression . (navigation_expression (navigation_suffix (simple_identifier) @name) .))
		(callable_reference (simple_identifier) @name .)`,
	"swift": `(call_expression . (simple_identifier) @name)
		(call_expression . (navigation_expression (navigation_suffix (simple_identifier) @name) .))`,
	"objc": `(message_expression) @message
		(call_expression function: (identifier) @name)`,
	"dart": `(_ (identifier) @name . (selector (argument_part)))
		(_ (selector (unconditional_assignable_selector (identifier) @name)) . (selector (argument_part)))
		(_ (selector (conditional_assignable_selector (identifier) @name)) . (selector (argument_part)))
		(cascade_section (cascade_selector (identifier) @name) . (argument_part))
		(const_object_expression (type_identifier) @name)
		(const_object_expression (identifier) @name)
		(new_expression (type_identifier) @name)
		(new_expression (identifier) @name)`,
}

var callQueries sync.Map // language -> *sitter.Query

// calls is the call sites under root, in source order. A query matches them in
// the C tree, so only the nodes it names are copied to Go.
func calls(root *sitter.Node, src []byte, lang string) []Call {
	pattern, ok := callPatterns[lang]
	if !ok {
		return nil
	}
	q, ok := callQueries.Load(lang)
	if !ok {
		compiled, err := sitter.NewQuery([]byte(pattern), Grammar(lang))
		if err != nil {
			panic("tstree: " + lang + " call pattern: " + err.Error()) // a fixed string
		}
		q, _ = callQueries.LoadOrStore(lang, compiled)
	}
	query := q.(*sitter.Query)
	cursor := sitter.NewQueryCursor()
	defer cursor.Close()
	cursor.Exec(query, root)
	var out []Call
	add := func(n *sitter.Node, caller, callee string) {
		if callee != "" {
			out = append(out, Call{Caller: caller, Callee: callee, Line: int(n.StartPoint().Row) + 1})
		}
	}
	for {
		m, ok := cursor.NextMatch()
		if !ok {
			break
		}
		for _, c := range m.Captures {
			switch n := c.Node; query.CaptureNameForId(c.Index) {
			case "name":
				// A super call runs the parent's method: by name it would be
				// linked to every override beside this one.
				if !bytes.HasSuffix(bytes.TrimRight(src[:n.StartByte()], " \t\r\n"), []byte("super.")) {
					add(n, "", n.Content(src))
				}
			case "message":
				add(n, methodAround(n, src), objcMessageSelector(n, src))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Call) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// methodAround is the selector of the objective-c method that holds n, spelled
// as its element is.
func methodAround(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "method_definition" {
			return firstIdentifierLike(p, src)
		}
	}
	return ""
}

// objcMessageSelector joins the selector parts of a message_expression:
// [recv sel] and [recv sel:arg other:arg2]. The first non-bracket child is the
// receiver and is skipped; for a keyword message each identifier followed by
// ":" contributes "name:" and its argument expression is skipped. Returns ""
// when the node carries no selector (the grammar parses a bare [recv] into an
// empty method identifier).
func objcMessageSelector(n *sitter.Node, src []byte) string {
	children := make([]*sitter.Node, 0, n.ChildCount())
	for i := 0; i < int(n.ChildCount()); i++ {
		c := n.Child(i)
		if c.Type() == "[" || c.Type() == "]" {
			continue
		}
		children = append(children, c)
	}
	if len(children) == 0 {
		return ""
	}
	var sel strings.Builder
	parts := 0
	for i := 1; i < len(children); {
		c := children[i]
		if c.Type() != "identifier" {
			i++
			continue
		}
		name := strings.TrimSpace(c.Content(src))
		if i+1 < len(children) && children[i+1].Type() == ":" {
			sel.WriteString(name)
			sel.WriteString(":")
			parts++
			i += 2
			// Skip this keyword's argument expression(s).
			for i < len(children) && children[i].Type() != "identifier" && children[i].Type() != ":" {
				i++
			}
			continue
		}
		if parts == 0 {
			sel.WriteString(name)
			break
		}
		i++
	}
	return sel.String()
}
