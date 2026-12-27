package core_test

// Answer defects found on a NestJS repository, each as a small project.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// boundCallers checks that the rows of the callers of symbol are exactly the
// lines of src marked key: bound, not merely listed as possible.
func boundCallers(t *testing.T, src string, asks map[string]string) {
	t.Helper()
	p := readMarked(src)
	e := engineOver(t, p.files)
	for symbol, key := range asks {
		got, err := e.Relations(context.Background(), "callers", symbol, 0, 100, "")
		if err != nil {
			t.Fatalf("%s: %v", symbol, err)
		}
		var rows []string
		for _, r := range got.Rows {
			for _, line := range r.Lines {
				rows = append(rows, fmt.Sprintf("%s:%d", r.File, line))
			}
		}
		slices.Sort(rows)
		if want := slices.Sorted(maps.Keys(p.uses[key])); !slices.Equal(rows, want) {
			t.Errorf("%s: callers %v, want %v (possible %v)", symbol, rows, want, got.Possible)
		}
	}
}

// An alias of this is this, whatever its name; a parameter or a reassigned
// variable of the same name is not.
func TestScriptAliasOfThis(t *testing.T) {
	boundCallers(t, `
-- uc.ts --
export class Uc {
  execute() {}
}
-- worker.ts --
import { Uc } from './uc'
export class Worker {
  next: any
  constructor(private x: Uc) {}
  run() {}
  start() {
    const _this = this
    return async () => {
      await _this.x.execute() //@execute
      _this.run() //@run
    }
  }
  typed() {
    let that: Worker = this as Worker
    that.x.execute() //@execute
    that.run() //@run
  }
  param(_this: any) {
    _this.run()
    _this.x.execute()
  }
  walk() {
    let node = this
    node = node.next
    node.run()
  }
}
`, map[string]string{"uc.ts::Uc.execute": "execute", "worker.ts::Worker.run": "run"})
}

// A decorated parameter keeps its declared type. An interface bound by a token
// names no implementation.
func TestScriptDecoratedParameterType(t *testing.T) {
	boundCallers(t, `
-- uc.ts --
export class Uc {
  execute() {}
}
-- mail.ts --
export interface Mailer {
  send(): void
}
export class Smtp implements Mailer {
  send() {}
}
-- svc.ts --
import { Body, Inject, forwardRef } from '@nestjs/common'
import { Uc } from './uc'
import { Mailer } from './mail'
export class Service {
  constructor(
    @Inject('UC') private uc: Uc, //@Uc
    @Inject(forwardRef(() => Uc)) private readonly late: Uc, //@Uc
    @Inject('MAILER') private readonly mailer: Mailer,
    @Inject('UC') plain: Uc, //@Uc
  ) {
    plain.execute() //@execute
  }
  go(@Body('a', new Pipe()) body: Uc) { //@Uc
    this.uc.execute() //@execute
    this.late.execute() //@execute
    body.execute() //@execute
    this.mailer.send()
  }
}
`, map[string]string{"uc.ts::Uc.execute": "execute", "mail.ts::Smtp.send": "none", "uc.ts::Uc": "Uc"})
}

// The written Class.method finds its element however many methods share the
// name.
func TestScriptMemberAmongManyNamesakes(t *testing.T) {
	files := map[string]string{
		"libs/deeply/nested/subscriber-job-bound.ts": "export class SubscriberJobBound {\n  execute() {}\n}\n",
		"libs/deeply/nested/pkg/run.ts":              "export function execute() {}\n",
	}
	for i := range 230 {
		files[fmt.Sprintf("a/%03d.ts", i)] = fmt.Sprintf("export class C%03d {\n  execute() {}\n}\n", i)
	}
	e := engineOver(t, files)
	for symbol, want := range map[string]string{
		"SubscriberJobBound.execute":                                 "libs/deeply/nested/subscriber-job-bound.ts::SubscriberJobBound.execute",
		"nested/subscriber-job-bound.ts::SubscriberJobBound.execute": "libs/deeply/nested/subscriber-job-bound.ts::SubscriberJobBound.execute",
		"pkg.execute": "libs/deeply/nested/pkg/run.ts::execute",
	} {
		got, err := e.Relations(context.Background(), "callers", symbol, 0, 100, "")
		if err != nil || got.Seed != want {
			t.Errorf("%s: seed %q, %v; want %q", symbol, got.Seed, err, want)
		}
	}
}

// A method that the framework calls says so, and has no complete list of none.
func TestScriptMethodsTheFrameworkCalls(t *testing.T) {
	e := engineOver(t, map[string]string{
		"tasks.ts": `import { Cron as Every } from '@nestjs/schedule'
import { Controller, Get, Injectable } from '@nestjs/common'
import { OnEvent } from '@nestjs/event-emitter'
import { SubscribeMessage, OnGatewayConnection } from '@nestjs/websockets'
@Controller()
export class Tasks implements OnGatewayConnection {
  @Every('* * * * *')
  tick() {}
  @Get('x')
  @Log({ level: 1 })
  read() {}
  @OnEvent('made') made = async () => {}
  @SubscribeMessage('ping') ping() {}
  onModuleInit() {}
  handleConnection() {}
  @Log()
  helper() {}
}
`,
		"plain.ts": `import { Get } from './mine'
export class Plain {
  @Get()
  read() {}
  onModuleInit() {}
}
`,
		"mine.ts": "export function Get() {\n  return () => {}\n}\n",
	})
	for symbol, want := range map[string]string{
		"tasks.ts::Tasks.tick":             "@Cron of @nestjs/schedule",
		"tasks.ts::Tasks.read":             "@Get of @nestjs/common",
		"tasks.ts::Tasks.made":             "@OnEvent of @nestjs/event-emitter",
		"tasks.ts::Tasks.ping":             "@SubscribeMessage of @nestjs/websockets",
		"tasks.ts::Tasks.onModuleInit":     "onModuleInit",
		"tasks.ts::Tasks.handleConnection": "handleConnection",
		"tasks.ts::Tasks.helper":           "",
		"plain.ts::Plain.read":             "",
		"plain.ts::Plain.onModuleInit":     "",
	} {
		got, err := e.Relations(context.Background(), "callers", symbol, 0, 100, "")
		if err != nil {
			t.Fatalf("%s: %v", symbol, err)
		}
		called := want != ""
		if got.ByFramework != called || strings.Contains(got.Note, "the framework calls it") != called || !strings.Contains(got.Note, want) {
			t.Errorf("%s: by framework %v, note %q, want %q", symbol, got.ByFramework, got.Note, want)
		}
		out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: symbol})
		if err != nil {
			t.Fatalf("%s: %v", symbol, err)
		}
		if g := fmt.Sprint(out["guidance"]); strings.Contains(g, "the framework calls it") != called {
			t.Errorf("%s: guidance %q", symbol, g)
		}
	}
}
