package core_test

// Entry points: what a framework is told to call, proven through imports.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// entryLines is the compact answer of action entrypoints: its rows without the
// state line, and the state line.
func entryLines(t *testing.T, e *core.Engine, query string, args map[string]any) (rows []string, state string) {
	t.Helper()
	// As every command that indexes does.
	if err := e.RefreshInventory(context.Background()); err != nil {
		t.Fatal(err)
	}
	text, _, err := e.Compact(context.Background(), core.QueryRequest{Action: "entrypoints", Query: query, Limit: 200, Args: args})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if strings.HasPrefix(line, "-- ") {
			state = line
		} else {
			rows = append(rows, line)
		}
	}
	return rows, state
}

func wantRows(t *testing.T, got, want []string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	got = slices.Sorted(slices.Values(got))
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestEntryPointsNest(t *testing.T) {
	e := engineOver(t, readMarked(`
-- names.ts --
export * from './values'
-- values.ts --
export enum Queues { MAIL = 'mail' }
export const PREFIX = 'admin'
-- users.controller.ts --
import { Controller, Get, Post, Version } from '@nestjs/common'
import { PREFIX } from './names'
@Controller({ path: BACKTICK/usersBACKTICK, version: '2' })
export class Users {
  @Get(':id')
  one() {}
  @Post()
  @Version('3')
  make() {}
}
@Controller(PREFIX)
export class Admin {
  @Get(['a', 'b'])
  two() {}
}
@Controller(missing.path)
export class Lost {
  @Get()
  none() {}
}
-- jobs.ts --
import { Cron, CronExpression, Interval } from '@nestjs/schedule'
import { OnEvent } from '@nestjs/event-emitter'
import { MessagePattern, EventPattern } from '@nestjs/microservices'
import { SubscribeMessage, WebSocketGateway } from '@nestjs/websockets'
import { Processor, WorkerHost, OnWorkerEvent } from '@nestjs/bullmq'
import { Queues } from './names'
export class Jobs {
  @Cron(CronExpression.EVERY_HOUR)
  hourly() {}
  @Interval(5000)
  tick() {}
  @OnEvent('user.made')
  made() {}
  @MessagePattern({ cmd: 'sum' })
  sum() {}
  @EventPattern('paid')
  paid() {}
}
@WebSocketGateway()
export class Gate {
  @SubscribeMessage('join')
  join() {}
}
@Processor(Queues.MAIL)
export class Mail extends WorkerHost {
  async process() {}
  @OnWorkerEvent('failed')
  failed() {}
  helper() {}
}
-- own.ts --
// The same names from another module register nothing.
import { Get, Cron, Controller } from './decorators'
@Controller('x')
export class Own {
  @Get('y') a() {}
  @Cron('* * * * *') b() {}
}
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"http GET /v2/users/:id users.controller.ts:5 Users.one",
		"http POST /v3/users users.controller.ts:7 Users.make",
		"http GET /admin/a users.controller.ts:13 Admin.two",
		"http GET /admin/b users.controller.ts:13 Admin.two",
		"http GET /{missing.path} users.controller.ts:18 Lost.none (unresolved)",
		"schedule cron {CronExpression.EVERY_HOUR} jobs.ts:8 Jobs.hourly (unresolved)",
		"schedule interval 5000ms jobs.ts:10 Jobs.tick",
		"event user.made jobs.ts:12 Jobs.made",
		"message {cmd: sum} jobs.ts:14 Jobs.sum",
		"event paid jobs.ts:16 Jobs.paid",
		"websocket join jobs.ts:21 Gate.join",
		"queue mail jobs.ts:26 Mail.process",
		"event queue mail failed jobs.ts:27 Mail.failed",
	})
	if want := "-- complete for known forms, unresolved=2; index fresh"; state != want {
		t.Errorf("state %q, want %q", state, want)
	}
	only, _ := entryLines(t, e, "users/", map[string]any{"kind": "http"})
	wantRows(t, only, []string{"http GET /v2/users/:id users.controller.ts:5 Users.one"})
}

func TestEntryPointsByCall(t *testing.T) {
	e := engineOver(t, readMarked(`
-- app.ts --
import express, { Router } from 'express'
import { list } from './handlers'
import { ROUTES } from './names'
export const app = express()
const router = Router()
router.get('/items', list)
router.route('/items/:id').get(list).delete((req, res) => {})
app.use('/api', router)
app.get('view engine')
app.post(ROUTES.pay, wrap(list))
export function setup() { app.put('/in', async () => {}) }
-- names.ts --
export const ROUTES = { pay: '/pay' }
-- handlers.ts --
export function list() {}
-- other.ts --
import { app } from './app'
import { list } from './handlers'
app.patch('/far', list)
-- client.ts --
import axios from 'axios'
const api = axios.create()
api.get('/nope', { a: 1 })
const cache = new Map()
cache.get('/nope', 2)
-- hono.ts --
import { Hono } from 'hono'
export default new Hono().basePath('/h').get('/a', (c) => c.text('a')).on('PUT', '/b', (c) => c)
-- fast.ts --
import Fastify, { FastifyInstance } from 'fastify'
const server = Fastify()
server.route({ method: ['GET', 'HEAD'], url: '/f', handler: serve })
function serve() {}
export async function plugin(f: FastifyInstance) { f.post('/g', { schema: {} }, serve) }
-- work.ts --
import { Worker } from 'bullmq'
import { list } from './handlers'
new Worker('mails', list)
export function make(topic: string) { return new Worker(topic, async () => {}) }
-- cli.ts --
import { Command } from 'commander'
import * as vscode from 'vscode'
import { list } from './handlers'
const program = new Command()
program.command('show <id>').description('x').action(list)
const group = program.command('contact')
group.command(BACKTICKadd <name>BACKTICK).action(list)
export function activate() { vscode.commands.registerCommand('ext.run', list) }
-- args.js --
const yargs = require('yargs')
yargs(process.argv).command('serve [port]', 'run it', () => {}, function () {}).argv
-- app.spec.ts --
import express from 'express'
const t = express()
t.get('/test-only', () => {})
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"http GET /api/items app.ts:6 handlers.ts::list",
		"http GET /api/items/:id app.ts:7 handlers.ts::list",
		"http DELETE /api/items/:id app.ts:7 inline",
		"http POST /pay app.ts:10 unresolved: wrap(list)",
		"http PUT /in app.ts:11 inline in setup",
		"http PATCH /far other.ts:3 handlers.ts::list",
		"http GET /h/a hono.ts:2 inline",
		"http PUT /h/b hono.ts:2 inline",
		"http GET /f fast.ts:3 serve",
		"http HEAD /f fast.ts:3 serve",
		"http POST /g fast.ts:5 serve",
		"queue mails work.ts:3 handlers.ts::list",
		"queue {topic} work.ts:4 inline in make (unresolved)",
		"command show cli.ts:5 handlers.ts::list",
		"command contact add cli.ts:7 handlers.ts::list",
		"command ext.run cli.ts:8 handlers.ts::list",
		"command serve args.js:2 inline",
	})
	if want := "-- complete for known forms, unresolved=2, 1 in tests left out; index fresh"; state != want {
		t.Errorf("state %q, want %q", state, want)
	}
}

func TestEntryPointsEffect(t *testing.T) {
	e := engineOver(t, readMarked(`
-- protocol.ts --
import { HttpApiEndpoint, HttpApiGroup } from 'effect/http-api'
export const Shell = HttpApiGroup.make('server.shell')
  .add(
    HttpApiEndpoint.get('shell.list', '/api/shell', {}),
  )
  .add(HttpApiEndpoint.post('shell.create', '/shell', {}).annotate({}))
  .add(HttpApiEndpoint.delete('shell.remove', '/api/shell/:id'))
  .prefix('/v9')
-- server.ts --
import { HttpApiBuilder } from 'effect/http-api'
import { Effect } from 'effect'
import { Api } from './api'
import { create } from './impl'
export const H = HttpApiBuilder.group(Api, 'server.shell', (handlers) =>
  handlers
    .handle('shell.list', Effect.fnUntraced(function* () {}))
    .handleRaw('shell.create', create),
)
-- impl.ts --
export function create() {}
-- spec.ts --
import { Command } from 'effect/cli'
export function make(name: string, params: any) { return Command.make(name, params) }
export * as Spec from './spec'
-- commands.ts --
import { Command } from 'effect/cli'
import { Spec } from './spec'
export const Run = Spec.make('run', {})
export const Root = Command.make('root', {}, () => {})
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"http GET /v9/api/shell protocol.ts:4 server.ts:7 inline",
		"http POST /v9/shell protocol.ts:6 impl.ts::create",
		"http DELETE /v9/api/shell/:id protocol.ts:7 unresolved: no handler found",
		"command run commands.ts:3 unresolved: no handler found",
		"command root commands.ts:4 inline",
	})
	if !strings.HasPrefix(state, "-- complete for known forms") {
		t.Errorf("state %q", state)
	}
}

// The state line says what was not read.
func TestEntryPointsNotRead(t *testing.T) {
	e := engineOver(t, readMarked(`
-- a.ts --
import Koa from 'koa'
import { createConnection } from 'vscode-languageserver/node'
import express from 'express'
const app = express()
app.get('/a', () => {})
const own = makeApp()
own.get('/b', () => {})
-- broken.ts --
export function x( {
-- main.go --
package main
func main() {}
`).files)
	_, state := entryLines(t, e, "", nil)
	want := "-- not verified: koa and vscode-languageserver not read, 1 route-like call on an unproven receiver, 1 file not parsed whole, only TypeScript and JavaScript are read; index fresh"
	if state != want {
		t.Errorf("state %q\nwant  %q", state, want)
	}
}

// liveDB is where the store of the last liveRepo is.
var liveDB string

// liveRepo is a directory and its store: write puts a file there, run indexes
// it again and answers with the rows.
func liveRepo(t *testing.T) (dir string, write func(name, src string), run func() []string) {
	t.Helper()
	ctx := context.Background()
	dir = t.TempDir()
	write = func(name, src string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	liveDB = filepath.Join(t.TempDir(), "s.db")
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: liveDB, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run = func() []string {
		t.Helper()
		if _, err := index.IndexDir(ctx, st, dir); err != nil {
			t.Fatal(err)
		}
		e := core.New(st, core.Options{ProjectDir: dir})
		defer e.Close()
		rows, _ := entryLines(t, e, "", nil)
		return rows
	}
	return dir, write, run
}

// An updated index answers as a fresh one, also after a constant of another
// file changed and after a file left.
func TestEntryPointsUpdated(t *testing.T) {
	dir, write, run := liveRepo(t)
	write("path.ts", "export const P = '/old'\n")
	write("a.ts", "import express from 'express'\nimport { P } from './path'\nimport { app } from './app'\nconst a = express()\na.get(P, () => {})\napp.get('/late', () => {})\n")
	write("b.ts", "import express from 'express'\nconst a = express()\na.get('/b', () => {})\n")
	write("app.ts", "export const app = new Map()\n")
	wantRows(t, run(), []string{"http GET /old a.ts:5 inline", "http GET /b b.ts:3 inline"})
	write("path.ts", "export const P = '/new/path'\n")
	write("app.ts", "import express from 'express'\nexport const app = express()\n")
	if err := os.Remove(filepath.Join(dir, "b.ts")); err != nil {
		t.Fatal(err)
	}
	wantRows(t, run(), []string{"http GET /new/path a.ts:5 inline", "http GET /late a.ts:6 inline"})
}

// The prefix that an application of another directory was made with is part of
// what that file shows: a change of it links its users again.
func TestEntryPointsPrefixElsewhere(t *testing.T) {
	_, write, run := liveRepo(t)
	write("a/api.ts", "import { Hono } from 'hono'\nexport const api = new Hono().basePath('/v1')\n")
	write("b/routes.ts", "import { api } from '../a/api'\napi.get('/x', () => {})\n")
	wantRows(t, run(), []string{"http GET /v1/x b/routes.ts:2 inline"})
	write("a/api.ts", "import { Hono } from 'hono'\nexport const api = new Hono().basePath('/v2')\n")
	wantRows(t, run(), []string{"http GET /v2/x b/routes.ts:2 inline"})
}

// What a function of another directory registers is part of what it shows.
func TestEntryPointsWrapperElsewhere(t *testing.T) {
	_, write, run := liveRepo(t)
	write("lib/register.ts", "import * as vscode from 'vscode'\nexport function register(name: string, fn: any) { return vscode.commands.registerCommand(name, fn) }\n")
	write("app/x.ts", "import { register } from '../lib/register'\nregister('a.b', () => {})\n")
	before := run()
	if !slices.ContainsFunc(before, func(r string) bool { return strings.Contains(r, "command a.b app/x.ts:2") }) {
		t.Fatalf("rows %q lack the call of the function", before)
	}
	write("lib/register.ts", "export function register(name: string, fn: any) { return [name, fn] }\n")
	wantRows(t, run(), nil)
}

// A handler that only a test gives handles nothing in production.
func TestEntryPointsHandlerOfTest(t *testing.T) {
	e := engineOver(t, readMarked(`
-- api.ts --
import { HttpApiEndpoint } from 'effect/http-api'
export const E = HttpApiEndpoint.get('one.list', '/one')
-- api.spec.ts --
import { HttpApiBuilder } from 'effect/http-api'
import { Api } from './api'
export const H = HttpApiBuilder.group(Api, 'one', (handlers) => handlers.handle('one.list', () => {}))
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{"http GET /one api.ts:2 unresolved: no handler found"})
}

// .handle is a handler of an endpoint only on the value that the group of the
// builder passes to its callback.
func TestEntryPointsHandleReceiver(t *testing.T) {
	e := engineOver(t, readMarked(`
-- api.ts --
import { HttpApiEndpoint } from 'effect/http-api'
export const E = HttpApiEndpoint.get('one', '/one')
export const F = HttpApiEndpoint.get('two', '/two')
-- server.ts --
import { HttpApiBuilder } from 'effect/http-api'
import { Effect } from 'effect'
import { Api } from './api'
import { bus } from './bus'
export const H = HttpApiBuilder.group(Api, 'g', Effect.fn(function* (handlers) {
  bus.handle('two', () => {})
  const next = handlers.handle('one', () => {})
  return next
}))
-- bus.ts --
export const bus = { handle(n: string, f: any) {} }
bus.handle('one', () => {})
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"http GET /one api.ts:2 server.ts:7 inline",
		"http GET /two api.ts:3 unresolved: no handler found",
	})
}

// A mount takes the router that the name means there, through routers mounted
// on routers; what cannot be joined is said.
func TestEntryPointsMounts(t *testing.T) {
	e := engineOver(t, readMarked(`
-- a.ts --
import express, { Router } from 'express'
const app = express()
const v1 = Router()
const admin = Router()
app.use('/api', v1)
v1.use('/admin', admin)
admin.get('/a', () => {})
export function other(admin: Router) { admin.get('/param', () => {}) }
app.use(express.json())
app.use('/static', express.static('public'))
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{"http GET /api/admin/a a.ts:7 inline", "http GET /param a.ts:8 inline in other"})
	if !strings.HasPrefix(state, "-- complete for known forms") {
		t.Errorf("state %q", state)
	}
	for name, use := range map[string]string{"a constant path": "app.use(API, r)\nr.get('/x', () => {})", "a made router": "function make() { return Router() }\napp.use('/u', make())"} {
		e := engineOver(t, map[string]string{"a.ts": "import express, { Router } from 'express'\nimport { API } from './c'\nconst app = express()\nconst r = Router()\n" + use + "\n", "c.ts": "export const API = '/api'\n"})
		rows, state := entryLines(t, e, "", nil)
		if strings.HasPrefix(use, "app.use(API") {
			wantRows(t, rows, []string{"http GET /api/x a.ts:6 inline"})
		} else if !strings.Contains(state, "mount prefixes of other files not joined") {
			t.Errorf("%s: state %q does not say that a prefix is not joined", name, state)
		}
	}
}

// A value that changes is no constant, and a template keeps its source form.
func TestEntryPointsLabels(t *testing.T) {
	e := engineOver(t, readMarked(`
-- c.ts --
export let moved = '/old'
moved = '/new'
export const joined = '/base'.concat('/more')
export const sum = '/a' +
  'b'
export const ID = 'ident' as const
-- a.ts --
import express from 'express'
import { moved, joined, sum, ID } from './c'
const app = express()
app.get(moved, () => {})
app.get(joined, () => {})
app.get(sum, () => {})
app.get(BACKTICK/users/${ID}/aBACKTICK, () => {})
app.get(BACKTICK/u/${req.id + 1}BACKTICK, () => {})
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"http GET /{moved} a.ts:4 inline (unresolved)",
		"http GET /{joined} a.ts:5 inline (unresolved)",
		"http GET /{sum} a.ts:6 inline (unresolved)",
		"http GET /users/ident/a a.ts:7 inline",
		"http GET /u/${req.id + 1} a.ts:8 inline (unresolved)",
	})
}

// A function that registers by a name it is given is called once an entry; a
// command group is no command, and an action on a later line is told.
func TestEntryPointsRegistrars(t *testing.T) {
	e := engineOver(t, readMarked(`
-- reg.ts --
import * as vscode from 'vscode'
import { Worker } from 'bullmq'
export function register(name: string, fn: any) { return vscode.commands.registerCommand(name, fn) }
export class Queues {
  createWorker(topic: string, processor: any) { return new Worker(topic, processor) }
}
export function unused(name: string) { return vscode.commands.registerCommand(name, () => {}) }
-- ids.ts --
export const CMD = { a: 'cmd.a', b: 'cmd.b' }
-- use.ts --
import { register, Queues } from './reg'
import { CMD } from './ids'
function first() {}
function second() {}
register(CMD.a, first)
register(CMD.b, second)
export class S {
  constructor(private readonly q: Queues) {}
  start() { this.q.createWorker('mails', first) }
}
export function createWorker(a: string) {}
createWorker('look-alike')
-- cli.ts --
import { Command } from 'commander'
function run() {}
const program = new Command()
function add(name: string) { return program.command(name) }
add('go').action(run)
const setup = program.command('setup')
function under(name: string) { return setup.command(name) }
under('next').action(run)
const group = program.command('contact')
group.command('add').action(run)
const late = program.command('late')
late.action(run)
program
  .command('two')
  .action(run)
-- native.c --
int main(void) { return 0; }
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"command cmd.a use.ts:5 first",
		"command cmd.b use.ts:6 second",
		"queue mails use.ts:9 first",
		"command {name} reg.ts:7 inline in unused (unresolved)",
		"command go cli.ts:5 run",
		"command setup next cli.ts:8 run",
		"command contact add cli.ts:10 run",
		"command late cli.ts:11 run at :12",
		"command two cli.ts:14 run at :15",
	})
	if !strings.Contains(state, "only TypeScript and JavaScript are read") {
		t.Errorf("state %q", state)
	}
}

// Listeners count on an object that a known library made, and on what its
// connection hands over; the same calls on another object count for nothing.
func TestEntryPointsListeners(t *testing.T) {
	e := engineOver(t, readMarked(`
-- mcp.ts --
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js'
import { ListToolsRequestSchema } from '@modelcontextprotocol/sdk/types.js'
function list() {}
const server = new McpServer({ name: 'x' })
server.setRequestHandler(ListToolsRequestSchema, list)
server.registerTool('echo', {}, list)
-- sock.ts --
import { WebSocketServer } from 'ws'
import { EventEmitter } from 'events'
import type { Socket } from 'socket.io'
const wss = new WebSocketServer({ port: 1 })
wss.on('connection', (ws) => {
  ws.on('message', () => {})
})
export function join(s: Socket) { s.on('join', () => {}) }
export class Bus { private readonly events = new EventEmitter()
  start() { this.events.on('saved', () => {}) } }
const other = { on(n: string, f: any) {} }
other.on('nothing', () => {})
export const ready = (s: Socket) => new Promise((resolve) => s.once('open', resolve))
-- gate.ts --
import { WebSocketGateway } from '@nestjs/websockets'
@WebSocketGateway()
export class Gate {
  handleConnection() {}
  handleDisconnect() {}
}
export class Plain { handleConnection() {} }
-- timers.ts --
import { Effect, Schedule } from 'effect'
setInterval(() => {}, 1000)
export function poll() { const t = setInterval(() => {}, 5) }
export const loop = Effect.repeat(Effect.void, Schedule.spaced('1 minute'))
export const again = Effect.retry(Effect.void, Schedule.spaced('1 minute'))
-- cli/index.ts --
import { Runtime } from './runtime'
import { lazy } from './lazy'
Runtime.handlers({}, {
  up: () => import('./up'),
  auth: { login: () => import('./login') },
})
lazy({ a: () => import('./up'), b: () => import('./login') })
-- cli/runtime.ts --
import { Command } from 'effect/cli'
export * as Runtime from './runtime'
export function handlers(a: any, b: any) {}
-- cli/lazy.ts --
export function lazy(a: any) {}
-- cli/up.ts --
export default function up() {}
-- cli/login.ts --
import { Runtime } from './runtime'
export default Runtime.handlers({}, {})
`).files)
	rows, state := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"message ListToolsRequestSchema mcp.ts:5 list",
		"message tool echo mcp.ts:6 list",
		"websocket connection sock.ts:5 inline",
		"websocket message sock.ts:6 inline",
		"websocket join sock.ts:8 inline in join",
		"event saved sock.ts:10 inline in Bus.start",
		"websocket connection gate.ts:4 Gate.handleConnection",
		"websocket disconnect gate.ts:5 Gate.handleDisconnect",
		"schedule interval 1000ms timers.ts:2 inline",
		"schedule repeat Schedule.spaced('1 minute') timers.ts:4 inline",
		"command up cli/index.ts:4 cli/up.ts::up",
		"command auth login cli/index.ts:5 cli/login.ts",
	})
	if !strings.Contains(state, "1 timer not judged") {
		t.Errorf("state %q", state)
	}
}
