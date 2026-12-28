package core_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A compact search of three words or more lists enough rows to choose from by
// meaning, weak ones too; a shorter search and a set limit stay as they are.
func TestCompactLongSearchListsRowsToChooseFrom(t *testing.T) {
	var src strings.Builder
	src.WriteString("package a\n\n// parcelWeigher weighs a parcel on the depot scale.\nfunc parcelWeigher() {}\n")
	for i := range 40 {
		fmt.Fprintf(&src, "\n// Step%02d moves one parcel.\nfunc Step%02d() {}\n", i, i)
	}
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n", "a/a.go": src.String()})

	rows := func(req core.QueryRequest) int { return strings.Count("\n"+compactText(t, e, req), "\na/a.go:") }
	for _, tc := range []struct {
		query       string
		limit, want int
	}{
		{"parcel depot scale", 0, 30},
		{"parcel depot", 0, 5},
		{"parcel depot scale", 12, 5},
		{"parcel depot scale", 3, 3},
	} {
		if got := rows(core.QueryRequest{Query: tc.query, Limit: tc.limit}); got != tc.want {
			t.Errorf("%q limit %d: %d rows, want %d", tc.query, tc.limit, got, tc.want)
		}
	}
	// The JSON answer keeps its own default.
	out, err := e.Query(context.Background(), core.QueryRequest{Query: "parcel depot scale"})
	if err != nil {
		t.Fatal(err)
	}
	if hits, _ := out["hits"].([]map[string]any); len(hits) != 5 {
		t.Errorf("JSON answer: %d hits", len(hits))
	}
}
