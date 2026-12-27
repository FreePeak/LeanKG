package core_test

// What runs for as long as the process does, and is listened to from outside
// the function that made it.

import "testing"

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
