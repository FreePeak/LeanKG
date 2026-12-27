package index

// Entry points: what a framework is told to call, read from the sites of one
// file (jsts.Site) and proven through its imports, never by a name alone. This
// file is the one list of the frameworks and of the forms that they register
// by. What depends on a second file is stored as a reference to it (a constant
// of a label, the handler of an endpoint) and joined when asked, so the record
// of a file changes only when the file or an export that it imports does.

import (
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/jsts"
)

const entryKVNamespace = "ts-entry" // script file -> entryRecord

// The kinds of an entry point.
const (
	EntryHTTP      = "http"
	EntrySchedule  = "schedule"
	EntryMessage   = "message"
	EntryEvent     = "event"
	EntryWebsocket = "websocket"
	EntryQueue     = "queue"
	EntryCommand   = "command"
)

// EntryKinds is every kind.
var EntryKinds = []string{EntryCommand, EntryEvent, EntryHTTP, EntryMessage, EntryQueue, EntrySchedule, EntryWebsocket}

// nestDecorator is a NestJS decorator that makes the framework call the method
// under it (kind "" for none that is an entry point of its own).
type nestDecorator struct{ kind, verb string }

// nestMethods are the method decorators of NestJS, lifecycleHooks the method
// names it calls by themselves.
var (
	nestMethods = map[string]nestDecorator{
		"Get": {EntryHTTP, "GET"}, "Post": {EntryHTTP, "POST"}, "Put": {EntryHTTP, "PUT"}, "Patch": {EntryHTTP, "PATCH"},
		"Delete": {EntryHTTP, "DELETE"}, "Options": {EntryHTTP, "OPTIONS"}, "Head": {EntryHTTP, "HEAD"}, "All": {EntryHTTP, "ALL"},
		"Sse": {EntryHTTP, "SSE"}, "Cron": {EntrySchedule, "cron"}, "Interval": {EntrySchedule, "interval"},
		"Timeout": {EntrySchedule, "timeout"}, "MessagePattern": {EntryMessage, ""}, "EventPattern": {EntryEvent, ""},
		"OnEvent": {EntryEvent, ""}, "SubscribeMessage": {EntryWebsocket, ""}, "Process": {EntryQueue, ""},
		"OnWorkerEvent": {EntryEvent, "queue"}, "OnQueueEvent": {EntryEvent, "queue"},
	}
	lifecycleHooks = map[string]bool{"onModuleInit": true, "onModuleDestroy": true, "onApplicationBootstrap": true, "onApplicationShutdown": true, "beforeApplicationShutdown": true, "afterInit": true, "handleConnection": true, "handleDisconnect": true}
)

// nestPackages hold the decorators that register; the ones that only describe,
// such as @nestjs/swagger, are not read.
var nestPackages = []string{"@nestjs/common", "@nestjs/core", "@nestjs/schedule", "@nestjs/microservices", "@nestjs/event-emitter", "@nestjs/websockets", "@nestjs/bull", "@nestjs/bullmq"}

var routeVerbs = []string{"get", "post", "put", "patch", "delete", "del", "options", "head", "all"}

// The objects a chain can be proven to be.
const (
	objExpress  = "express"
	objFastify  = "fastify"
	objHono     = "hono"
	objCommand  = "commander"
	objYargs    = "yargs"
	objVSCode   = "vscode"
	objBullMQ   = "bullmq"
	objEndpoint = "endpoint"
	objGroup    = "group"
	objBuilder  = "builder"
	objCLI      = "cli"
)

// moduleObject is the framework that the import spec belongs to, "" for none.
func moduleObject(spec string) string {
	switch spec {
	case "express":
		return objExpress
	case "fastify":
		return objFastify
	case "hono", "@hono/zod-openapi", "hono/tiny", "hono/quick":
		return objHono
	case "commander":
		return objCommand
	case "yargs", "yargs/yargs":
		return objYargs
	case "vscode":
		return objVSCode
	case "bullmq":
		return objBullMQ
	case "effect/http-api", "effect/unstable/httpapi", "@effect/platform":
		return objEndpoint
	case "effect/cli", "effect/unstable/cli", "@effect/cli":
		return objCLI
	}
	return ""
}

