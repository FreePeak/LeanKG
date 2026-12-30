package core

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// AnswerState is what a structured answer says of its own completeness.
type AnswerState struct {
	Unresolved bool // the symbol is unknown
	Stale      bool // the index was behind the code, or could not be checked
	Open       bool // lists possible sites, or what it did not search
	Incomplete bool // truncated, or lists what it could not resolve
}

// ReadState reads the fields of a structured answer, as the engine holds it or
// decoded from JSON. It is their one reader: the answer mark and the dashboard
// both use it. No field set does not show that every use was checked.
func ReadState(m map[string]any) AnswerState {
	var s AnswerState
	if v, ok := m["resolved"].(bool); ok && !v {
		s.Unresolved = true
	}
	_, outdated := m[outdatedField]
	s.Stale = outdated || fmt.Sprint(m["head_sync"]) == fmt.Sprint(store.HeadSyncStale) ||
		fmt.Sprint(m["freshness"]) == fmt.Sprint(store.FreshnessPossiblyStale)
	for k, v := range m {
		switch {
		case k == "not_searched", strings.HasPrefix(k, "possible"):
			s.Open = s.Open || holds(v)
		case k == "truncated", strings.HasSuffix(k, "_truncated"), strings.HasPrefix(k, "unresolved"):
			s.Incomplete = s.Incomplete || holds(v)
		}
	}
	return s
}

// holds reports that v says something: a list with an entry, or a value that
// is not zero.
func holds(v any) bool {
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Slice, reflect.Map:
		return r.Len() > 0
	}
	return r.IsValid() && !r.IsZero()
}
