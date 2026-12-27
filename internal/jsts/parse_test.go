package jsts

import "testing"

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