var moduleMembers = map[string][]string{
	objExpress:  append([]string{"route", "use"}, routeVerbs...),
	objFastify:  append([]string{"route"}, routeVerbs...),
	objHono:     append([]string{"on", "route"}, routeVerbs...),
	objCommand:  {"command", "action"},
	objYargs:    {"command"},
	objVSCode:   {"registerCommand", "registerTextEditorCommand"},
	objBullMQ:   {"new"},
	objEndpoint: append([]string{"make", "group", "handle", "handleRaw"}, routeVerbs...),
	objCLI:      {"make"},
}

// notRead is the frameworks that register handlers and are not read.
func notRead(spec string) string {
	for _, p := range []string{"koa", "@koa/router", "next/server", "@nestjs/graphql", "@trpc/server", "vscode-languageserver", "@modelcontextprotocol/sdk/server", "node-cron", "cron", "agenda", "bull", "kafkajs", "amqplib", "sqs-consumer", "socket.io", "effect/rpc", "@effect/rpc"} {
		if spec == p || strings.HasPrefix(spec, p+"/") {
			return p
		}
	}
	return ""
}

// entryWant tells the parser what to record, and notes in unread the
// frameworks of the file that are not read.
func entryWant(unread *[]string) jsts.Want {
	return func(spec string) []string {
		if spec == "" {
			return routeVerbs
		}
		if n := notRead(spec); n != "" && !slices.Contains(*unread, n) {
			*unread = append(*unread, n)
		}
		if slices.ContainsFunc(nestPackages, func(p string) bool { return spec == p || strings.HasPrefix(spec, p+"/") }) {
			return []string{"@"}
		}
		return moduleMembers[moduleObject(spec)]
	}
}

// entryPart is one piece of a label: a text, or a constant that is read when
// asked, as Key of File.
type entryPart struct {
	Text string `json:"t,omitempty"`
	Name string `json:"c,omitempty"` // a constant or an expression, as written
	File string `json:"f,omitempty"`
	Key  string `json:"k,omitempty"`
	Lang string `json:"l,omitempty"` // the language the index parsed File with
	Pre  string `json:"a,omitempty"` // before the value: "v" of a version
	Suf  string `json:"z,omitempty"`
	// Sub is the pieces of a template, read one after the other; Tmpl marks a
	// substitution among them.
	Sub  []entryPart `json:"s,omitempty"`
	Tmpl bool        `json:"m,omitempty"`
}

func text(s string) entryPart { return entryPart{Text: s} }

type entryFact struct {
	Kind     string      `json:"k,omitempty"`
	Verb     string      `json:"v,omitempty"`
	Parts    []entryPart `json:"p,omitempty"`
	Line     int         `json:"n"`
	Handler  string      `json:"h,omitempty"` // qualified name; inline: of the definition around
	Inline   bool        `json:"i,omitempty"`
	Open     string      `json:"o,omitempty"` // why the handler is not known
	Group    string      `json:"g,omitempty"` // of an endpoint and of its handler
	Endpoint string      `json:"e,omitempty"`
}

type entryRecord struct {
	Entries []entryFact `json:"e,omitempty"`
	Handles []entryFact `json:"h,omitempty"` // handlers of endpoints, by group and name
	Unread  []string    `json:"u,omitempty"`
	// Unproven counts calls that look like a route on a receiver that no import
	// proves; Mounted says that a router of another file is mounted here.
	Unproven int  `json:"q,omitempty"`
	Mounted  bool `json:"m,omitempty"`
	// Failed: the registrations of the file were not read to their end.
	Failed bool `json:"x,omitempty"`
}

func (r entryRecord) encode() string {
	if len(r.Entries)+len(r.Handles)+len(r.Unread)+r.Unproven == 0 && !r.Mounted && !r.Failed {
		return ""
	}
	b, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return string(b)
}

// proven is what a chain up to a segment is: the framework object, the path
// prefix that it carries and the segments its making took.
type proven struct {
	obj    string
	prefix []entryPart
	rest   int
}

type entryReader struct {
	p   *tsProject
	m   *tsModule
	rec entryRecord
}

