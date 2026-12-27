package core_test

// Small projects in the way each framework is written, with the true callers and
// callees marked by hand. The rule, for every question: each real use is listed
// as a caller, listed as possible, or the answer does not say "complete"; and no
// listed caller is wrong.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// frameworkProject is one project. In src "-- name --" starts a file, and a
// BACKTICK stands for the character; a trailing "//@a,b" marks its line as a real use of a and b; "?a" marks a line
// that may be listed for a and need not be. Markers are cut before indexing.
//
// open lists the asks whose answer is known to break the rule; one that starts
// to hold it fails the test until it is taken off.
//
// ask holds "file::Name" for the callers of it, marked by its last name or by
// the key after "=", and "> file::seed file::Name ..." for the callees of seed.
type frameworkProject struct {
	name, src string
	ask, open []string
}

type markedProject struct {
	files map[string]string
	uses  map[string]map[string]bool // key -> "file:line" -> required
}

func readMarked(src string) markedProject {
	p := markedProject{files: map[string]string{}, uses: map[string]map[string]bool{}}
	file, line := "", 0
	src = strings.ReplaceAll(src, "BACKTICK", "\x60")
	for _, text := range strings.Split(strings.Trim(src, "\n"), "\n") {
		if name, ok := strings.CutPrefix(text, "-- "); ok && strings.HasSuffix(name, " --") {
			file, line = strings.TrimSuffix(name, " --"), 0
			continue
		}
		line++
		text, marks, _ := strings.Cut(text, "//@")
		for _, key := range strings.FieldsFunc(marks, func(r rune) bool { return r == ',' || r == ' ' }) {
			key, optional := strings.CutPrefix(key, "?")
			if p.uses[key] == nil {
				p.uses[key] = map[string]bool{}
			}
			p.uses[key][fmt.Sprintf("%s:%d", file, line)] = !optional
		}
		p.files[file] += strings.TrimRight(text, " ") + "\n"
	}
	return p
}

func lastName(qn string) string {
	return qn[strings.LastIndexAny(qn, ".:")+1:]
}

// verdict is what one answer did with the truth.
type verdict struct {
	missed, wrong []string // real uses a "complete" answer lacks; wrong callers
	exact         bool     // every real use is listed
	unknown       bool     // the symbol is no element
}

// saysComplete is what the compact answer's header says.
func saysComplete(r core.Relations) bool {
	return r.PossibleTotal == 0 && r.UncommittedTotal == 0 && !r.Unverified && !r.Partial && !(r.ByFramework && r.Total == 0)
}

func judge(t *testing.T, e *core.Engine, p markedProject, ask string) verdict {
	t.Helper()
	verb, symbol, key, wanted := "callers", ask, "", []string(nil)
	if rest, ok := strings.CutPrefix(ask, "> "); ok {
		f := strings.Fields(rest)
		verb, symbol, wanted = "callees", f[0], f[1:]
	} else {
		symbol, key, _ = strings.Cut(ask, "=")
		if key == "" {
			key = lastName(symbol)
		}
		if len(p.uses[key]) == 0 && !strings.HasPrefix(ask, symbol+"=none") {
			t.Fatalf("%s: no line is marked %q", ask, key)
		}
	}
	got, err := e.Relations(context.Background(), verb, symbol, 0, 100, "")
	var unknown *core.UnknownSymbolError
	if errors.As(err, &unknown) {
		return verdict{unknown: true}
	}
	if err != nil {
		t.Fatalf("%s: %v", ask, err)
	}
	if len(got.Candidates) > 0 || len(got.Groups) > 0 {
		t.Fatalf("%s: ambiguous symbol", ask)
	}
	possible := map[string]bool{}
	for _, s := range got.Possible {
		site, _, _ := strings.Cut(s, " | ")
		possible[site] = true
	}
	out := verdict{exact: true}
	miss := func(what string) {
		out.exact = false
		if saysComplete(got) {
			out.missed = append(out.missed, what)
		}
	}
	listed := map[string]bool{}
	if verb == "callees" {
		for _, r := range got.Rows {
			listed[r.Symbol] = true
			if !slices.Contains(wanted, r.Symbol) {
				out.wrong = append(out.wrong, r.Symbol)
			}
		}
		file, _, _ := strings.Cut(symbol, "::")
		for _, w := range wanted {
			named := false
			for site := range p.uses[lastName(w)] {
				named = named || strings.HasPrefix(site, file+":") && possible[site]
			}
			if !listed[w] && !named {
				miss(w)
			}
		}
		return out
	}
	for _, r := range got.Rows {
		for _, line := range r.Lines {
			site := fmt.Sprintf("%s:%d", r.File, line)
			listed[site] = true
			if _, ok := p.uses[key][site]; !ok {
				out.wrong = append(out.wrong, site+" "+r.Symbol)
			}
		}
	}
	for _, site := range slices.Sorted(maps.Keys(p.uses[key])) {
		if p.uses[key][site] && !listed[site] && !possible[site] {
			miss(site)
		}
	}
	return out
}

func TestScriptFrameworkRelations(t *testing.T) {
	results := make([][]verdict, len(frameworkProjects))
	t.Run("projects", func(t *testing.T) {
		for i, pr := range frameworkProjects {
			t.Run(pr.name, func(t *testing.T) {
				t.Parallel()
				p := readMarked(pr.src)
				e := engineOver(t, p.files)
				for _, ask := range pr.ask {
					v := judge(t, e, p, ask)
					results[i] = append(results[i], v)
					switch broken, open := len(v.missed)+len(v.wrong) > 0, slices.Contains(pr.open, ask); {
					case broken && !open:
						t.Errorf("%s: says complete without %v, wrong %v", ask, v.missed, v.wrong)
					case !broken && open:
						t.Errorf("%s: holds the rule now, take it off open", ask)
					}
					if v.unknown {
						t.Logf("%s: no such element", ask)
					} else if !v.exact {
						t.Logf("%s: not every use listed", ask)
					}
				}
			})
		}
	})
	// The score by framework, the part of a project's name before the slash.
	type score struct{ projects, asked, falseComplete, wrong, exact, unknown int }
	by, all := map[string]*score{}, &score{}
	for i, pr := range frameworkProjects {
		group, _, _ := strings.Cut(pr.name, "/")
		if by[group] == nil {
			by[group] = &score{}
		}
		for _, s := range []*score{by[group], all} {
			s.projects++
			for _, v := range results[i] {
				s.asked++
				s.falseComplete += min(len(v.missed), 1)
				s.wrong += min(len(v.wrong), 1)
				if v.exact {
					s.exact++
				}
				if v.unknown {
					s.unknown++
				}
			}
		}
	}
	for _, group := range slices.Sorted(maps.Keys(by)) {
		t.Logf("%-10s %+v", group, *by[group])
	}
	t.Logf("%-10s %+v", "all", *all)
}

