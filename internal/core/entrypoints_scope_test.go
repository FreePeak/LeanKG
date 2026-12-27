package core_test

// What runs for as long as the process does, and is listened to from outside
// the function that made it.

import (
	"strings"
	"testing"
)

// A repetition that ends is a poll or a retry, no schedule.
func TestEntryPointsBoundedRepeat(t *testing.T) {
	e := engineOver(t, readMarked(`
-- a.ts --
import { Effect, Schedule } from 'effect'
declare const job: any, done: any
export const forever = Effect.repeat(job, Schedule.spaced('1 minute'))
export const piped = job.pipe(Effect.repeat(Schedule.spaced('2 minutes').pipe(Schedule.jittered)))
export const options = Effect.repeat(job, { schedule: Schedule.spaced('3 minutes') })
export const until = Effect.repeat(job, { schedule: Schedule.spaced('4 minutes'), until: done })
export const times = Effect.repeat(job, { schedule: Schedule.spaced('5 minutes'), times: 3 })
export const loose = Effect.repeat(job, { schedule: Schedule.spaced('6 minutes'), while: done })
export const upTo = Effect.repeat(job, Schedule.spaced('7 minutes').pipe(Schedule.upTo('1 hour')))
export const recurs = Effect.repeat(job, Schedule.recurs(3))
export const both = Effect.repeat(job, Schedule.spaced('8 minutes').pipe(Schedule.intersect(Schedule.recurs(3))))
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"schedule repeat Schedule.spaced('1 minute') a.ts:3 inline",
		"schedule repeat Schedule.spaced('2 minutes').pipe(Schedu... a.ts:4 inline",
		"schedule repeat Schedule.spaced('3 minutes') a.ts:5 inline",
	})
}

// An emitter made inside a function lives and dies with a call of it, and a
// minified bundle is nobody's source. A server that a function starts stays.
func TestEntryPointsListenerScope(t *testing.T) {
	bundle := "import{EventEmitter as E}from'events';const b=new E();b.on('bundled',()=>{});" + strings.Repeat("var a=1;", 400) + "\n"
	e := engineOver(t, map[string]string{"dist.js": bundle, "a.ts": `import { EventEmitter } from 'events'
import { WebSocket, WebSocketServer } from 'ws'
export const bus = new EventEmitter()
bus.on('kept', () => {})
export function wire() { bus.on('wired', () => {}) }
export function run() {
  const local = new EventEmitter()
  local.on('dropped', () => {})
  new EventEmitter().on('dropped too', () => {})
}
export function dial(url: string) {
  const ws = new WebSocket(url)
  ws.on('message', () => {})
}
export function serve() {
  const wss = new WebSocketServer({ port: 1 })
  wss.on('connection', () => {})
}
`})
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"event kept a.ts:4 inline",
		"event wired a.ts:5 inline in wire",
		"websocket connection a.ts:17 inline in serve",
	})
}

// The state line names what is seen and not read; a timer that is not judged
// leaves the rest complete.
func TestEntryPointsSeenForms(t *testing.T) {
	timer := "export function poll() { setInterval(() => {}, 5) }\n"
	e := engineOver(t, map[string]string{"a.ts": timer})
	if _, state := entryLines(t, e, "", nil); state != "-- complete for known forms, 1 timer not judged; index fresh" {
		t.Errorf("one timer: state %q", state)
	}
	e = engineOver(t, map[string]string{"bus.ts": "export class EventBus { subscribe(n: string, f: any) {} }\n", "a.ts": `import { createServer } from 'node:http'
import { of } from 'rxjs'
import { EventBus } from './bus'
process.on('SIGINT', () => {})
createServer(() => {})
export function w(bus: EventBus) { bus.subscribe('x', () => {}) }
const own = { createServer() {}, on(n: string) {} }
own.createServer()
own.on('y')
of(1).subscribe(() => {})
`})
	if _, state := entryLines(t, e, "", nil); state != "-- not verified: seen, not read: net/http servers, process.on, project event buses; index fresh" {
		t.Errorf("seen forms: state %q", state)
	}
	e = engineOver(t, map[string]string{"a.ts": "const own = { createServer() {}, on(n: string, f: any) {} }\nown.createServer()\nown.on('exit', () => {})\nprocess.stdout.on('data', () => {})\n"})
	if _, state := entryLines(t, e, "", nil); state != "-- complete for known forms; index fresh" {
		t.Errorf("look-alikes: state %q", state)
	}
}