// origin proves what the first upto segments of c are.
func (e *entryReader) origin(m *tsModule, c *jsts.Chain, upto, depth int) proven {
	var out proven
	if c == nil || depth > 5 {
		return out
	}
	first := jsts.Seg{}
	if len(c.Segs) > 0 {
		first = c.Segs[0]
	}
	called := first.Call && first.Name == ""
	typed := func(t *jsts.Binding) string {
		if t == nil || t.Kind != jsts.Imported {
			return ""
		}
		switch obj, name := moduleObject(t.Spec), t.Name; {
		case obj == objExpress && (name == "Express" || name == "Application" || name == "Router" || name == "IRouter"),
			obj == objHono && (name == "Hono" || name == "OpenAPIHono"),
			obj == objFastify && name == "FastifyInstance",
			obj == objCommand && name == "Command":
			return obj
		}
		return ""
	}
	if obj := typed(c.Type); obj != "" {
		out.obj = obj
	} else if c.Root.Kind == jsts.Imported && moduleObject(c.Root.Spec) != "" {
		obj, name := moduleObject(c.Root.Spec), c.Root.Name
		module := name == "default" || name == "*"
		if name == "*" && first.Name != "" {
			name, out.rest = first.Name, 1
		}
		switch obj {
		case objExpress:
			// Router is a function: its call makes a router, its members do not.
			router := name == "Router" && len(c.Segs) > out.rest && c.Segs[out.rest].Call && c.Segs[out.rest].Name == ""
			switch {
			case module && called:
				out.obj, out.rest = obj, 1
			case router:
				out.obj, out.rest = obj, out.rest+1
			case module && first.Name == "Router" && first.Call:
				out.obj, out.rest = obj, 1
			}
		case objFastify:
			if called {
				out.obj, out.rest = obj, 1
			}
		case objHono:
			if c.New && (name == "Hono" || name == "OpenAPIHono" || module) {
				out.obj, out.rest = obj, out.rest+1
			}
		case objCommand:
			switch {
			case c.New && name == "Command":
				out.obj, out.rest = obj, out.rest+1
			case name == "program":
				out.obj = obj
			case name == "createCommand" && called:
				out.obj, out.rest = obj, 1
			}
		case objYargs:
			out.obj = obj
			if called {
				out.rest = 1
			}
		case objVSCode:
			if name == "commands" {
				out.obj = obj
			}
		case objBullMQ:
			if c.New && name == "Worker" {
				out.obj = obj
			}
		case objEndpoint:
			switch name {
			case "HttpApiEndpoint":
				out.obj = objEndpoint
			case "HttpApiGroup":
				out.obj = objGroup
			case "HttpApiBuilder":
				out.obj = objBuilder
			}
		case objCLI:
			if name == "Command" {
				out.obj = objCLI
			}
		}
	} else if c.Made != nil {
		made := e.origin(m, c.Made, len(c.Made.Segs), depth+1)
		out.obj, out.prefix = made.obj, made.prefix
	} else if c.Root.Kind == jsts.Imported {
		// An application or a router that another file of the project made.
		if target, name := e.declaring(m, c.Root, c.Name); target != nil {
			if v := target.file.Made[name]; v != nil {
				made := e.origin(target, v, len(v.Segs), depth+1)
				out.obj, out.prefix = made.obj, made.prefix
			}
		}
	}
	if out.rest > upto {
		return proven{} // the object is made further on than asked
	}
	for i := out.rest; i < upto && i < len(c.Segs); i++ {
		s := c.Segs[i]
		switch {
		case (out.obj == objHono && s.Name == "basePath" || out.obj == objExpress && s.Name == "route") && len(s.Args) == 1:
			out.prefix = append(slices.Clip(out.prefix), e.part(m, s.Args[0]))
		case out.obj == objCommand && s.Name == "command" && len(s.Args) > 0:
			// A command made from a command is its subcommand.
			out.prefix = append(slices.Clip(out.prefix), firstWord(e.part(m, s.Args[0])))
		}
	}
	return out
}

// declaring is the module of the project that declares what b imports, and the
// name it declares it under.
func (e *entryReader) declaring(m *tsModule, b jsts.Binding, local string) (*tsModule, string) {
	target, _ := e.p.resolve(m.rel, b.Spec)
	name := b.Name
	for depth := 0; target != nil && depth < tsMaxFollows; depth++ {
		x, ok := target.file.Exports[name]
		if ok && x.Kind == jsts.Imported && x.Name != "*" {
			target, _ = e.p.resolve(target.rel, x.Spec)
			name = x.Name
			continue
		}
		if ok || len(target.file.Stars) == 0 {
			return target, name
		}
		var next *tsModule
		for _, spec := range target.file.Stars {
			if t, _ := e.p.resolve(target.rel, spec); t != nil && e.declares(t, name, 0) {
				next = t
				break
			}
		}
		if next == nil {
			return target, name
		}
		target = next
	}
	return nil, local
}

