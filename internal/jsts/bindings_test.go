package jsts

import (
	"strings"
	"testing"
)

// boundForms are the ways the grammar binds the name Error again, one a line.
// Run with Base a class and "@@" a class that extends Error, each gives an heir
// of Base: that is what makes it a binding. "jsx:" is read as JSX.
var boundForms = []string{
	// Declarations.
	"{ const Error = Base; @@ }",
	"{ let a = 1, Error = Base; @@ }",
	"{ var a = f(1, 2), b = [3, 4], Error = Base; @@ }",
	"{ let Error; Error = Base; @@ }",
	"{ const { Error } = { Error: Base }; @@ }",
	"{ const [a, Error] = [1, Base]; @@ }",
	"{ const { Error }: any = { Error: Base }; @@ }",
	"{ const [Error]: any = [Base]; @@ }",
	"{ const a = 1, { x: Error } = { x: Base }; @@ }",
	// Formal parameters.
	"function f(Error) { @@ } f(Base)",
	"function f(a, Error = Base) { @@ } f()",
	"function f(...Error) { Error = Error[0]; @@ } f(Base)",
	"function f({ Error }) { @@ } f({ Error: Base })",
	"function f({ a: Error }) { @@ } f({ a: Base })",
	"function f({ a: { b: Error } }) { @@ } f({ a: { b: Base } })",
	"function f({ a: [Error] }) { @@ } f({ a: [Base] })",
	"function f({ Error = Base }) { @@ } f({})",
	"function f({ a: Error = Base }) { @@ } f({})",
	"function f({ x = 1, Error }) { @@ } f({ Error: Base })",
	"function f({ [k()]: Error }) { @@ } function k() { return 'a' } f({ a: Base })",
	"function f({ 'a b': Error }) { @@ } f({ 'a b': Base })",
	"function f({ 1: Error }) { @@ } f({ 1: Base })",
	"function f({ a, ...Error }) { Error = Error.b; @@ } f({ b: Base })",
	"function f([Error]) { @@ } f([Base])",
	"function f([, Error]) { @@ } f([1, Base])",
	"function f([Error] = [Base]) { @@ } f()",
	"function f(a, [[Error]]) { @@ } f(1, [[Base]])",
	"function f({ Error }: any = {}) { @@ } f({ Error: Base })",
	"const f = ({ Error }) => { @@ }; f({ Error: Base })",
	"const f = async ([Error]) => { @@ }; f([Base])",
	"const f = function* ({ Error }) { @@ }; f({ Error: Base }).next()",
	"const o = { m({ Error }) { @@ } }; o.m({ Error: Base })",
	"class C { constructor([Error]) { @@ } } new C([Base])",
	"class C { set p({ Error }) { @@ } } new C().p = { Error: Base }",
	"class C { static m({ Error }) { @@ } } C.m({ Error: Base })",
	"ts: class C { constructor(private readonly Error: any) { @@ } } new C(Base)",
	"ts: class C { m(@dec() Error: any) { @@ } } new C().m(Base)",
	"ts: class C { m(@dec Error: any) { @@ } } new C().m(Base)",
	"ts: class C { m(@a.dec({ x: 1 }) @b() { Error }: any) { @@ } } new C().m({ Error: Base })",
	"ts: class C { constructor(@Inject(T) private Error: any) { @@ } } new C(Base)",
	// For and catch bindings.
	"for (const Error of [Base]) { @@ }",
	"for (const [Error] of [[Base]]) { @@ }",
	"for (let { a: Error } of [{ a: Base }]) { @@ }",
	"for (Error of [Base]) { @@ }",
	"for ([Error] of [[Base]]) { @@ }",
	"for ({ Error } of [{ Error: Base }]) { @@ }",
	"async function f() { for await (Error of [Base]) { @@ } } f()",
	"try { throw Base } catch (Error) { @@ }",
	"try { throw { Error: Base } } catch ({ Error }) { @@ }",
	"try { throw [Base] } catch ([Error]) { @@ }",
	"try { throw { a: Base } } catch ({ a: Error }) { @@ }",
	// Assignment without a declaration.
	"Error = Base; @@",
	"({ Error } = { Error: Base }); @@",
	"({ a: Error } = { a: Base }); @@",
	"({ a: { b: Error } } = { a: { b: Base } }); @@",
	"[Error] = [Base]; @@",
	"[o.x, , ...Error] = [1, 2, Base]; Error = Error[0]; @@",
	"let a; [a, Error] = [1, Base]; @@",
	"Error = null; Error ||= Base; @@",
	"Error &&= Base; @@",
	"Error = null; Error ??= Base; @@",
	"(Error) = Base; @@",
	"ts: (Error as any) = Base; @@",
	"ts: Error! = Base; @@",
	"let a = Error = Base; @@",
	"f(Error = Base); function f() {} @@",
	"switch (1) { case 1: Error = Base; @@ }",
	"switch (1) { default: Error = Base; @@ }",
	"switch (1) { case x.y: Error = Base; @@ } var x",
	"false ? f() : Error = Base; @@",
	"false ? a.b : Error = Base; var a; @@",
	// Names of functions and classes.
	"{ function Error() {} Object.setPrototypeOf(Error, Base); @@ }",
	"(function () { class Error extends Base {} ; @@ })()",
	"do [Error] = [Base]; while (0); @@",
	"if (1) [Error] = [Base]; else [Error] = [0]; @@",
	"{ let a, [Error] = [1, Base]; @@ }",
	"ts: const f = ({ a: Error }: { a: any }): { b: number } | void => { @@ }; f({ a: Base })",
	"ts: function f(cb: (x: number) => void, { Error }: any) { @@ } f(0, { Error: Base })",
	"ts: class C { s: string\n m(a = new Map<string, number>(), [Error] = [Base]) { @@ } } new C().m()",
	"ts: class C { m(@(dec()) Error: any) { @@ } } new C().m(Base)",
	"ts: class C { m(@dec<T>() Error: any) { @@ } } new C().m(Base)",
	"void [Error] = [Base]; @@",
	// A later declarator, typed or not.
	"ts: { const a = 1, { Error }: any = { Error: Base }; @@ }",
	"ts: { let a = 1, [Error]: any[] = [Base]; @@ }",
	"ts: { let a = 1, Error: any = Base; @@ }",
	"ts: { const a = new Map<string, number>(), { Error }: Record<string, any> = { Error: Base }; @@ }",
	// A target after a line break, a label, a chain in a field.
	"ts: { let q: any\n[Error] = [Base]; @@ }",
	"ts: const q = 1 as number\n[Error] = [Base]; @@",
	"var x\n[Error] = [Base]; @@",
	"debugger\n[Error] = [Base]; @@",
	"for (const i of [0]) { if (i) break\n[Error] = [Base]; @@ }",
	"var is = 1, q = is\nError = Base; @@",
	"var o = { type: 1 }, q = o.type\nError = Base; @@",
	"let q = 1; lbl: Error = Base; @@",
	"{ lbl: Error = Base; @@ }",
	"{} lbl: Error = Base; @@",
	"var b = 1; switch (1) { case 0, b: Error = Base; @@ }",
	"class K { x = Error = Base } new K(); @@",
	"class K { x = false ? 1 : Error = Base } new K(); @@",
	// Wrapped targets, for heads, exports.
	"ts: (<any>Error) = Base; @@",
	"ts: [<any>Error] = [Base]; @@",
	"ts: (Error as any)! = Base; @@",
	"for ((Error) of [Base]) { @@ }",
	"ts: for (Error! of [Base]) { @@ }",
	"ts: for ((Error as any) of [Base]) { @@ }",
	"export default [Error] = [Base]; @@",
	// A member of a namespace shadows what the module declares under its name.
	"ts: class Error {} namespace W { export const Error = Base; @@ }",
	"ts: namespace W { export const Error = Base; @@ } class Error {}",
	// A value in an object literal is no annotation.
	"var o = { a: 1, k: Error = Base }; @@",
	"var o = { a: 1, k: () => [Error] = [Base] }; o.k(); @@",
	// JSX files.
	"jsx: function V({ Error }) { @@ return <div title='a'>x</div> } V({ Error: Base })",
	"jsx: const V = ({ a: Error }) => { @@ return <b>{1}</b> }; V({ a: Base })",
}