var frameworkProjects = []frameworkProject{
	{name: "values/stored-in-instance", src: `
-- queue.ts --
export class Queue {
  constructor(private readonly worker: (j: string) => void) {}
  drain() {
    this.worker('a') //@process
  }
}
-- jobs.ts --
import { Queue } from './queue'
function process(j: string) {}
export const queue = new Queue(process) //@process,Queue
`, ask: []string{"jobs.ts::process", "queue.ts::Queue"}},

	{name: "values/compose", src: `
-- compose.ts --
export const compose = (...fns: any[]) => (x: any) => fns.reduceRight((acc, f) => f(acc), x) //@trim,upper
-- text.ts --
import { compose } from './compose'
export const trim = (s: string) => s.trim()
export const upper = (s: string) => s.toUpperCase()
export const clean = compose(upper, trim) //@trim,upper,compose
`, ask: []string{"text.ts::trim", "text.ts::upper"}},

	{name: "values/forwarded-twice", src: `
-- lock.ts --
export function locked(task: () => void) {
  task() //@flush
}
export function guarded(fn: () => void) {
  locked(fn) //@locked
}
-- app.ts --
import { guarded } from './lock'
function flush() {}
export const stop = () => guarded(flush) //@flush,guarded
`, ask: []string{"app.ts::flush"}},

	{name: "react/spread-forward", src: `
-- Button.tsx --
export function Button(props: any) {
  return <button onClick={() => props.onPress()} /> //@send
}
export function Primary(props: any) {
  return <Button {...props} /> //@Button
}
-- Form.tsx --
import { Primary } from './Button'
function send() {}
export const Form = () => <Primary onPress={send} /> //@send,Primary
`, ask: []string{"Form.tsx::send"}},

	{name: "angular/multiline-template", src: `
-- hero.component.ts --
import { Component } from '@angular/core'
@Component({
  selector: 'app-hero',
  template: BACKTICK
    <h2>{{ title() }}</h2> //@title
    <input (keyup.enter)="rename($event)" /> //@rename
  BACKTICK,
})
export class HeroComponent {
  title() {
    return 'a'
  }
  rename(e: any) {}
}
`, ask: []string{"hero.component.ts::HeroComponent.title", "hero.component.ts::HeroComponent.rename"}},

	{name: "react/class-component", src: `
-- Button.tsx --
import React from 'react'
export class Button extends React.Component<any> {
  handle = () => {
    this.props.onPress() //@submit
  }
  render() {
    return <button onClick={this.handle} /> //@handle
  }
}
-- Form.tsx --
import React from 'react'
import { Button } from './Button'
export class Form extends React.Component {
  submit() {}
  render() {
    return <Button onPress={this.submit.bind(this)} /> //@submit,Button
  }
}
`, ask: []string{"Form.tsx::Form.submit", "Button.tsx::Button", "Button.tsx::Button.handle"}},

	{name: "react/custom-hook-argument", src: `
-- useInterval.ts --
import { useEffect, useRef } from 'react'
export function useInterval(callback: () => void, ms: number) {
  const saved = useRef(callback)
  useEffect(() => {
    const id = setInterval(() => saved.current(), ms) //@tick
    return () => clearInterval(id)
  }, [ms])
}
export function useEvent(handler: () => void) {
  return () => handler() //@poll
}
-- Clock.tsx --
import { useInterval, useEvent } from './useInterval'
function tick() {}
function poll() {}
export function Clock() {
  useInterval(tick, 10) //@tick,useInterval
  const run = useEvent(poll) //@poll,useEvent
  return <button onClick={run} />
}
`, ask: []string{"Clock.tsx::tick", "Clock.tsx::poll"}},

	{name: "react/hook-returns", src: `
-- useToggle.ts --
import { useCallback, useState } from 'react'
export function useToggle(initial = false) {
  const [on, setOn] = useState(initial)
  const toggle = useCallback(() => setOn((v) => !v), [])
  const close = () => setOn(false)
  return { on, toggle, close } //@toggle,close
}
-- Menu.tsx --
import { useToggle } from './useToggle'
export function Menu() {
  const { on, toggle, close } = useToggle() //@useToggle
  return (
    <div onMouseLeave={close}> //@close
      <button onClick={toggle}>menu</button> //@toggle
      {on && <ul />}
    </div>
  )
}
-- Panel.tsx --
import { useToggle } from './useToggle'
export function Panel() {
  const panel = useToggle(true) //@useToggle
  function onKey(e: any) {
    if (e.key === 'Escape') panel.close() //@close
    else panel.toggle() //@toggle
  }
  return <div onKeyDown={onKey} /> //@onKey
}
`, ask: []string{"useToggle.ts::useToggle", "useToggle.ts::toggle", "useToggle.ts::close", "Panel.tsx::onKey"}},

	{name: "react/hook-tuple", src: `
-- useCart.ts --
import { useState } from 'react'
export function useCart() {
  const [items, setItems] = useState<string[]>([])
  function add(id: string) {
    setItems((xs) => [...xs, id])
  }
  const clear = () => setItems([])
  return [items, add, clear] as const //@add,clear
}
-- Shop.tsx --
import { useCart } from './useCart'
export function Shop() {
  const [items, addItem, empty] = useCart() //@useCart
  return (
    <>
      <button onClick={() => addItem('a')}>add</button> //@add
      <button onClick={empty}>clear {items.length}</button> //@clear
    </>
  )
}
`, ask: []string{"useCart.ts::add", "useCart.ts::clear", "useCart.ts::useCart"}},

	{name: "react/context", src: `
-- auth.tsx --
import { createContext, useContext, useState } from 'react'
import { postLogin } from './api'
const AuthContext = createContext<any>(null)
export function AuthProvider({ children }: any) {
  const [user, setUser] = useState(null)
  const login = async (name: string) => setUser(await postLogin(name)) //@postLogin
  function logout() {
    setUser(null)
  }
  return <AuthContext.Provider value={{ user, login, logout }}>{children}</AuthContext.Provider> //@login,logout
}
export function useAuth() {
  return useContext(AuthContext)
}
-- api.ts --
export async function postLogin(name: string) {
  return { name }
}
-- Login.tsx --
import { useAuth } from './auth'
export function Login() {
  const { login } = useAuth() //@useAuth
  return <button onClick={() => login('a')}>in</button> //@login
}
-- Header.tsx --
import { useAuth } from './auth'
export function Header() {
  const auth = useAuth() //@useAuth
  return <button onClick={auth.logout}>out</button> //@logout
}
-- main.tsx --
import { AuthProvider } from './auth'
import { Login } from './Login'
export const root = (
  <AuthProvider> //@AuthProvider
    <Login /> //@Login
  </AuthProvider> //@?AuthProvider
)
`, ask: []string{"auth.tsx::login", "auth.tsx::logout", "api.ts::postLogin", "auth.tsx::useAuth", "auth.tsx::AuthProvider"}},

	{name: "react/memo", src: `
-- Row.tsx --
import { memo } from 'react'
function Row({ label }: { label: string }) {
  return <li>{label}</li>
}
export default memo(Row) //@?Row
-- Cell.tsx --
import React from 'react'
export const Cell = React.memo(function CellView({ v }: any) {
  return <td>{v}</td>
})
-- Table.tsx --
import Line from './Row'
import { Cell } from './Cell'
export function Table({ rows }: any) {
  return <ul>{rows.map((r: string) => <Line key={r} label={r} />)}<Cell v={1} /></ul> //@Row,Cell
}
`, ask: []string{"Row.tsx::Row", "Cell.tsx::Cell"}},

	{name: "react/forward-ref", src: `
-- Input.tsx --
import { forwardRef, useImperativeHandle, useRef } from 'react'
export const Input = forwardRef<any, any>((props, ref) => {
  const el = useRef<HTMLInputElement>(null)
  function focus() {
    el.current?.focus()
  }
  useImperativeHandle(ref, () => ({ focus })) //@focus
  return <input ref={el} {...props} />
})
export const Area = forwardRef(function AreaView(props: any, ref: any) {
  return <textarea ref={ref} />
})
-- Form.tsx --
import { useRef } from 'react'
import { Input, Area } from './Input'
export function Form() {
  const ref = useRef<any>(null)
  const jump = () => ref.current?.focus() //@focus
  return (
    <>
      <Input ref={ref} /> //@Input
      <Area /> //@Area
      <button onClick={jump}>go</button> //@jump
    </>
  )
}
`, ask: []string{"Input.tsx::Input", "Input.tsx::focus", "Input.tsx::Area", "Form.tsx::jump"}},

	{name: "react/compound", src: `
-- Tabs.tsx --
function Item({ id }: any) {
  return <li>{id}</li>
}
function Panel({ id }: any) {
  return <section>{id}</section>
}
export function Tabs({ children }: any) {
  return <div>{children}</div>
}
Tabs.Item = Item //@Item,Tabs
Tabs.Panel = Panel //@Panel,Tabs
-- Page.tsx --
import { Tabs } from './Tabs'
export function Page() {
  return (
    <Tabs> //@Tabs
      <Tabs.Item id="a" /> //@Item,Tabs
      <Tabs.Panel id="a" /> //@Panel,Tabs
    </Tabs> //@?Tabs
  )
}
`, ask: []string{"Tabs.tsx::Item", "Tabs.tsx::Panel", "Tabs.tsx::Tabs"}},

	{name: "react/compound-assign", src: `
-- Card.tsx --
import { Header, Body } from './parts'
function Root({ children }: any) {
  return <article>{children}</article>
}
export const Card = Object.assign(Root, { Header, Body }) //@Root,Header,Body
-- parts.tsx --
export function Header() {
  return <header />
}
export function Body() {
  return <div />
}
-- View.tsx --
import { Card } from './Card'
export const View = () => (
  <Card> //@Root
    <Card.Header /> //@Header,?Root
    <Card.Body /> //@Body,?Root
  </Card> //@?Root
)
`, ask: []string{"parts.tsx::Header", "parts.tsx::Body", "Card.tsx::Root"}},

	{name: "react/props-callback", src: `
-- Editor.tsx --
import { Toolbar } from './Toolbar'
export function save() {
  return true
}
export function discard() {}
export function Editor() {
  return <Toolbar onDone={save} onCancel={discard} /> //@save,discard,Toolbar
}
-- Toolbar.tsx --
export function Toolbar(props: { onDone: () => void; onCancel: () => void }) {
  return (
    <div>
      <button onClick={() => props.onDone()}>ok</button> //@save
      <button onClick={props.onCancel}>no</button> //@discard
    </div>
  )
}
`, ask: []string{"Editor.tsx::save", "Editor.tsx::discard", "Toolbar.tsx::Toolbar"}},

	{name: "react/props-destructured", src: `
-- List.tsx --
export function List({ items, onSelect, renderItem }: any) {
  return items.map((i: any) => (
    <li key={i} onClick={() => onSelect(i)}> //@pick
      {renderItem(i)} //@label
    </li>
  ))
}
-- App.tsx --
import { List } from './List'
import { label, pick } from './util'
export default function App() {
  return <List items={[1]} onSelect={pick} renderItem={label} /> //@List,pick,label
}
-- util.ts --
export function pick(i: number) {}
export function label(i: number) {
  return String(i)
}
`, ask: []string{"util.ts::pick", "util.ts::label", "List.tsx::List"}},

	{name: "react/props-renamed", src: `
-- Dialog.tsx --
export function Dialog({ onConfirm: confirm }: { onConfirm: (ok: boolean) => void }) {
  return <button onClick={() => confirm(true)}>ok</button> //@remove
}
-- Files.tsx --
import { Dialog } from './Dialog'
import { remove } from './fs'
export function Files() {
  return <Dialog onConfirm={remove} /> //@remove,Dialog
}
-- fs.ts --
export function remove(ok: boolean) {}
`, ask: []string{"fs.ts::remove", "Dialog.tsx::Dialog"}},

	{name: "react/effects-reducer", src: `
-- reducer.ts --
export function reducer(state: number, action: { type: string }) {
  return action.type === 'inc' ? bump(state) : state //@bump
}
function bump(n: number) {
  return n + 1
}
export const init = (n: number) => n
-- Counter.tsx --
import { useEffect, useMemo, useReducer } from 'react'
import { reducer, init } from './reducer'
import { track, format } from './log'
export function Counter() {
  const [n, dispatch] = useReducer(reducer, 0, init) //@reducer,init
  useEffect(() => {
    track('mount') //@track
    return () => track('unmount') //@track
  }, [])
  const text = useMemo(() => format(n), [n]) //@format
  return <button onClick={() => dispatch({ type: 'inc' })}>{text}</button>
}
-- log.ts --
export function track(e: string) {}
export function format(n: number) {
  return String(n)
}
`, ask: []string{"reducer.ts::reducer", "reducer.ts::init", "reducer.ts::bump", "log.ts::track", "log.ts::format", "> Counter.tsx::Counter log.ts::track log.ts::format"}},

	{name: "react/hoc", src: `
-- withUser.tsx --
export function withUser(Wrapped: any) {
  return function WithUser(props: any) {
    return <Wrapped {...props} user="a" />
  }
}
-- Profile.tsx --
import { withUser } from './withUser'
function Profile({ user }: any) {
  return <h1>{user}</h1>
}
export default withUser(Profile) //@withUser,Profile
-- App.tsx --
import ProfilePage from './Profile'
export const App = () => <ProfilePage /> //@Profile
`, ask: []string{"withUser.tsx::withUser", "Profile.tsx::Profile"}},

	{name: "next/app-page", src: `
-- tsconfig.json --
{ "compilerOptions": { "baseUrl": ".", "paths": { "@/*": ["./*"] } } }
-- lib/posts.ts --
export async function getPosts() {
  return []
}
export async function getPost(id: string) {
  return { id }
}
-- app/posts/page.tsx --
import { getPosts } from '@/lib/posts'
export default async function Page() {
  const posts = await getPosts() //@getPosts
  return <ul>{posts.length}</ul>
}
-- app/posts/[id]/page.tsx --
import { getPost } from '@/lib/posts'
export async function generateMetadata({ params }: any) {
  const post = await getPost(params.id) //@getPost
  return { title: post.id }
}
export default async function Page({ params }: any) {
  const post = await getPost(params.id) //@getPost
  return <h1>{post.id}</h1>
}
`, ask: []string{"lib/posts.ts::getPosts", "lib/posts.ts::getPost"}},

	{name: "next/server-actions", src: `
-- app/actions.ts --
'use server'
import { revalidatePath } from 'next/cache'
import { insert } from './db'
export async function createPost(data: FormData) {
  await insert(data) //@insert
  revalidatePath('/')
}
export async function deletePost(id: string) {}
export async function likePost(id: string, data: FormData) {}
-- app/db.ts --
export async function insert(data: any) {}
-- app/new/page.tsx --
import { createPost } from '../actions'
export default function Page() {
  return <form action={createPost} /> //@createPost
}
-- app/Delete.tsx --
'use client'
import { useTransition } from 'react'
import { deletePost, likePost } from './actions'
export function Delete({ id }: any) {
  const [, start] = useTransition()
  const like = likePost.bind(null, id) //@likePost
  return (
    <form action={like}>
      <button onClick={() => start(() => deletePost(id))}>x</button> //@deletePost
    </form>
  )
}
`, ask: []string{"app/actions.ts::createPost", "app/actions.ts::deletePost", "app/actions.ts::likePost", "app/db.ts::insert"}},

	{name: "next/action-state", src: `
-- app/actions.ts --
'use server'
export async function signUp(prev: any, data: FormData) {
  return { ok: true }
}
-- app/Form.tsx --
'use client'
import { useActionState } from 'react'
import { signUp } from './actions'
export default function Form() {
  const [state, action] = useActionState(signUp, null) //@signUp
  return <form action={action}>{state?.ok}</form>
}
`, ask: []string{"app/actions.ts::signUp"}},

	{name: "next/dynamic", src: `
-- components/Chart.tsx --
export default function Chart() {
  return <svg />
}
-- components/Map.tsx --
export function Map() {
  return <div />
}
-- pages/index.tsx --
import dynamic from 'next/dynamic'
const LazyChart = dynamic(() => import('../components/Chart'), { ssr: false }) //@?Chart
const LazyMap = dynamic(() => import('../components/Map').then((m) => m.Map)) //@Map
export default function Home() {
  return (
    <>
      <LazyChart /> //@Chart
      <LazyMap /> //@?Map
    </>
  )
}
`, ask: []string{"components/Chart.tsx::Chart", "components/Map.tsx::Map"}},

	{name: "next/route-handlers", src: `
-- lib/users.ts --
export async function listUsers() {
  return []
}
export async function createUser(body: unknown) {
  return body
}
-- lib/auth.ts --
export function withAuth(handler: any) {
  return async (req: Request) => handler(req) //@getMe
}
-- app/api/users/route.ts --
import { NextResponse } from 'next/server'
import { listUsers, createUser } from '../../../lib/users'
export async function GET() {
  return NextResponse.json(await listUsers()) //@listUsers
}
export async function POST(req: Request) {
  const body = await req.json()
  return NextResponse.json(await createUser(body)) //@createUser
}
-- app/api/me/route.ts --
import { withAuth } from '../../../lib/auth'
async function getMe(req: Request) {
  return new Response('ok')
}
export const GET = withAuth(getMe) //@withAuth,getMe
`, ask: []string{"lib/users.ts::listUsers", "lib/users.ts::createUser", "lib/auth.ts::withAuth", "app/api/me/route.ts::getMe", "> app/api/users/route.ts::POST lib/users.ts::createUser"}},

	{name: "next/pages-router", src: `
-- lib/api.ts --
export const fetcher = (url: string) => fetch(url).then((r) => r.json())
export async function getProduct(id: string) {
  return { id }
}
export async function getIds() {
  return ['1']
}
-- pages/p/[id].tsx --
import { getProduct, getIds } from '../../lib/api'
export async function getStaticPaths() {
  const ids = await getIds() //@getIds
  return { paths: ids, fallback: false }
}
export async function getStaticProps({ params }: any) {
  return { props: { product: await getProduct(params.id) } } //@getProduct
}
export default function Product({ product }: any) {
  return <h1>{product.id}</h1>
}
-- pages/cart.tsx --
import useSWR from 'swr'
import { fetcher } from '../lib/api'
export default function Cart() {
  const { data } = useSWR('/api/cart', fetcher) //@fetcher
  return <div>{data}</div>
}
`, ask: []string{"lib/api.ts::fetcher", "lib/api.ts::getProduct", "lib/api.ts::getIds"}},

	{name: "next/pages-api", src: `
-- lib/method.js --
export function allow(methods, handler) {
  return (req, res) => {
    if (!methods.includes(req.method)) return res.status(405).end()
    return handler(req, res) //@hello
  }
}
-- pages/api/hello.js --
import { allow } from '../../lib/method'
function hello(req, res) {
  res.json({})
}
export default allow(['GET'], hello) //@allow,hello
`, ask: []string{"lib/method.js::allow", "pages/api/hello.js::hello"}},

	{name: "express/router", src: `
-- routes/users.js --
const express = require('express')
const { requireAuth, requireRole } = require('../middleware/auth')
const { list, create } = require('../handlers/users')
const router = express.Router()
router.get('/', requireAuth, list) //@requireAuth,list
router.post('/', [requireAuth, requireRole('admin')], create) //@requireAuth,requireRole,create
module.exports = router
-- middleware/auth.js --
function requireAuth(req, res, next) {
  next()
}
function requireRole(role) {
  return (req, res, next) => next()
}
module.exports = { requireAuth, requireRole } //@?requireAuth,?requireRole
-- handlers/users.js --
async function list(req, res) {}
async function create(req, res) {}
module.exports = { list, create } //@?list,?create
-- app.js --
const express = require('express')
const users = require('./routes/users')
const app = express()
app.use('/users', users)
`, ask: []string{"middleware/auth.js::requireAuth", "middleware/auth.js::requireRole", "handlers/users.js::list", "handlers/users.js::create"}},

	{name: "express/middleware-array", src: `
-- middleware.ts --
export function logger(req: any, res: any, next: any) {
  next()
}
export function cors(req: any, res: any, next: any) {
  next()
}
export function errorHandler(err: any, req: any, res: any, next: any) {}
export const common = [logger, cors] //@logger,cors
-- app.ts --
import express from 'express'
import { common, errorHandler } from './middleware'
export function createApp() {
  const app = express()
  app.use(common) //@?logger,?cors
  app.use(errorHandler) //@errorHandler
  return app
}
-- server.ts --
import { createApp } from './app'
createApp().listen(3000) //@createApp
`, ask: []string{"middleware.ts::logger", "middleware.ts::cors", "middleware.ts::errorHandler", "app.ts::createApp"}},

	{name: "express/controller-object", src: `
-- controllers/user.ts --
import { findUsers, saveUser } from '../models/user'
export const userController = {
  async index(req: any, res: any) {
    res.json(await findUsers()) //@findUsers
  },
  store: async (req: any, res: any) => {
    res.json(await saveUser(req.body)) //@saveUser
  },
}
-- models/user.ts --
export async function findUsers() {
  return []
}
export async function saveUser(u: any) {
  return u
}
-- routes.ts --
import { Router } from 'express'
import { userController } from './controllers/user'
export const router = Router()
router.get('/users', userController.index) //@index
router.route('/users').post(userController.store) //@store
`, ask: []string{"controllers/user.ts::userController.index", "controllers/user.ts::userController.store", "models/user.ts::findUsers", "models/user.ts::saveUser"}},

	{name: "express/controller-class", src: `
-- OrderController.ts --
import { OrderService } from './OrderService'
export class OrderController {
  constructor(private readonly orders: OrderService) {}
  list = async (req: any, res: any) => {
    res.json(await this.orders.all()) //@all
  }
  async cancel(req: any, res: any) {
    await this.orders.remove(req.params.id) //@remove
  }
}
-- OrderService.ts --
export class OrderService {
  async all() {
    return []
  }
  async remove(id: string) {}
}
-- routes.ts --
import { Router } from 'express'
import { OrderController } from './OrderController'
import { OrderService } from './OrderService'
const controller = new OrderController(new OrderService()) //@OrderController,OrderService
export const router = Router()
router.get('/orders', controller.list) //@list
router.delete('/orders/:id', controller.cancel.bind(controller)) //@cancel
`, ask: []string{"OrderService.ts::OrderService.all", "OrderService.ts::OrderService.remove", "OrderController.ts::OrderController.cancel", "OrderController.ts::OrderController.list"}},

	{name: "express/factory", src: `
-- limit.js --
export default function rateLimit(max) {
  return (req, res, next) => next()
}
-- validate.js --
export const validate = (schema) => (req, res, next) => next()
export const asyncHandler = (fn) => (req, res, next) => fn(req, res).catch(next)
-- api.js --
import express from 'express'
import limiter from './limit.js'
import { validate, asyncHandler } from './validate.js'
const api = express.Router()
async function search(req, res) {}
api.use(limiter(10)) //@rateLimit
api.get('/search', validate({}), asyncHandler(search)) //@validate,asyncHandler,search
export default api
`, ask: []string{"limit.js::rateLimit", "validate.js::validate", "validate.js::asyncHandler", "api.js::search"}},

	{name: "express/container", src: `
-- services.js --
function sendMail(to) {}
function charge(amount) {}
module.exports = { mailer: { send: sendMail }, billing: { charge } } //@sendMail,charge
-- app.js --
const express = require('express')
const services = require('./services')
const app = express()
app.locals.services = services
app.post('/pay', (req, res) => {
  const { billing, mailer } = req.app.locals.services
  billing.charge(5) //@charge
  mailer.send('a') //@sendMail
})
`, ask: []string{"services.js::sendMail", "services.js::charge"}},

	{name: "fastify/plugins", src: `
-- routes/users.ts --
import type { FastifyInstance } from 'fastify'
import { getUser } from '../services/users'
import { verify } from '../hooks/verify'
export default async function userRoutes(app: FastifyInstance) {
  app.get('/users/:id', { preHandler: [verify] }, async (req: any) => getUser(req.params.id)) //@verify,getUser
  app.route({ method: 'DELETE', url: '/users/:id', onRequest: verify, handler: destroy }) //@verify,destroy
}
async function destroy(req: any) {}
-- services/users.ts --
export async function getUser(id: string) {
  return { id }
}
-- hooks/verify.ts --
export async function verify(req: any, reply: any) {}
-- server.ts --
import Fastify from 'fastify'
import userRoutes from './routes/users'
const app = Fastify()
app.register(userRoutes, { prefix: '/v1' }) //@userRoutes
app.listen({ port: 3000 })
`, ask: []string{"hooks/verify.ts::verify", "services/users.ts::getUser", "routes/users.ts::userRoutes", "routes/users.ts::destroy"}},

	{name: "fastify/decorate", src: `
-- plugins/auth.ts --
import fp from 'fastify-plugin'
async function authenticate(req: any, reply: any) {}
function signToken(id: string) {
  return id
}
export default fp(async function authPlugin(app: any) {
  app.decorate('authenticate', authenticate) //@authenticate
  app.decorate('sign', signToken) //@signToken
})
-- routes.ts --
export async function routes(app: any) {
  app.get('/me', { onRequest: [app.authenticate] }, async () => ({})) //@authenticate
  app.post('/token', async () => app.sign('1')) //@signToken
}
`, ask: []string{"plugins/auth.ts::authenticate", "plugins/auth.ts::signToken"}},

	{name: "fastify/schema-handlers", src: `
-- handlers.ts --
export const handlers = {
  health: async () => ({ ok: true }),
  version: async () => ({ v: 1 }),
}
-- routes.ts --
import { handlers } from './handlers'
export function register(app: any) {
  app.get('/health', handlers.health) //@health
  const { version } = handlers
  app.get('/version', version) //@version
}
-- server.ts --
import Fastify from 'fastify'
import { register } from './routes'
register(Fastify()) //@register
`, ask: []string{"handlers.ts::handlers.health", "handlers.ts::handlers.version", "routes.ts::register"}},

	{name: "nest/providers", src: `
-- users.service.ts --
import { Injectable } from '@nestjs/common'
import { UsersRepo } from './users.repo'
@Injectable()
export class UsersService {
  constructor(private readonly repo: UsersRepo) {}
  findAll() {
    return this.repo.find() //@find
  }
  create(name: string) {
    return this.repo.insert(name) //@insert
  }
}
-- users.repo.ts --
export class UsersRepo {
  find() {
    return []
  }
  insert(name: string) {}
}
-- users.controller.ts --
import { Body, Controller, Get, Post } from '@nestjs/common'
import { UsersService } from './users.service'
@Controller('users')
export class UsersController {
  constructor(private users: UsersService) {}
  @Get()
  list() {
    return this.users.findAll() //@findAll
  }
  @Post()
  add(@Body() body: any) {
    return this.users.create(body.name) //@create
  }
}
`, ask: []string{"users.service.ts::UsersService.findAll", "users.service.ts::UsersService.create", "users.repo.ts::UsersRepo.find", "users.repo.ts::UsersRepo.insert"}},

	{name: "nest/token", src: `
-- mailer.ts --
export const MAILER = Symbol('MAILER')
export interface Mailer {
  send(to: string): Promise<void>
}
-- smtp.ts --
import { Mailer } from './mailer'
export class SmtpMailer implements Mailer {
  async send(to: string) {}
}
-- mail.module.ts --
import { Module } from '@nestjs/common'
import { MAILER } from './mailer'
import { SmtpMailer } from './smtp'
@Module({
  providers: [{ provide: MAILER, useClass: SmtpMailer }], //@SmtpMailer
  exports: [MAILER],
})
export class MailModule {}
-- signup.service.ts --
import { Inject, Injectable } from '@nestjs/common'
import { MAILER, Mailer } from './mailer'
@Injectable()
export class SignupService {
  constructor(@Inject(MAILER) private readonly mailer: Mailer) {}
  async signup(email: string) {
    await this.mailer.send(email) //@send
  }
}
`, ask: []string{"smtp.ts::SmtpMailer.send", "smtp.ts::SmtpMailer", "> signup.service.ts::SignupService.signup smtp.ts::SmtpMailer.send"}},

	{name: "nest/factory", src: `
-- client.ts --
export function createClient(url: string) {
  return { url }
}
-- config.ts --
export class ConfigService {
  url() {
    return 'x'
  }
}
-- app.module.ts --
import { Module } from '@nestjs/common'
import { createClient } from './client'
import { ConfigService } from './config'
@Module({
  providers: [
    ConfigService, //@ConfigService
    {
      provide: 'CLIENT',
      inject: [ConfigService], //@ConfigService
      useFactory: (config: ConfigService) => createClient(config.url()), //@createClient,url,?ConfigService
    },
  ],
})
export class AppModule {}
-- main.ts --
import { NestFactory } from '@nestjs/core'
import { AppModule } from './app.module'
import { ConfigService } from './config'
async function bootstrap() {
  const app = await NestFactory.create(AppModule) //@AppModule
  const config = app.get(ConfigService) //@ConfigService
  console.log(config.url()) //@url
}
bootstrap() //@bootstrap
`, ask: []string{"client.ts::createClient", "config.ts::ConfigService.url", "app.module.ts::AppModule", "main.ts::bootstrap"}},

	{name: "nest/guards", src: `
-- roles.ts --
import { SetMetadata } from '@nestjs/common'
export const Roles = (...roles: string[]) => SetMetadata('roles', roles)
-- auth.guard.ts --
export class AuthGuard {
  canActivate(ctx: any) {
    return this.check(ctx) //@check
  }
  private check(ctx: any) {
    return true
  }
}
-- logging.interceptor.ts --
export class LoggingInterceptor {
  intercept(ctx: any, next: any) {
    return next.handle()
  }
}
-- admin.controller.ts --
import { Controller, Get, UseGuards, UseInterceptors } from '@nestjs/common'
import { AuthGuard } from './auth.guard'
import { LoggingInterceptor } from './logging.interceptor'
import { Roles } from './roles'
@Controller('admin')
@UseGuards(AuthGuard) //@AuthGuard
export class AdminController {
  @Get()
  @Roles('admin') //@Roles
  @UseInterceptors(new LoggingInterceptor()) //@LoggingInterceptor
  stats() {}
}
`, ask: []string{"roles.ts::Roles", "auth.guard.ts::AuthGuard", "auth.guard.ts::AuthGuard.check", "logging.interceptor.ts::LoggingInterceptor"}},

	{name: "nest/module-ref", src: `
-- report.service.ts --
export class ReportService {
  build() {}
  purge() {}
}
-- job.ts --
import { ModuleRef } from '@nestjs/core'
import { ReportService } from './report.service'
export class Job {
  constructor(private readonly ref: ModuleRef) {}
  async run() {
    const reports = this.ref.get(ReportService) //@ReportService
    reports.build() //@build
    this.ref.get(ReportService).purge() //@purge,ReportService
  }
}
`, ask: []string{"report.service.ts::ReportService.build", "report.service.ts::ReportService.purge"}},

	{name: "nest/abstract", src: `
-- base.service.ts --
export abstract class BaseService {
  findOne(id: string) {
    return this.load(id) //@load
  }
  protected abstract load(id: string): unknown
  audit(msg: string) {}
}
-- cats.service.ts --
import { BaseService } from './base.service'
export class CatsService extends BaseService {
  protected load(id: string) {
    this.audit(id) //@audit
    return id
  }
}
-- cats.controller.ts --
import { CatsService } from './cats.service'
export class CatsController {
  constructor(private cats: CatsService) {}
  get(id: string) {
    return this.cats.findOne(id) //@findOne
  }
}
`, ask: []string{"base.service.ts::BaseService.findOne", "base.service.ts::BaseService.audit", "cats.service.ts::CatsService.load"}},

	{name: "angular/inline-template", src: `
-- todo.service.ts --
import { Injectable, signal } from '@angular/core'
@Injectable({ providedIn: 'root' })
export class TodoService {
  items = signal<string[]>([])
  add(t: string) {}
  clear() {}
}
-- todo.component.ts --
import { Component, inject } from '@angular/core'
import { TodoService } from './todo.service'
@Component({
  selector: 'app-todo',
  standalone: true,
  template: '<button (click)="save(input.value)">add</button><button (click)="todos.clear()">x</button>', //@save,clear
})
export class TodoComponent {
  todos = inject(TodoService) //@?TodoService
  save(value: string) {
    this.todos.add(value) //@add
  }
}
`, ask: []string{"todo.service.ts::TodoService.add", "todo.service.ts::TodoService.clear", "todo.component.ts::TodoComponent.save"}},

	{name: "angular/template-url", src: `
-- cart.component.ts --
import { Component } from '@angular/core'
import { CartService } from './cart.service'
@Component({ selector: 'app-cart', templateUrl: './cart.component.html' })
export class CartComponent {
  constructor(public cart: CartService) {}
  checkout() {
    this.cart.pay() //@pay
  }
  total() {
    return 1
  }
}
-- cart.service.ts --
export class CartService {
  pay() {}
  empty() {}
}
-- cart.component.html --
<p>{{ total() }}</p> //@total
<button (click)="checkout()">pay</button> //@checkout
<button (click)="cart.empty()">empty</button> //@empty
`, ask: []string{"cart.component.ts::CartComponent.checkout", "cart.component.ts::CartComponent.total", "cart.service.ts::CartService.empty", "cart.service.ts::CartService.pay"}},

	{name: "angular/lifecycle-rx", src: `
-- api.service.ts --
export class ApiService {
  getUsers() {
    return this.wrap('/users') //@wrap
  }
  private wrap(url: string): any {}
}
-- users.component.ts --
import { Component, OnInit, inject } from '@angular/core'
import { map } from 'rxjs'
import { ApiService } from './api.service'
import { toNames } from './names'
@Component({ selector: 'app-users', template: '' })
export class UsersComponent implements OnInit {
  private readonly api = inject(ApiService)
  names: string[] = []
  ngOnInit() {
    this.api.getUsers().pipe(map(toNames)).subscribe((n: string[]) => this.show(n)) //@getUsers,toNames,show
  }
  show(n: string[]) {
    this.names = n
  }
}
-- names.ts --
export const toNames = (xs: any[]) => xs.map((x) => x.name)
`, ask: []string{"api.service.ts::ApiService.getUsers", "api.service.ts::ApiService.wrap", "names.ts::toNames", "users.component.ts::UsersComponent.show"}},

	{name: "angular/routes-guard", src: `
-- auth.guard.ts --
import { inject } from '@angular/core'
import { Session } from './session'
export const authGuard = () => inject(Session).isLoggedIn() //@isLoggedIn,?Session
-- session.ts --
export class Session {
  isLoggedIn() {
    return true
  }
}
-- app.routes.ts --
import { authGuard } from './auth.guard'
import { Home } from './home'
export const routes = [
  { path: '', component: Home, canActivate: [authGuard] }, //@Home,authGuard
  { path: 'admin', loadComponent: () => import('./admin').then((m) => m.Admin) }, //@Admin
]
-- home.ts --
export class Home {}
-- admin.ts --
export class Admin {}
`, ask: []string{"auth.guard.ts::authGuard", "session.ts::Session.isLoggedIn", "home.ts::Home", "admin.ts::Admin"}},

	{name: "vue/script-setup", src: `
-- useCounter.ts --
import { ref } from 'vue'
export function useCounter() {
  const n = ref(0)
  function increment() {
    n.value++
  }
  return { n, increment } //@increment
}
export function reset() {}
-- Counter.vue --
<script setup lang="ts">
import { useCounter, reset } from './useCounter'
const { n, increment } = useCounter() //@useCounter
</script>
<template>
  <button @click="increment">{{ n }}</button> //@increment
  <button @click="reset()">reset</button> //@reset
</template>
`, ask: []string{"useCounter.ts::useCounter", "useCounter.ts::increment", "useCounter.ts::reset"}},

	{name: "vue/options-api", src: `
-- api.js --
export function fetchItems() {
  return []
}
export function removeItem(id) {}
-- List.vue --
<template>
  <li v-for="i in items" @click="drop(i)">{{ i }}</li>
</template>
<script>
import { fetchItems, removeItem } from './api'
export default {
  data: () => ({ items: [] }),
  created() {
    this.items = fetchItems() //@fetchItems
  },
  methods: {
    drop(i) {
      removeItem(i) //@removeItem
    },
  },
}
</script>
`, ask: []string{"api.js::fetchItems", "api.js::removeItem"}},

	{name: "vue/pinia", src: `
-- store.ts --
import { defineStore } from 'pinia'
import { persist } from './persist'
export const useCart = defineStore('cart', {
  state: () => ({ items: [] as string[] }),
  actions: {
    add(id: string) {
      this.items.push(id)
      persist(this.items) //@persist
    },
    clear() {
      this.items = []
    },
  },
})
-- persist.ts --
export function persist(x: unknown) {}
-- buy.ts --
import { useCart } from './store'
export function buy(id: string) {
  const cart = useCart() //@useCart
  cart.add(id) //@add
  cart.clear() //@clear
}
`, ask: []string{"persist.ts::persist", "store.ts::useCart", "store.ts::add", "store.ts::clear"}},

	{name: "svelte/component", src: `
-- math.ts --
export function double(n: number) {
  return n * 2
}
export function shout(s: string) {}
-- App.svelte --
<script lang="ts">
  import { double, shout } from './math'
  let n = 1
  $: twice = double(n) //@double
  function click() {
    n += 1
  }
</script>
<button on:click={click}>{twice}</button> //@click
<p on:mouseenter={() => shout('hi')}>{double(3)}</p> //@shout,double
`, ask: []string{"math.ts::double", "math.ts::shout"}},

	{name: "svelte/store-load", src: `
-- lib/todos.ts --
import { writable } from 'svelte/store'
export const todos = writable<string[]>([])
export function addTodo(t: string) {
  todos.update((xs) => [...xs, t])
}
export async function loadTodos() {
  return []
}
-- routes/+page.ts --
import { loadTodos } from '../lib/todos'
export const load = async () => ({ todos: await loadTodos() }) //@loadTodos
-- routes/+page.svelte --
<script>
  import { addTodo } from '../lib/todos'
  let text = ''
</script>
<form on:submit|preventDefault={() => addTodo(text)}></form> //@addTodo
`, ask: []string{"lib/todos.ts::addTodo", "lib/todos.ts::loadTodos"}},

	{name: "redux/slice", src: `
-- todosSlice.ts --
import { createSlice, createAsyncThunk } from '@reduxjs/toolkit'
import { fetchAll } from './api'
export const loadTodos = createAsyncThunk('todos/load', async () => fetchAll()) //@fetchAll
function nextId(xs: any[]) {
  return xs.length + 1
}
const slice = createSlice({
  name: 'todos',
  initialState: [] as any[],
  reducers: {
    added(state, action) {
      state.push({ id: nextId(state), text: action.payload }) //@nextId
    },
  },
  extraReducers: (b) => {
    b.addCase(loadTodos.fulfilled, (s, a) => a.payload) //@loadTodos
  },
})
export const { added } = slice.actions
export default slice.reducer
export const selectTodos = (s: any) => s.todos
-- api.ts --
export async function fetchAll() {
  return []
}
-- Todos.tsx --
import { useDispatch, useSelector } from 'react-redux'
import { added, loadTodos, selectTodos } from './todosSlice'
export function Todos() {
  const dispatch = useDispatch()
  const todos = useSelector(selectTodos) //@selectTodos
  const load = () => dispatch(loadTodos()) //@loadTodos
  return <button onClick={() => dispatch(added('x'))}>{todos.length}</button> //@added
}
`, ask: []string{"api.ts::fetchAll", "todosSlice.ts::nextId", "todosSlice.ts::loadTodos", "todosSlice.ts::selectTodos"}},

	{name: "redux/connect", src: `
-- actions.js --
export function addItem(id) {
  return { type: 'add', id }
}
export const removeItem = (id) => ({ type: 'remove', id })
-- Cart.jsx --
import { connect } from 'react-redux'
import { addItem, removeItem } from './actions'
function Cart({ add, removeItem: drop }) {
  return (
    <>
      <button onClick={() => add(1)}>+</button> //@addItem
      <button onClick={() => drop(1)}>-</button> //@removeItem
    </>
  )
}
export default connect(null, { add: addItem, removeItem })(Cart) //@addItem,removeItem,Cart
`, ask: []string{"actions.js::addItem", "actions.js::removeItem", "Cart.jsx::Cart"}},

	{name: "redux/saga", src: `
-- sagas.js --
import { call, takeEvery, put } from 'redux-saga/effects'
import { getUser } from './api'
function* loadUser(action) {
  const user = yield call(getUser, action.id) //@getUser
  yield put({ type: 'loaded', user })
}
function* watch() {
  yield takeEvery('load', loadUser) //@loadUser
}
export default function* root() {
  yield* watch() //@watch
}
-- api.js --
export function getUser(id) {}
-- store.js --
import createSagaMiddleware from 'redux-saga'
import root from './sagas'
const saga = createSagaMiddleware()
saga.run(root) //@root
`, ask: []string{"api.js::getUser", "sagas.js::loadUser", "sagas.js::watch", "sagas.js::root"}},

	{name: "zustand/store", src: `
-- store.ts --
import { create } from 'zustand'
import { log } from './log'
export const useBear = create<any>()((set, get) => ({
  bears: 0,
  increase: () => {
    set((s: any) => ({ bears: s.bears + 1 }))
    log('up') //@log
  },
  twice: () => {
    get().increase() //@increase
    get().increase() //@increase
  },
  empty() {
    set({ bears: 0 })
  },
}))
-- log.ts --
export function log(m: string) {}
-- Bear.tsx --
import { useBear } from './store'
export function Bear() {
  const increase = useBear((s: any) => s.increase) //@increase,useBear
  return <button onClick={() => increase()}>+</button> //@increase
}
export function reset() {
  useBear.getState().empty() //@empty,?useBear
}
`, ask: []string{"log.ts::log", "store.ts::increase", "store.ts::empty"}},

	{name: "zustand/slices", src: `
-- fishSlice.ts --
export const createFishSlice = (set: any) => ({
  fishes: 0,
  addFish: () => set((s: any) => ({ fishes: s.fishes + 1 })),
})
-- useStore.ts --
import { create } from 'zustand'
import { createFishSlice } from './fishSlice'
export const useStore = create((...a: any[]) => ({
  ...createFishSlice(a[0]), //@createFishSlice
}))
-- App.tsx --
import { useStore } from './useStore'
export function App() {
  const { addFish } = useStore() as any //@useStore
  return <button onClick={addFish}>fish</button> //@addFish
}
`, ask: []string{"fishSlice.ts::createFishSlice", "fishSlice.ts::addFish", "useStore.ts::useStore"}},

	{name: "query/hooks", src: `
-- api.ts --
export async function fetchTodos() {
  return []
}
export async function fetchTodo(id: string) {
  return { id }
}
export async function createTodo(text: string) {}
-- queries.ts --
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { fetchTodos, fetchTodo, createTodo } from './api'
export const useTodos = () => useQuery({ queryKey: ['t'], queryFn: fetchTodos }) //@fetchTodos
export const useTodo = (id: string) => useQuery({ queryKey: ['t', id], queryFn: () => fetchTodo(id) }) //@fetchTodo
export function useCreate() {
  const client = useQueryClient()
  return useMutation({ mutationFn: createTodo, onSuccess: () => client.invalidateQueries() }) //@createTodo
}
-- Todos.tsx --
import { useTodos, useCreate } from './queries'
export function Todos() {
  const { data } = useTodos() //@useTodos
  const create = useCreate() //@useCreate
  return <button onClick={() => create.mutate('a')}>{data?.length}</button> //@?createTodo
}
`, ask: []string{"api.ts::fetchTodos", "api.ts::fetchTodo", "api.ts::createTodo", "queries.ts::useTodos", "queries.ts::useCreate"}},

	{name: "query/options", src: `
-- options.ts --
import { queryOptions } from '@tanstack/react-query'
import { getProject } from './api'
export const projectOptions = (id: string) =>
  queryOptions({ queryKey: ['p', id], queryFn: () => getProject(id) }) //@getProject
-- api.ts --
export const getProject = async (id: string) => ({ id })
-- page.ts --
import { projectOptions } from './options'
export async function prefetch(client: any) {
  await client.prefetchQuery(projectOptions('1')) //@projectOptions
}
`, ask: []string{"api.ts::getProject", "options.ts::projectOptions"}},

	{name: "prisma/repo", src: `
-- db.ts --
import { PrismaClient } from '@prisma/client'
export const prisma = new PrismaClient()
-- repo.ts --
import { prisma } from './db'
export function findUser(id: string) {
  return prisma.user.findUnique({ where: { id } })
}
export function listPosts() {
  return prisma.post.findMany()
}
-- service.ts --
import * as repo from './repo'
export async function profile(id: string) {
  const [user, posts] = await Promise.all([repo.findUser(id), repo.listPosts()]) //@findUser,listPosts
  return { user, posts }
}
`, ask: []string{"repo.ts::findUser", "repo.ts::listPosts", "> service.ts::profile repo.ts::findUser repo.ts::listPosts"}},

	{name: "prisma/own-client", src: `
-- client.ts --
export class UserModel {
  findMany() {
    return []
  }
  delete(id: string) {}
}
export class Client {
  user = new UserModel() //@UserModel
  $connect() {}
}
-- db.ts --
import { Client } from './client'
export const db = new Client() //@Client
-- users.ts --
import { db } from './db'
export function all() {
  return db.user.findMany() //@findMany
}
export async function drop(id: string) {
  await db.$connect() //@$connect
  db.user.delete(id) //@delete
}
`, ask: []string{"client.ts::UserModel.findMany", "client.ts::UserModel.delete", "client.ts::Client.$connect"}},

	{name: "trpc/router", src: `
-- trpc.ts --
import { initTRPC } from '@trpc/server'
const t = initTRPC.create()
export const router = t.router
export const publicProcedure = t.procedure
-- users.ts --
import { router, publicProcedure } from './trpc'
import { getUser, saveUser } from './db'
export const userRouter = router({
  byId: publicProcedure.query(({ input }: any) => getUser(input)), //@getUser,?router,?publicProcedure
  save: publicProcedure.mutation(saveUser), //@saveUser,?publicProcedure
})
-- db.ts --
export function getUser(id: string) {}
export function saveUser(opts: any) {}
-- app.ts --
import { router } from './trpc'
import { userRouter } from './users'
export const appRouter = router({ user: userRouter }) //@userRouter,?router
export const caller = () => appRouter.createCaller({}).user.byId('1') //@?getUser
`, ask: []string{"db.ts::getUser", "db.ts::saveUser", "users.ts::userRouter"}},

	{name: "events/emitter", src: `
-- bus.ts --
import { EventEmitter } from 'node:events'
export const bus = new EventEmitter()
-- handlers.ts --
import { bus } from './bus'
export function onSignup(u: string) {}
export function onExit() {}
export function wire() {
  bus.on('signup', onSignup) //@onSignup
  process.once('exit', onExit) //@onExit
}
-- main.ts --
import { wire } from './handlers'
import { bus } from './bus'
wire() //@wire
bus.emit('signup', 'a') //@?onSignup
`, ask: []string{"handlers.ts::onSignup", "handlers.ts::onExit", "handlers.ts::wire"}},

	{name: "events/class", src: `
-- socket.ts --
import EventEmitter from 'events'
export class Socket extends EventEmitter {
  constructor() {
    super()
    this.on('data', this.handle) //@handle
    this.on('close', () => this.cleanup()) //@cleanup
  }
  handle(chunk: string) {
    this.emit('line', chunk)
  }
  cleanup() {}
  connect() {}
}
-- client.ts --
import { Socket } from './socket'
export function open() {
  const s = new Socket() //@Socket
  s.on('line', print) //@print
  s.connect() //@connect
}
function print(line: string) {}
`, ask: []string{"socket.ts::Socket.handle", "socket.ts::Socket.cleanup", "socket.ts::Socket.connect", "client.ts::print"}},

	{name: "class/inherit", src: `
-- base.ts --
export class Model {
  save() {
    this.validate() //@Model.validate,Note.validate
  }
  validate() {}
  static create() {
    return new this()
  }
}
-- note.ts --
import { Model } from './base'
export class Note extends Model {
  validate() {
    super.validate() //@Model.validate
  }
  publish() {
    this.save() //@save
  }
}
-- use.ts --
import { Note } from './note'
export function run() {
  const n = Note.create() //@create,Note
  n.publish() //@publish
  new Note().save() //@save,Note
}
`, ask: []string{"base.ts::Model.save=save", "base.ts::Model.validate=Model.validate", "note.ts::Note.validate=Note.validate", "base.ts::Model.create=create", "note.ts::Note.publish=publish"}},

	{name: "class/mixin", src: `
-- mixins.ts --
type Ctor = new (...a: any[]) => {}
export function Timestamped<T extends Ctor>(Base: T) {
  return class extends Base {
    touch() {}
  }
}
export const Tagged = <T extends Ctor>(Base: T) =>
  class extends Base {
    tag(name: string) {}
  }
-- user.ts --
import { Timestamped, Tagged } from './mixins'
class Plain {
  hello() {}
}
export class User extends Timestamped(Tagged(Plain)) { //@Timestamped,Tagged,?Plain
  rename() {
    this.touch() //@touch
    this.hello() //@hello
  }
}
export function mark(u: User) {
  u.tag('a') //@tag
}
`, ask: []string{"mixins.ts::Timestamped", "mixins.ts::Tagged", "mixins.ts::touch", "mixins.ts::tag", "user.ts::Plain.hello"}},

	{name: "class/prototype", src: `
-- queue.js --
function Queue() {
  this.items = []
}
Queue.prototype.push = function (x) { //@Queue
  this.items.push(x)
  this.flush() //@flush
}
Queue.prototype.flush = function () {} //@Queue
module.exports = Queue //@?Queue
-- use.js --
const Queue = require('./queue')
function run() {
  const q = new Queue() //@Queue
  q.push(1) //@push
}
run() //@run
`, ask: []string{"queue.js::Queue", "queue.js::flush", "queue.js::push", "use.js::run"}},

	{name: "class/private-static", src: `
-- registry.ts --
export class Registry {
  private static instance?: Registry
  static get() {
    return (this.instance ??= new Registry()) //@Registry
  }
  register(name: string) {
    this.#check(name) //@check
  }
  #check(name: string) {}
  get size() {
    return 0
  }
}
-- boot.ts --
import { Registry } from './registry'
export function boot() {
  Registry.get().register('a') //@get,register,?Registry
  return Registry.get().size //@get,size,?Registry
}
`, ask: []string{"registry.ts::Registry.get", "registry.ts::Registry.register", "registry.ts::Registry.size"}},

	{name: "barrel/star", src: `
-- ui/Button.tsx --
export function Button() {
  return <button />
}
-- ui/Modal.tsx --
export default function Modal() {
  return <div />
}
-- ui/format.ts --
export function money(n: number) {
  return n
}
-- ui/index.ts --
export * from './Button'
export { default as Dialog } from './Modal'
export * as fmt from './format'
-- page.tsx --
import { Button, Dialog, fmt } from './ui'
export const Page = () => (
  <Dialog> //@Modal
    <Button /> //@Button
    {fmt.money(1)} //@money
  </Dialog> //@?Modal
)
`, ask: []string{"ui/Button.tsx::Button", "ui/Modal.tsx::Modal", "ui/format.ts::money"}},

	{name: "barrel/reexport", src: `
-- lib/a.ts --
export const slug = (s: string) => s
-- lib/b.ts --
import { slug } from './a'
export { slug as toSlug }
-- lib/index.ts --
export { toSlug as default, toSlug as kebab } from './b'
-- one.ts --
import make from './lib'
export function one() {
  return make('a') //@slug
}
-- two.ts --
import * as lib from './lib/index'
export function two() {
  return [lib.kebab('b'), lib.default('c')] //@slug
}
`, ask: []string{"lib/a.ts::slug", "> one.ts::one lib/a.ts::slug"}},

	{name: "alias/paths", src: `
-- tsconfig.base.json --
{ "compilerOptions": { "baseUrl": ".", "paths": { "~utils/*": ["src/utils/*"], "#db": ["src/db/index.ts"] } } }
-- tsconfig.json --
{ "extends": "./tsconfig.base.json" }
-- src/utils/date.ts --
export function today() {}
-- src/db/index.ts --
export function query() {}
-- src/app.ts --
import { today } from '~utils/date'
import { query } from '#db'
export function report() {
  today() //@today
  query() //@query
}
`, ask: []string{"src/utils/date.ts::today", "src/db/index.ts::query"}},

	{name: "alias/bundler", src: `
-- vite.config.ts --
export default { resolve: { alias: { $lib: '/src/lib' } } }
-- src/lib/toast.ts --
export function toast(m: string) {}
-- src/app.ts --
import { toast } from '$lib/toast'
export function hello() {
  toast('hi') //@toast
}
`, ask: []string{"src/lib/toast.ts::toast"}},

	{name: "monorepo/workspace", src: `
-- package.json --
{ "private": true, "workspaces": ["packages/*", "apps/*"] }
-- packages/core/package.json --
{ "name": "@depot/core", "main": "dist/index.js", "exports": { ".": "./dist/index.js", "./money": "./dist/money.js" } }
-- packages/core/src/index.ts --
export function createOrder() {}
-- packages/core/src/money.ts --
export function round(n: number) {
  return n
}
-- apps/web/package.json --
{ "name": "web", "dependencies": { "@depot/core": "workspace:*" } }
-- apps/web/src/checkout.ts --
import { createOrder } from '@depot/core'
import { round } from '@depot/core/money'
export function checkout() {
  createOrder() //@createOrder
  return round(1) //@round
}
`, ask: []string{"packages/core/src/index.ts::createOrder", "packages/core/src/money.ts::round"}},

	{name: "monorepo/build-output", src: `
-- packages/kit/package.json --
{ "name": "@depot/kit", "exports": { "./*": "./build/*.mjs" } }
-- packages/kit/source/deep/retry.ts --
export function retry() {}
-- app/package.json --
{ "name": "app", "dependencies": { "@depot/kit": "*" } }
-- app/main.ts --
import { retry } from '@depot/kit/retry'
export function main() {
  retry() //@retry
}
`, ask: []string{"packages/kit/source/deep/retry.ts::retry"}},

	{name: "cjs/exports-function", src: `
-- math.js --
exports.add = function (a, b) {
  return a + b
}
exports.mul = (a, b) => a * b
module.exports.neg = function neg(a) {
  return -a
}
-- use.js --
const math = require('./math')
const { mul } = require('./math')
function sum() {
  return math.add(1, 2) + mul(2, 3) + math.neg(1) //@add,mul,neg
}
`, ask: []string{"math.js::add", "math.js::mul", "math.js::neg", "> use.js::sum math.js::add math.js::mul math.js::neg"}},

	{name: "cjs/module-object", src: `
-- logger.js --
function write(level, msg) {}
module.exports = {
  info(msg) {
    write('info', msg) //@write
  },
  warn: (msg) => write('warn', msg), //@write
  error: function (msg) {
    write('error', msg) //@write
  },
}
-- app.js --
const log = require('./logger')
function start() {
  log.info('a') //@info
  log.warn('b') //@warn
  log.error('c') //@error
}
start() //@start
`, ask: []string{"logger.js::write", "logger.js::info", "logger.js::warn", "logger.js::error", "app.js::start"}},

	{name: "cjs/module-function", src: `
-- create.js --
module.exports = function createServer(opts) {
  return listen(opts) //@listen
}
function listen(o) {}
module.exports.listen = listen //@?listen
-- index.js --
const make = require('./create')
function main() {
  make({}) //@createServer
  make.listen(1) //@listen,?createServer
}
`, ask: []string{"create.js::createServer", "create.js::listen"}},

	{name: "cjs/instance", src: `
-- cache.js --
class Cache {
  get(k) {}
  set(k, v) {}
}
module.exports = new Cache() //@Cache
-- use.js --
const cache = require('./cache')
function remember(k) {
  cache.set(k, 1) //@set
  return cache.get(k) //@get
}
`, ask: []string{"cache.js::Cache.get", "cache.js::Cache.set"}},

	{name: "cjs/require-inline", src: `
-- jobs/clean.js --
function clean() {}
module.exports = clean //@?clean
-- jobs/send.js --
exports.run = async () => {}
-- cli.js --
function main(name) {
  require('./jobs/clean')() //@clean
  require('./jobs/send').run() //@run
  const job = require('./jobs/' + name)
  job.run() //@?run
}
`, ask: []string{"jobs/clean.js::clean", "jobs/send.js::run"}},

	{name: "testing/vitest-mock", src: `
-- api.ts --
export async function saveDraft(d: string) {}
export async function publish(d: string) {}
-- editor.ts --
import { saveDraft, publish } from './api'
export async function submit(d: string) {
  await saveDraft(d) //@saveDraft
  await publish(d) //@publish
}
-- editor.test.ts --
import { describe, it, vi, expect } from 'vitest'
import { submit } from './editor'
import * as api from './api'
vi.mock('./api', () => ({ saveDraft: vi.fn(), publish: vi.fn() }))
describe('submit', () => {
  it('saves', async () => {
    vi.mocked(api.saveDraft).mockResolvedValue() //@?saveDraft
    await submit('a') //@submit
    expect(api.saveDraft).toHaveBeenCalledWith('a') //@?saveDraft
    expect(api.publish).toHaveBeenCalled() //@?publish
  })
})
`, ask: []string{"api.ts::saveDraft", "api.ts::publish", "editor.ts::submit"}},

	{name: "testing/jest-spy", src: `
-- clock.js --
export function now() {
  return 1
}
export function stamp(s) {
  return s + now() //@now
}
-- clock.test.js --
import * as clock from './clock'
jest.mock('./clock', () => ({ ...jest.requireActual('./clock') }))
test('stamp', () => {
  const spy = jest.spyOn(clock, 'now').mockReturnValue(2) //@?now
  expect(clock.stamp('a')).toBe('a2') //@stamp
  spy.mockRestore()
})
`, ask: []string{"clock.js::now", "clock.js::stamp"}},

	{name: "testing/factory-helpers", src: `
-- test/factories.ts --
export function buildUser(over = {}) {
  return { ...over }
}
export const renderWith = (ui: any) => ui
-- src/Badge.tsx --
export const Badge = ({ n }: any) => <span>{n}</span>
-- src/Badge.test.tsx --
import { render } from '@testing-library/react'
import { Badge } from './Badge'
import { buildUser, renderWith } from '../test/factories'
it.each([1, 2])('renders %s', (n) => {
  const user = buildUser({ n }) //@buildUser
  render(renderWith(<Badge n={user} />)) //@renderWith,Badge
})
`, ask: []string{"test/factories.ts::buildUser", "test/factories.ts::renderWith", "src/Badge.tsx::Badge"}},

	{name: "decorators/method", src: `
-- decorators.ts --
export function log(target: any, key: string, d: PropertyDescriptor) {}
export function retry(times: number) {
  return (t: any, k: string, d: PropertyDescriptor) => d
}
export function entity<T>(ctor: T) {
  return ctor
}
-- job.ts --
import { log, retry, entity } from './decorators'
@entity //@entity
export class Job {
  @log //@log
  run() {
    this.step() //@step
  }
  @retry(3) step() {} //@retry
}
export const start = (j: Job) => j.run() //@run
`, ask: []string{"decorators.ts::log", "decorators.ts::retry", "decorators.ts::entity", "job.ts::Job.step", "job.ts::Job.run"}},

	{name: "generators/delegate", src: `
-- walk.ts --
export function* leaves(n: any): Generator<any> {
  if (!n.kids) yield n
  else for (const k of n.kids) yield* leaves(k) //@?leaves
}
export async function* pages(fetchPage: (i: number) => Promise<any>) {
  yield await fetchPage(0) //@load
}
-- main.ts --
import { leaves, pages } from './walk'
async function load(i: number) {}
export async function main(tree: any) {
  for (const x of leaves(tree)) {} //@leaves
  for await (const p of pages(load)) {} //@pages,load
}
`, ask: []string{"walk.ts::leaves", "walk.ts::pages", "main.ts::load"}},

	{name: "dynamic/import", src: `
-- jobs/report.ts --
export function build() {}
export function send() {}
export default function archive() {}
-- run.ts --
export async function run() {
  const { build } = await import('./jobs/report')
  build() //@build
  const mod = await import('./jobs/report')
  mod.send() //@send
  mod.default() //@archive
}
export function later() {
  return import('./jobs/report').then((m) => m.send()) //@send
}
export function tail() {
  return import('./jobs/report').then(({ default: keep, build: make }) => {
    keep() //@archive
    make() //@build
  })
}
`, ask: []string{"jobs/report.ts::build", "jobs/report.ts::send", "jobs/report.ts::archive"}},

	{name: "dynamic/lazy", src: `
-- Settings.tsx --
export default function Settings() {
  return <div />
}
-- routes.tsx --
import { lazy, Suspense } from 'react'
const SettingsPage = lazy(() => import('./Settings')) //@?Settings
export const routes = () => (
  <Suspense>
    <SettingsPage /> //@Settings
  </Suspense>
)
`, ask: []string{"Settings.tsx::Settings"}},

	{name: "values/maps", src: `
-- ops.ts --
export function plus(a: number, b: number) {
  return a + b
}
export function minus(a: number, b: number) {
  return a - b
}
export const OPS: Record<string, any> = { '+': plus, '-': minus } //@plus,minus
-- calc.ts --
import { OPS, plus } from './ops'
export function calc(op: string) {
  return OPS[op](1, 2) //@?plus,?minus
}
export function total(xs: number[]) {
  return xs.reduce(plus, 0) //@plus
}
`, ask: []string{"ops.ts::plus", "ops.ts::minus"}},

	{name: "values/registry", src: `
-- plugins.ts --
const registry: any[] = []
export function use(p: any) {
  registry.push(p)
}
export function runAll() {
  for (const p of registry) p.setup() //@setupA
}
-- a.ts --
import { use } from './plugins'
export const pluginA = {
  setup() {},
}
use(pluginA) //@use,pluginA
-- main.ts --
import './a'
import { runAll } from './plugins'
runAll() //@runAll
`, ask: []string{"plugins.ts::use", "a.ts::pluginA.setup=setupA", "plugins.ts::runAll"}},

	{name: "values/callback-param", src: `
-- retry.ts --
export async function withRetry(fn: () => Promise<void>) {
  await fn() //@sync
}
-- sync.ts --
import { withRetry } from './retry'
export async function sync() {}
export const start = () => withRetry(sync) //@sync,withRetry
export const timer = () => setTimeout(sync, 10) //@sync
export const chain = () => Promise.resolve().then(sync) //@sync
`, ask: []string{"sync.ts::sync", "retry.ts::withRetry"}},

	{name: "values/object-config", src: `
-- columns.tsx --
import { money, when } from './format'
export const columns = [
  { key: 'total', render: money }, //@money
  { key: 'at', render: when }, //@when
]
-- format.ts --
export const money = (n: number) => n
export const when = (n: number) => n
-- Table.tsx --
import { columns } from './columns'
export const Table = ({ row }: any) => columns.map((c) => <td key={c.key}>{c.render(row)}</td>) //@money,when
`, ask: []string{"format.ts::money", "format.ts::when"}},
}