func (e *entryReader) declares(m *tsModule, name string, depth int) bool {
	if _, ok := m.file.Exports[name]; ok {
		return true
	}
	return depth < 4 && slices.ContainsFunc(m.file.Stars, func(spec string) bool {
		t, _ := e.p.resolve(m.rel, spec)
		return t != nil && e.declares(t, name, depth+1)
	})
}

// part is the label piece of the argument a.
func (e *entryReader) part(m *tsModule, a jsts.Arg) entryPart {
	switch a.Kind {
	case jsts.ArgString, jsts.ArgNumber:
		return text(a.Text)
	case jsts.ArgTemplate:
		var out entryPart
		for _, item := range a.Items {
			piece := e.part(m, item)
			piece.Tmpl = item.Kind != jsts.ArgString
			out.Sub = append(out.Sub, piece)
		}
		return out
	case jsts.ArgObject:
		var fields []string
		for _, f := range a.Fields {
			fields = append(fields, f.Name+": "+f.Value.Text)
		}
		return text("{" + strings.Join(fields, ", ") + "}")
	case jsts.ArgName:
		out := entryPart{Name: a.Text}
		_, member, dotted := strings.Cut(a.Text, ".")
		switch {
		case a.Bind.Kind == jsts.Imported:
			b := a.Bind
			if b.Name == "*" {
				b.Name, member, dotted = strings.Cut(member, ".")
			}
			if target, name := e.declaring(m, b, a.Text); target != nil {
				out.File, out.Key, out.Lang = target.rel, name, e.p.files[target.rel]
				if dotted {
					out.Key += "." + member
				}
			}
		case a.Module:
			out.File, out.Key, out.Lang = m.rel, a.Text, e.p.files[m.rel]
		}
		return out
	}
	return entryPart{Name: a.Text}
}

// values is a or, for an array, its items.
func values(a jsts.Arg) []jsts.Arg {
	if a.Kind == jsts.ArgArray {
		return a.Items
	}
	return []jsts.Arg{a}
}

func property(a jsts.Arg, name string) (jsts.Arg, bool) {
	for _, f := range a.Fields {
		if f.Name == name {
			return f.Value, true
		}
	}
	return jsts.Arg{}, false
}

// definition is the qualified name of definition i of the module, "" without.
func (m *tsModule) definition(i int) string {
	if i >= 0 && i < len(m.qns) {
		return m.qns[i]
	}
	return ""
}

// handled sets the handler of f from the argument that gives it, around being
// the definition that holds the registration.
func (e *entryReader) handled(f entryFact, a jsts.Arg, around int) entryFact {
	switch a.Kind {
	case jsts.ArgFunc:
		f.Handler, f.Inline = e.m.definition(around), true
	case jsts.ArgName:
		if a.Ref >= 0 && a.Ref < len(e.m.file.Refs) {
			if v, _ := e.p.ref(e.m, e.m.file.Refs[a.Ref]); v.isDef() {
				f.Handler = v.qn()
				return f
			}
		}
		f.Open = a.Text
	default:
		f.Open = a.Text
	}
	return f
}

func (e *entryReader) add(f entryFact) { e.rec.Entries = append(e.rec.Entries, f) }

