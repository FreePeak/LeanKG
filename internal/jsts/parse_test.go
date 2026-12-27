package jsts

import (
	"maps"
	"testing"
)

// Indexed files are untrusted text: a parse of any bytes ends without a panic.
func FuzzParse(f *testing.F) {
	f.Add([]byte("export default class A<T> extends B { m = (x: T) => <p a={x}>{`${x}`}</p> }"), true)
	f.Add([]byte("const {a: {b}, ...c} = require('d'); module.exports = { a, b() {} }"), false)
	f.Add([]byte("import x, * as y from 'z'; type T = <U>(u: U) => U extends V ? W : never"), false)
	f.Add([]byte("<a><b c=<d/> {...e}></a> ( { [ ` ${ /* <"), true)
	f.Add([]byte("as"), false)
	f.Fuzz(func(_ *testing.T, src []byte, jsx bool) {
		Parse(src, jsx, true)
		Parse(src, jsx, false)
	})
}

// A module name bound to one of a few library calls is a definition; other
// calls stay values, or every constant would be an element.
func TestFactoryNames(t *testing.T) {
	src := `import { create } from 'zustand'
import { make } from './make'
export const useStore = create<State>()((set) => ({}))
export const appRouter = t.router({})
export const api = createTRPCRouter({})
export const useCart = defineStore('cart', {})
export const load = createAsyncThunk('load', fetchAll)
const plain = make({})
const chained = createAsyncThunk('x', f).pending
const object = Object.create(null)
const express = router()
function inner() { const local = defineStore('x', {}) }
`
	got := map[string]string{}
	for _, d := range Parse([]byte(src), false, true).Defs {
		got[d.Name] = d.Kind
	}
	want := map[string]string{"useStore": "function", "appRouter": "constant", "api": "constant", "useCart": "function", "load": "function", "inner": "function"}
	if !maps.Equal(got, want) {
		t.Errorf("definitions %v, want %v", got, want)
	}
}
