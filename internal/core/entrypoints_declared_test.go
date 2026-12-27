package core_test

// What a registering function is called with: declarations that a lazy command
// map covers, and names that come from a property, a field or a base class.

import "testing"

// A declaration that the map of handlers covers is a repeat of its row, and a
// declaration that only groups others is no command.
func TestEntryPointsDeclaredCommands(t *testing.T) {
	e := engineOver(t, readMarked(`
-- spec.ts --
import { Command } from 'effect/cli'
export function make(name: string, options?: any) {
  const aliases = options.aliases.map((alias: string) => Command.make(alias, {}))
  return Command.make(name, {})
}
export * as Spec from './spec'
-- commands.ts --
import { Spec } from './spec'
export const Commands = Spec.make(typeof NAME === 'string' ? NAME : 'tool', {
  commands: [
    Spec.make('upgrade', {}),
    Spec.make('auth', { commands: [Spec.make('list', {}), Spec.make('login', {})] }),
    Spec.make('service', { commands: [Spec.make('status', {})] }),
  ],
})
-- index.ts --
import { Runtime } from './runtime'
import { Commands } from './commands'
Runtime.handlers(Commands, { upgrade: () => import('./up'), auth: { list: () => import('./up'), login: () => import('./up') } })
-- runtime.ts --
import { Command } from 'effect/cli'
export * as Runtime from './runtime'
export function handlers(a: any, b: any) {}
-- up.ts --
export default function up() {}
`).files)
	rows, _ := entryLines(t, e, "", nil)
	wantRows(t, rows, []string{
		"command upgrade index.ts:3 up.ts::up",
		"command auth list index.ts:3 up.ts::up",
		"command auth login index.ts:3 up.ts::up",
		"command service status commands.ts:6 unresolved: no handler found",
	})
}