// nest reads the decorators of the file.
func (e *entryReader) nest(sites []jsts.Site) {
	defs := e.m.file.Defs
	type decorator struct {
		name string
		args []jsts.Arg
		line int
		def  int
	}
	var all []decorator
	byDef := map[int]map[string][]jsts.Arg{}
	for _, s := range sites {
		b := s.Chain.Root
		if !s.Decorator || b.Kind != jsts.Imported || !strings.HasPrefix(b.Spec, "@nestjs/") || s.Def >= len(defs) {
			continue
		}
		d := decorator{name: b.Name, def: s.Def, line: defs[s.Def].Start}
		if s.Seg >= 0 {
			d.args, d.line = s.Chain.Segs[s.Seg].Args, s.Chain.Segs[s.Seg].Line
		}
		if byDef[s.Def] == nil {
			byDef[s.Def] = map[string][]jsts.Arg{}
		}
		byDef[s.Def][d.name] = d.args
		all = append(all, d)
	}
	class := func(method jsts.Def) map[string][]jsts.Arg {
		for i, d := range defs {
			if d.Kind == "class" && d.Name == method.Owner && d.Start <= method.Start && method.Start <= d.End {
				return byDef[i]
			}
		}
		return nil
	}
	queue := func(args []jsts.Arg) entryPart {
		if len(args) == 0 {
			return text("default")
		}
		if v, ok := property(args[0], "name"); ok {
			return e.part(e.m, v)
		}
		return e.part(e.m, args[0])
	}
	for _, d := range all {
		rule, known := nestMethods[d.name]
		def := defs[d.def]
		if !known || def.Kind != "method" {
			continue
		}
		f := entryFact{Kind: rule.kind, Verb: rule.verb, Line: d.line, Handler: e.m.definition(d.def)}
		owner := class(def)
		first := func() []entryPart {
			if len(d.args) == 0 {
				return nil
			}
			return []entryPart{e.part(e.m, d.args[0])}
		}
		switch {
		case rule.kind == EntryHTTP:
			e.route(f, d.args, owner, byDef[d.def])
			continue
		case d.name == "Interval" || d.name == "Timeout":
			if len(d.args) > 0 {
				ms := e.part(e.m, d.args[len(d.args)-1])
				ms.Suf = "ms"
				f.Parts = []entryPart{ms}
			}
		case d.name == "Process":
			f.Parts = append([]entryPart{queue(owner["Processor"])}, first()...)
		case rule.verb == "queue":
			f.Parts = append([]entryPart{queue(owner["Processor"])}, first()...)
		case rule.kind == EntryEvent && len(d.args) > 0:
			for _, v := range values(d.args[0]) {
				f.Parts = []entryPart{e.part(e.m, v)}
				e.add(f)
			}
			continue
		default:
			f.Parts = first()
		}
		e.add(f)
	}
	// A BullMQ processor class is called at its method "process".
	for i, d := range defs {
		if d.Kind != "method" || d.Name != "process" {
			continue
		}
		if args, ok := class(d)["Processor"]; ok && byDef[i]["Process"] == nil {
			e.add(entryFact{Kind: EntryQueue, Line: d.Start, Handler: e.m.definition(i), Parts: []entryPart{queue(args)}})
		}
	}
}

// route adds the routes of a controller method: every prefix with every path,
// in each version a decorator writes.
func (e *entryReader) route(f entryFact, args []jsts.Arg, class, method map[string][]jsts.Arg) {
	prefixes, versions := []entryPart{{Name: "no @Controller"}}, []jsts.Arg(nil)
	if c, ok := class["Controller"]; ok {
		prefixes = []entryPart{text("")}
		if len(c) > 0 {
			paths := c[0]
			if c[0].Kind == jsts.ArgObject {
				paths, _ = property(c[0], "path")
				if v, ok := property(c[0], "version"); ok {
					versions = values(v)
				}
				if paths.Text == "" {
					paths = jsts.Arg{Kind: jsts.ArgString}
				}
			}
			prefixes = nil
			for _, v := range values(paths) {
				prefixes = append(prefixes, e.part(e.m, v))
			}
		}
	}
	for _, of := range []map[string][]jsts.Arg{class, method} {
		if v := of["Version"]; len(v) > 0 {
			versions = values(v[0])
		}
	}
	paths := []jsts.Arg{{Kind: jsts.ArgString}}
	if len(args) > 0 {
		paths = values(args[0])
	}
	heads := [][]entryPart{nil}
	if len(versions) > 0 {
		heads = nil
		for _, v := range versions {
			// VERSION_NEUTRAL takes no version into the path.
			if v.Text == "VERSION_NEUTRAL" {
				heads = append(heads, nil)
				continue
			}
			p := e.part(e.m, v)
			p.Pre = "v"
			heads = append(heads, []entryPart{p})
		}
	}
	for _, head := range heads {
		for _, prefix := range prefixes {
			for _, path := range paths {
				f.Parts = append(slices.Clip(head), prefix, e.part(e.m, path))
				e.add(f)
			}
		}
	}
}

// span is the lines of a group or of a builder of endpoints.
type groupSpan struct {
	from, to int
	name     string
	prefix   []entryPart
	receiver string // of a builder: the parameter that its callback gets
}

func around(spans []groupSpan, line int) (groupSpan, bool) {
	best, found := groupSpan{}, false
	for _, s := range spans {
		if s.from <= line && line <= s.to && (!found || s.from >= best.from) {
			best, found = s, true
		}
	}
	return best, found
}

