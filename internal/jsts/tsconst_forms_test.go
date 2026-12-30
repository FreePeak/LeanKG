package jsts

import "testing"

// Which exported values are a symbol, and which of those are data.
func TestExportedConstantForms(t *testing.T) {
	for value, want := range map[string]string{
		"[1]": "data", "'a'": "data", "-1": "data", "true": "data", "[1] as const": "data", "`a`": "data",
		"new Map()": "built", "{ a: 1 }": "built", "Object.freeze({ a: 1 })": "built",
		"<const>[1]": "none", "([1])": "none", "1 + 2": "none", "other": "none", "null": "none",
	} {
		got := "none"
		for _, s := range Parse([]byte("export const X = "+value+"\n"), false, true).Symbols {
			if s.Name == "X" {
				got = map[bool]string{true: "data", false: "built"}[s.Data]
			}
		}
		if got != want {
			t.Errorf("%s: %s, want %s", value, got, want)
		}
	}
}
