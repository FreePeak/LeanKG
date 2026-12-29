package index

import (
	"context"
	"slices"
	"testing"
)

// The variable of a range has the element type of what is ranged: a slice,
// array, map or channel, written as a parameter, a struct field, a call result,
// a literal or a named container type.
func TestRangeVariableReceiversResolve(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"go.mod": "module ex\n",
		"box/box.go": `package box

type Item struct{}

func (Item) Weigh() {}

type Items []Item

type Store struct {
	list  []*Item
	byID  map[string]Item
	queue chan Item
	named Items
}

func all() []Item { return nil }

func (s *Store) rows() map[int]*Item { return nil }
`,
		"use/use.go": `package use

import "ex/box"

type Holder struct{ items []box.Item }

func Slice(xs []box.Item) {
	for _, x := range xs {
		x.Weigh()
	}
}

func Variadic(xs ...*box.Item) {
	for _, x := range xs {
		x.Weigh()
	}
}

func Array(xs [3]box.Item) {
	for _, x := range xs {
		x.Weigh()
	}
}

func Map(m map[string]box.Item) {
	for _, x := range m {
		x.Weigh()
	}
}

func Chan(ch <-chan box.Item) {
	for x := range ch {
		x.Weigh()
	}
}

func Field(h Holder) {
	for _, x := range h.items {
		x.Weigh()
	}
}

func Literal() {
	for _, x := range []box.Item{{}} {
		x.Weigh()
	}
}

func Named(xs box.Items) {
	for _, x := range xs {
		x.Weigh()
	}
}

func Index(xs []box.Item) { xs[0].Weigh() }
`,
		"box/use.go": `package box

func (s *Store) Fields() {
	for _, x := range s.list {
		x.Weigh()
	}
	for _, y := range s.byID {
		y.Weigh()
	}
	for z := range s.queue {
		z.Weigh()
	}
	for _, n := range s.named {
		n.Weigh()
	}
}

func Results(s *Store) {
	for _, x := range all() {
		x.Weigh()
	}
	for _, y := range s.rows() {
		y.Weigh()
	}
}
`,
	})
	st := newParityStore(t)
	index(t, st, dir)

	in, err := st.Incoming(context.Background(), "box/box.go::Item.Weigh")
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]int{}
	for _, r := range in {
		if r.RelType == "calls" {
			list, _ := r.Metadata["lines"].([]any)
			lines[r.Source] = max(1, len(list))
		}
	}
	var got []string
	for src := range lines {
		got = append(got, src)
	}
	slices.Sort(got)
	want := []string{"box/use.go::Results", "box/use.go::Store.Fields", "use/use.go::Array", "use/use.go::Chan",
		"use/use.go::Field", "use/use.go::Index", "use/use.go::Literal", "use/use.go::Map", "use/use.go::Named",
		"use/use.go::Slice", "use/use.go::Variadic"}
	if !slices.Equal(got, want) {
		t.Fatalf("callers = %v\nwant %v", got, want)
	}
	for src, n := range map[string]int{"box/use.go::Store.Fields": 4, "box/use.go::Results": 2} {
		if lines[src] != n {
			t.Errorf("%s: %d call lines, want %d", src, lines[src], n)
		}
	}
}