// calls reads the registrations made by a call.
func (e *entryReader) calls(sites []jsts.Site) {
	var groups, builders []groupSpan
	type routed struct {
		at       int
		receiver declared
	}
	var routes []routed
	mounts := map[declared]mounted{}
	serves := slices.ContainsFunc(sites, func(s jsts.Site) bool {
		return e.origin(e.m, s.Chain, s.Seg, 0).obj != ""
	})
	for _, s := range sites {
		if s.Decorator {
			continue
		}
		c, seg := s.Chain, s.Chain.Segs[s.Seg]
		o := e.origin(e.m, c, s.Seg, 0)
		name := func() jsts.Arg {
			if len(seg.Args) > 0 {
				return seg.Args[0]
			}
			return jsts.Arg{}
		}
		switch {
		case o.obj == objGroup && seg.Name == "make":
			g := groupSpan{from: seg.Line, to: c.Segs[len(c.Segs)-1].End, name: name().Text}
			for _, x := range c.Segs[s.Seg+1:] {
				if x.Name == "prefix" && len(x.Args) == 1 {
					g.prefix = append(g.prefix, e.part(e.m, x.Args[0]))
				}
			}
			groups = append(groups, g)
		case o.obj == objBuilder && seg.Name == "group" && len(seg.Args) > 1:
			g := groupSpan{from: seg.Line, to: seg.End, name: seg.Args[1].Text}
			if len(seg.Args) > 2 {
				g.receiver = seg.Args[2].First
			}
			builders = append(builders, g)
		}
	}
	for _, s := range sites {
		if s.Decorator {
			continue
		}
		c, seg := s.Chain, s.Chain.Segs[s.Seg]
		o := e.origin(e.m, c, s.Seg, 0)
		args := seg.Args
		at := func(i int) jsts.Arg {
			if i >= 0 && i < len(args) {
				return args[i]
			}
			return jsts.Arg{Ref: -1}
		}
		last := at(len(args) - 1)
		verb := strings.ToUpper(seg.Name)
		if verb == "DEL" {
			verb = "DELETE"
		}
		f := entryFact{Line: seg.Line}
		web := o.obj == objExpress || o.obj == objFastify || o.obj == objHono
		route := func(method string, path jsts.Arg, handler jsts.Arg) {
			for _, p := range values(path) {
				f.Kind, f.Verb, f.Parts = EntryHTTP, method, append(slices.Clip(o.prefix), e.part(e.m, p))
				routes = append(routes, routed{len(e.rec.Entries), declared{c.Name, c.Scope}})
				e.add(e.handled(f, handler, s.Def))
			}
		}
		switch {
		case web && slices.Contains(routeVerbs, seg.Name):
			chained := o.obj == objExpress && slices.ContainsFunc(c.Segs[o.rest:s.Seg], func(x jsts.Seg) bool { return x.Name == "route" })
			if chained && len(args) > 0 {
				route(verb, jsts.Arg{Kind: jsts.ArgString}, last)
				continue
			}
			path := at(0)
			if len(args) < 2 || path.Kind == jsts.ArgString && !strings.HasPrefix(path.Text, "/") && path.Text != "*" || path.Kind == jsts.ArgFunc {
				continue
			}
			if v, ok := property(last, "handler"); ok {
				last = v
			}
			route(verb, path, last)
		case o.obj == objHono && seg.Name == "on" && len(args) > 2:
			for _, m := range values(at(0)) {
				route(strings.ToUpper(m.Text), at(1), last)
			}
		case o.obj == objFastify && seg.Name == "route" && at(0).Kind == jsts.ArgObject:
			method, _ := property(at(0), "method")
			path, ok := property(at(0), "url")
			if !ok {
				path, _ = property(at(0), "path")
			}
			handler, _ := property(at(0), "handler")
			for _, m := range values(method) {
				route(strings.ToUpper(m.Text), path, handler)
			}
		case web && (seg.Name == "use" && o.obj == objExpress || seg.Name == "route" && o.obj == objHono) && len(args) > 1:
			if prefix, ok := e.mount(at(0), last); ok {
				mounts[declared{last.Text, last.Scope}] = mounted{prefix, declared{c.Name, c.Scope}}
			}
		case o.obj == objVSCode && len(args) > 1:
			f.Kind, f.Parts = EntryCommand, []entryPart{e.part(e.m, at(0))}
			e.add(e.handled(f, at(1), s.Def))
		case o.obj == objBullMQ && seg.Name == "" && len(args) > 0:
			f.Kind, f.Parts = EntryQueue, []entryPart{e.part(e.m, at(0))}
			switch handler := at(1); {
			case len(args) < 2:
				f.Open = "no processor"
				e.add(f)
			default:
				e.add(e.handled(f, handler, s.Def))
			}
		case o.obj == objCommand && seg.Name == "command" && len(args) > 0:
			f.Kind, f.Open = EntryCommand, "no action in the chain"
			f.Parts = append(slices.Clip(o.prefix), firstWord(e.part(e.m, at(0))))
			for _, x := range c.Segs[s.Seg+1:] {
				if x.Name == "command" {
					break
				}
				if x.Name == "action" && len(x.Args) > 0 {
					f.Open = ""
					f = e.handled(f, x.Args[0], s.Def)
					break
				}
			}
			e.add(f)
		case o.obj == objYargs && seg.Name == "command" && len(args) > 0:
			first, handler := at(0), jsts.Arg{Ref: -1, Text: "no handler in the call"}
			if len(args) > 3 {
				handler = at(3)
			} else if len(args) > 1 && last.Kind == jsts.ArgFunc {
				handler = last
			}
			if first.Kind == jsts.ArgObject {
				if h, ok := property(first, "handler"); ok {
					handler = h
				}
				first, _ = property(first, "command")
			}
			f.Kind, f.Parts = EntryCommand, []entryPart{firstWord(e.part(e.m, first))}
			e.add(e.handled(f, handler, s.Def))
		case o.obj == objCLI && seg.Name == "make" && len(args) > 0:
			if at(0).Param == 1 && e.m.isFunction(s.Def) {
				continue // a function that registers by name: its calls are the entries
			}
			f.Kind, f.Parts, f.Open = EntryCommand, []entryPart{e.part(e.m, at(0))}, "no handler found"
			if at(2).Kind == jsts.ArgFunc {
				f.Open = ""
				f = e.handled(f, at(2), s.Def)
			}
			e.add(f)
		case o.obj == objEndpoint:
			method, call := verb, args
			if seg.Name == "make" && len(args) == 1 && s.Seg+1 < len(c.Segs) {
				method, call = "{"+args[0].Text+"}", c.Segs[s.Seg+1].Args
				if args[0].Kind == jsts.ArgString {
					method = strings.ToUpper(args[0].Text)
				}
			} else if !slices.Contains(routeVerbs, seg.Name) {
				continue
			}
			if len(call) < 2 {
				continue
			}
			g, _ := around(groups, seg.Line)
			f.Kind, f.Verb, f.Group, f.Endpoint = EntryHTTP, method, g.name, call[0].Text
			f.Parts = append(slices.Clip(g.prefix), e.part(e.m, call[1]))
			e.add(f)
		case (seg.Name == "handle" || seg.Name == "handleRaw") && len(args) > 1 && at(0).Kind == jsts.ArgString:
			g, ok := around(builders, seg.Line)
			if !ok || !receives(c, g.receiver) {
				continue
			}
			f.Group, f.Endpoint = g.name, at(0).Text
			e.rec.Handles = append(e.rec.Handles, e.handled(f, at(1), s.Def))
		case o.obj == "" && serves && slices.Contains(routeVerbs, seg.Name) && len(args) > 1 &&
			at(0).Kind == jsts.ArgString && strings.HasPrefix(at(0).Text, "/") && (last.Kind == jsts.ArgFunc || last.Kind == jsts.ArgName):
			e.rec.Unproven++
		}
	}
	for _, r := range routes {
		// A router can be mounted on a router that is mounted itself.
		for at, depth := r.receiver, 0; depth < 8; depth++ {
			m, ok := mounts[at]
			if !ok {
				break
			}
			e.rec.Entries[r.at].Parts = append([]entryPart{m.prefix}, e.rec.Entries[r.at].Parts...)
			at = m.on
		}
	}
}

