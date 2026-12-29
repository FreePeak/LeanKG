package core_test

import "testing"

// A name that comes from a property, a field or a constructor is given by a
// caller or a subclass: those are the entries, and one row stays when none is
// proven.
func TestEntryPointsNameFromCaller(t *testing.T) {
	e := engineOver(t, readMarked(`
-- bull.ts --
import { Worker } from 'bullmq'
export class Bull {
  createWorker(topic: string, processor: any) { return new Worker(topic, processor) }
}
-- base.ts --
import { Bull } from './bull'
export class Base {
  constructor(public readonly topic: string, private bull: Bull) {}
  start(processor: any) { this.bull.createWorker(this.topic, processor) }
}
-- direct.ts --
import { Worker } from 'bullmq'
export class Direct {
  constructor(name: string) { new Worker(name, async () => {}) }
}
-- topics.ts --
export enum Topic { A = 'alpha', B = 'beta' }
-- a.ts --
import { Base } from './base'
import { Direct } from './direct'
import { Topic } from './topics'
export class A extends Base { constructor(b: any) { super(Topic.A, b) } }
export class B extends Base { constructor(b: any) { super(Topic.B, b) } }
export class C extends Direct { constructor() { super('gamma') } }
new Direct('delta')
export class Look extends Map { constructor() { super('not-a-queue' as any) } }
-- lone.ts --
import { Bull } from './bull'
export class Lone { constructor(private topic: string, private bull: Bull) {} go(p: any) { this.bull.createWorker(this.topic, p) } }
-- tools.ts --
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js'
export function createTool(server: McpServer, { url, token }: any, config: any) {
  const callback = async () => {}
  server.registerTool(config.name, {}, callback)
}
-- use.ts --
import { createTool } from './tools'
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js'
const server = new McpServer({})
createTool(server, {}, { name: 'search' })
createTool(server, {}, { name: 'fetch' })
declare const items: any[]
items.forEach((item) => createTool(server, {}, item))
export function more(one: any) { createTool(server, {}, one.spec) }
import { NAMES } from '@other/names'
createTool(server, {}, { name: NAMES.read })
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"queue alpha a.ts:4 A",
		"queue beta a.ts:5 B",
		"queue gamma a.ts:6 C",
		"queue delta a.ts:7 inline in direct.ts::Direct",
		"queue {this.topic} lone.ts:2 unresolved: p (unresolved)",
		"message tool search use.ts:4 inline in tools.ts::createTool",
		"message tool fetch use.ts:5 inline in tools.ts::createTool",
		// One row stands for the callers whose name is not proven.
		"message tool {config.name} tools.ts:4 callback (unresolved)",
		// A constant that is not found still names one entry of its own.
		"message tool {NAMES.read} use.ts:10 inline in tools.ts::createTool (unresolved)",
	})
}