// usedForms name Error and bind it nowhere: the global stays the global.
var usedForms = []string{
	"const s: Error = make()",
	"let a: number, b: Error = x",
	"function f(a?: Error = x) {}",
	"class C { a: string\n b: Error = x }",
	"class C { b?: Error = x; static c: Error = y }",
	"class C { Error = 1 }",
	"class C { static Error = 1; readonly a = 2 }",
	"const x: { a: Error } = y",
	"const x: [Error] = y",
	"const x: A | Error = y",
	"const x: typeof Error = Error",
	"class C { client: Error = new Error() }",
	"class C { a: string\n b: { c: Error } = x }",
	"class C { b: [Error] = x; c?: Error = y }",
	"class C { a = 1\n Error = 2 }",
	"o = { a, [Error]: 1 }",
	"x.default[Error] = 1",
	"let a: () => [Error] = x",
	"let a: new () => { e: Error } = x",
	"let b: number, a: (v: number) => { e: Error } = x",
	"class Error {}\n namespace Error { export const a = 1 }\n interface Error { a: 1 }",
	"const x: number | { a: Error } = y",
	"let a: [x: Error] = y",
	"function f(b?: { c: Error } = {}) {}",
	"import Error = require('./e')",
	"o[i][Error] = f()[Error] = 1",
	"function f<T extends Error = X>() {}",
	"x[Error] = 1",
	"a.Error = 1",
	"a[Error] = [Error]",
	"for (a[Error] of x) {}",
	"for (const a of Error) {}",
	"const x = { a: Error }",
	"const { a = Error } = o",
	"function f({ a = Error }) {}",
	"o = { [Error]: 1 }",
	"if (a == Error) {}",
	"if (a >= Error) {}",
	"x = c ? y : Error",
	"switch (x) { case Error: break }",
	"const f = (): Error => new Error()",
	"jsx: const v = <C title={Error} />",
	"jsx: const v = <C Error={1} />",
	"jsx: const v = <p>Error = 1</p>",
}

func TestHeritageSeesEveryBinding(t *testing.T) {
	read := func(form string) (*Heritage, bool) {
		src, jsx := strings.CutPrefix(form, "jsx: ")
		src = strings.TrimPrefix(src, "ts: ")
		return ReadHeritage(strings.ReplaceAll(src, "@@", "return class extends Error {}"), jsx)
	}
	for _, form := range boundForms {
		if h, ok := read(form); !ok || !h.Rebound["Error"] {
			t.Errorf("not seen: %q", form)
		}
	}
	for _, form := range usedForms {
		if h, ok := read(form); !ok || h.Rebound["Error"] {
			t.Errorf("a use is read as a binding: %q", form)
		}
	}
}

// A name may be written with a unicode escape, which is not read: the file is
// not read as what it is.
func TestHeritageEscapedNameIsNotRead(t *testing.T) {
	if _, ok := ReadHeritage("Err\\u006fr = Base", false); ok {
		t.Error("an escaped name is read")
	}
}