// declared is one declaration of a name: the name and the scope that has it.
type declared struct {
	name  string
	scope int
}

type mounted struct {
	prefix entryPart
	on     declared
}

// mount reads "use(path, router)": the prefix that a router of this file takes.
// What it cannot join it records as not joined.
func (e *entryReader) mount(path, router jsts.Arg) (entryPart, bool) {
	inProject := func(b jsts.Binding) bool {
		if b.Kind != jsts.Imported {
			return b.Kind == jsts.Defined
		}
		t, _ := e.p.resolve(e.m.rel, b.Spec)
		return t != nil
	}
	switch path.Kind {
	case jsts.ArgString, jsts.ArgTemplate, jsts.ArgName:
	case jsts.ArgArray:
		e.rec.Mounted = e.rec.Mounted || router.Kind == jsts.ArgName
		return entryPart{}, false
	default:
		return entryPart{}, false // middleware, no path
	}
	switch {
	case router.Kind == jsts.ArgCall && inProject(router.Bind):
		e.rec.Mounted = true
	case router.Kind != jsts.ArgName:
	case router.Bind.Kind == jsts.Imported:
		e.rec.Mounted = e.rec.Mounted || inProject(router.Bind)
	default:
		prefix := e.part(e.m, path)
		// A name that no constant of the project holds may be middleware.
		if path.Kind == jsts.ArgName && !e.holds(prefix) {
			e.rec.Mounted = true
			break
		}
		return prefix, true
	}
	return entryPart{}, false
}

// holds reports that the repository declares the constant that part names.
func (e *entryReader) holds(part entryPart) bool {
	src, ok := e.p.read(part.File)
	if !ok {
		return false
	}
	jsx, typed := scriptFlags(part.Lang)
	_, ok = jsts.Constants(src, jsx, typed)[part.Key]
	return ok
}

// receives reports that the chain c is on the parameter name, or on a variable
// made from a chain that is.
func receives(c *jsts.Chain, name string) bool {
	for depth := 0; c != nil && depth < 4; c, depth = c.Made, depth+1 {
		if name != "" && c.Name == name && !c.Module && c.Root.Kind != jsts.Imported {
			return true
		}
	}
	return false
}

// firstWord is the name of a command line such as "show <id>".
func firstWord(p entryPart) entryPart {
	for i, s := range p.Sub {
		if at := strings.IndexAny(s.Text, " \t\n"); at >= 0 && !(i == 0 && at == 0) {
			p.Sub = append(slices.Clip(p.Sub[:i]), text(s.Text[:at]))
			return p
		}
	}
	if fields := strings.Fields(p.Text); len(fields) > 0 {
		p.Text = fields[0]
	}
	return p
}

func (m *tsModule) isFunction(def int) bool {
	return def >= 0 && def < len(m.file.Defs) && m.file.Defs[def].Kind == "function" && m.file.Defs[def].Owner == ""
}

// wrappers are the functions of m that register by the name they are given:
// their first parameter is the name of a command or of a queue.
func (p *tsProject) wrappers(m *tsModule) map[int]string {
	if m.wraps != nil {
		return m.wraps
	}
	m.wraps = map[int]string{}
	// A file that fails here is reported where its entries are read.
	_ = recoverExtract(func() { p.findWrappers(m) })
	return m.wraps
}

func (p *tsProject) findWrappers(m *tsModule) {
	e := &entryReader{p: p, m: m}
	for _, s := range m.file.Sites {
		if s.Decorator || !m.isFunction(s.Def) {
			continue
		}
		seg := s.Chain.Segs[s.Seg]
		if len(seg.Args) == 0 || seg.Args[0].Param != 1 {
			continue
		}
		switch o := e.origin(m, s.Chain, s.Seg, 0); {
		case o.obj == objCLI && seg.Name == "make", o.obj == objVSCode:
			m.wraps[s.Def] = EntryCommand
		case o.obj == objBullMQ && seg.Name == "":
			m.wraps[s.Def] = EntryQueue
		}
	}
}

// entries is the record of m, unread being the frameworks of its imports that
// are not read. A fault in reading it costs the entries of this file, never the
// index run.
func (p *tsProject) entries(m *tsModule, unread []string) string {
	e := &entryReader{p: p, m: m, rec: entryRecord{Unread: unread, Failed: m.file.SitesLost}}
	if err := recoverExtract(func() { readFileEntries(e) }); err != nil {
		log.Printf("index: %s: entry points not read: %v", m.rel, err)
		return entryRecord{Unread: unread, Failed: true}.encode()
	}
	return e.rec.encode()
}

// readFileEntries fills the record of one file; a test replaces it.
var readFileEntries = (*entryReader).read

func (e *entryReader) read() {
	p, m := e.p, e.m
	if len(m.file.Sites) > 0 {
		e.nest(m.file.Sites)
		e.calls(m.file.Sites)
	}
	for _, l := range m.file.Literals {
		if l.Ref >= len(m.file.Refs) || !m.file.Refs[l.Ref].Call {
			continue
		}
		v, _ := p.ref(m, m.file.Refs[l.Ref])
		if !v.isDef() {
			continue
		}
		if kind, ok := p.wrappers(v.mod)[v.def]; ok {
			e.add(entryFact{Kind: kind, Line: l.Line, Parts: []entryPart{text(l.Text)}, Open: "no handler found"})
		}
	}
}
