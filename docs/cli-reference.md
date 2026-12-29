# CLI reference

`leankg` is the server, indexer and query client. `leankg-embed` is the
embedding pipeline. Full usage text is available from `leankg help` or
`leankg <command> --help`.

## Core workflow

```bash
leankg index .                          # index only -> ~/.leankg/leankg.db
leankg index . --embed                  # index + incremental embed
leankg index <dir> --hook               # session-start mode with a time budget
leankg writer --project <dir>           # index once, then re-index on each new commit
leankg query "parseConfig"              # the search ladder, JSON list of elements, 10 (--limit)
leankg query "parseConfig" --compress   # path:line name | source line; top 3: "  :line | body line" for query words the row lacks; first hit, a function or method: "  calls:" (resolved calls, not every one). Both are printed only while the file on disk holds the lines of that element as indexed, at the same numbers (of a body over 8000 bytes, the indexed part and the calls in it); an import has no body line
leankg query Engine.IndexDir --action callers --compress   # or callees, impact
leankg impact src/main.go --depth 3     # blast radius of a file or element
leankg status                           # health, inventory, freshness, embed state, uncommitted changes
leankg doctor                           # store path, element and file counts, watermark
leankg doctor --deep                    # extended checks
```

`leankg index --rebuild <dir>` forgets the code facts and extracts every file
again. Documents, memory, notes, git history, conversations and requirements in
the same store stay. A rebuild that stops or fails leaves the index marked
incomplete, and code questions are refused until a run finishes.
`leankg index --all` runs every registered project that has an index, one after
the other; it combines with `--rebuild`.
`leankg index --repos <folder>` indexes every repository below the folder, each as
its own project, one after the other, and ends with `3 new, 1 updated`; the exit
code is 1 when any failed. A repository has a `.git` folder and is not searched
inside; hidden and skipped folders and symbolic links are left out; the search
goes 5 levels down, to 200 repositories, for about 5 seconds.

**Asking from the parent folder.** In a folder that is no indexed project itself
and has indexed projects below it, `query` (CLI, and the MCP tool in its compact
form) answers from those projects and no others:

- one `== <path>` block per repository with a result, its row paths written from
  the parent folder; the others share one `-- no result in:` line;
- `-- not indexed:` (with the command that indexes them), `-- not read:` and
  `-- not asked:` (beyond `LEANKG_PORTFOLIO_MAX_REPOS`) name the rest;
- the last line is the state of the whole answer: `complete` only when every
  repository below answered complete or is freshly indexed and does not hold
  the name. A search claims no state there, only the freshness of the index.
  The size budget is shared between the blocks, each with a result shows at
  least one row, and the `token_budget` a cut line names holds the whole answer.

The CLI prints this compact form there with or without `--compress`, and
`--kind impact` answers as `--action impact`; `format=json` (and a REST request
that names no format) is refused there with a message that names what to send,
because it answers one project only; the web search and its "who calls" question say to serve one repository instead. `serve` and `index --hook` started there do not index the folder
(with `--memory` the memory root is then the global one). With
`LEANKG_STORE_LAYOUT=project`, `serve` still keeps the folder's own store in its
`.leankg`, which holds no index: it is the store `auth ... --project <folder>`
writes, so tokens and accounts close the gate at once and are kept. A caller whose
token is limited to some projects needs a grant for the parent folder, is told
only of the repositories it may read, and is never told `complete`. `status`
there lists the repositories below with their state. Relations between
repositories are not followed.

## Relation queries

| Question | Command (`query -h` prints it) |
| --- | --- |
| find by words | `leankg query "words" --compress` |
| who calls X | `leankg query X --action callers --compress` |
| their callers | `leankg query X --action callers --depth 2 --compress` |
| who implements X | `leankg query X --action implementers --compress` |
| what X calls | `leankg query X --action callees --compress` |
| what breaks if X or a file changes | `leankg query X --action impact --compress` |
| how A reaches B | `leankg query A --action path --to B --compress` |

A shown line needs no reopening, `complete` no check.

A search lists a TypeScript or JavaScript type, alias, enum or built constant
after the other matches, unless its name is the query.

`leankg query <symbol> --action callers|callees|implementers|impact --compress` (or
`leankg query "callers <symbol>"`) reads the store directly and prints one line
per result, then one state line. Do not open a file for a line it shows. A
callers line is a call site. A callees line is where the callee is declared,
and `@60,72` after it are the lines of the asked symbol that call it (JSON
`sites`). Callers and callees list 50 lines,
impact 200; `--limit` changes that. A row of a Go file that not every build
takes says its constraint, from its `//go:build` line and its `_GOOS`/`_GOARCH`
name: `[windows]`, `[!linux]`; `[ignore]` for a file whose name starts with `_`.
An old `// +build` line alone counts for nothing, as in Go. `path` rows,
search rows, `possible` lines and JSON answers carry no mark.

```
internal/x/a.go:12,30 Engine.run calls d1 | n, err := m.Put(v)
  :30 | return m.Put(w)
-- callers of internal/x/c.go::Mem.Put: 1, complete; index fresh
```

- `<symbol>`: a bare name works, as do `Type.Method`, `pkg.Name` and a qualified
  name. Two or three matches are all answered; more are listed.
- `--depth N` (up to 5): transitive callers, level `dN`. `impact` is transitive
  (default 2) and also takes a file. `--scope prod` leaves tests out.
- `implementers` (alias `implements`) lists what implements a Go interface or
  one of its methods: the `implements` rows of `callers` on their own. `impact`
  of an interface says how many it does not list. A Go type implements when its
  method set holds every method, embedded interfaces and struct embedding
  included, with the same parameter and result types; a pointer and a value
  receiver both count. Aliases and definitions from an interface are followed,
  and `any` is said to be implemented by every type. `?name` marks a type the
  index cannot tell (a type parameter, a name it cannot resolve, an embedded
  interface it does not hold), and then the answer is `not verified`, as it is
  in any language but Go, TypeScript and JavaScript (below). It is also `not verified` when a type that is not
  listed could implement through a type that is not indexed, embedded directly
  or through other types: the reason names each as `dir::Name (path.Type)`.
  Such a type cannot give a method whose signature names a type of the indexed
  code, an unexported one, or one that a type's own declaration already hides,
  and the method names of the common standard library types (`sync.Mutex`,
  `context.Context`, `bytes.Buffer`, ...) are known. A method declared in a
  test file counts only for a type of a test file.
- TypeScript symbols: interfaces, type aliases, enums, and the module
  constants that a call, `new`, a tagged template or an object builds (when
  exported or used by another definition). A use of a type in an annotation,
  type argument, `satisfies`, `as`, `keyof` or `typeof` is `references`; a
  class or interface has `implements` and `inherits_from`; the code inside the
  call that builds a constant is the constant's. `implementers` of a type or
  class lists the classes that say they implement it, through other interfaces
  or base classes too. It is `complete` when every indexed file that names the
  type was checked for such a class, and the end line then says what was walked:
  direct and indirect subclasses, implementers and sub-interfaces. The end line
  says "in indexed files": folders such as `vendor` and `build` are not indexed.
  A type clause that takes the type only as a type argument of a utility type
  of the language (`Readonly`, `Partial`, `Pick`) or of a project alias is
  `possible`; other generics are not read as passing its members on. TypeScript
  is structural: a class or object
  that only matches the type is not found. An `export const` whose
  value is written as an array, one string, template, number or
  boolean, with or without `as` or `satisfies`, is a literal constant: an answer
  with one as its subject, its target or a step of its path is `not verified`,
  as reads by a computed key, by destructuring or of its whole module are not
  all listed. An answer about another symbol that only lists one as a row is not
  affected. A value that a call, `new` or an object builds (`new Map()`,
  `Object.freeze(...)`, `{ a: helper }`) is a symbol, not a literal constant. Not symbols: locals,
  other plain values (`<const>[1]`, `([1])`, `1 + 2`, `null`), `declare` blocks,
  default exports without a name.
  A type name that a file neither declares nor imports counts only for a type
  declared in a file with no `import` or `export` (ambient). A member of a
  namespace written with its name (`NS.T`) is `possible`. Only the first 5,000
  types and constants of one file are symbols: an answer they can change names
  the file and is `not verified`.
- `impact` follows a mention in a type (an annotation, `typeof`, `implements`)
  as long as it has come from the asked symbol by mentions, inheritance and
  `typeof` alone. After a function or method that mentions a type it goes on by
  its callers only, and after a step from a method up to its class it does not
  go on to everyone who names that class as a type; `callers` of the class lists
  them.
- `path A --to B` follows calls from A to B, one line per call:
  `file:line caller -> callee | source`, then
  `-- path of A to B: N hops, ...`. It searches from both ends to depth 32
  (`--depth` lowers it) and stops at 5,000 symbols. Without a path it says how
  far each end got, and prints the reverse path when B reaches A (`only the
  reverse exists` when the whole graph was walked). A name of several symbols is
  searched from, or to, all of them. A path is `index fresh` only when `git
  status` finds no indexable file with uncommitted changes.
- `impact` rows are short: a row that starts with `:12` is in the file of the
  row before it, no relation means `calls` and no `dN` means depth 1.
  `internal/x/a.go:12 Engine.run` then `:40 Engine.stop references d2`. Search,
  callers and callees rows are whole.
- `?iface`, `?name`: the call may reach something else. `implements` rows are
  implementers the index cannot tell; `calls-impl` calls one directly.
- Possible sites are listed after the certain rows, in the lines of `--limit`
  that those leave (at least 10) and in the token budget. When all of them fit,
  all are listed, production files first, then near ones first. When they do
  not, a compact answer lists only the near ones, at most 30, and one line says
  how many far ones share only the name, in how many files, and which call
  lists them all. Near is the asked symbol's directory, then the directories
  that import it; only Go imports are indexed, so for every other language near
  is the directory alone and the line says how many more are in other files.
  JSON `possible_callers` lists the first that fit, near ones first.
  A compact row is `path:line name possible | source`, where `name` is the
  function or method the line is in (`outer > inner`); a line in none has no
  name. A site of the file above starts with `:line`. JSON sites and the
  per-file rows of `impact` carry no name.
- A name that no symbol spells is answered for the one that differs in case:
  the first line says `no symbol is spelled X: answered for ...`, and the answer
  is `not verified`. When the project declares exactly that name and no symbol
  holds it (a plain constant, what a `declare` block declares), it is not answered for
  another: `-- not found: X; X is declared at path:line and is not an indexed
  symbol, so the index holds no relations of it; did you mean ...?`.
- State line: `complete` (nothing cut, no open use), `cut ...`, `possible=N`
  (`possible>=N` is a lower bound; check each `path:line possible` line) or
  `not verified`, then `index fresh`, `behind`, `dirty` or `unchecked, <why>`
  (`git status` failed or took over 1 s, so uncommitted files are unknown). It
  never says `complete` when something was cut, possible, out of date or
  unchecked. A search says
  nothing when it is whole and fresh. Go, TypeScript and JavaScript are
  checked for unresolved call sites; other code says `not verified`.
- An index built by another LeanKG version (another or no extractor version)
  answers `not verified; index built by another LeanKG version, run: leankg
  index .` until an index run has read every file again; `status` and the
  dashboard show it as not fresh, with the reason in `index_outdated`. The start
  of `serve` rebuilds it, and `leankg doctor` warns of it.
- A search of several words leaves weak matches out and says
  `-- N weaker hits left out`. No option returns them (`--limit` does not); a
  one-word search keeps every match.
- A search of 8 words or more with no limit set is read by meaning: it lists up
  to 30 rows and keeps the weak matches.
- A symbol that calls itself is in no list and no total; the state line says
  `also calls itself at line N` (Go, TypeScript, JavaScript; JSON
  `self_calls`).
- An unknown name is an answer, not an error: `-- not found: X; did you mean
  a, b, c?`, exit 0 (JSON `did_you_mean`). A file with no symbol says
  `is indexed and holds no symbol`; a member or a TypeScript type the index has
  no element for says where the type is declared, in the language of the file
  or package asked; declarations in several languages are not named.
- Go: no type checker. A method call resolves through the receiver's declared
  type or the value it is set from: parameters, locals, struct fields
  (embedded ones by name too) and package variables, also `pkg.Var`. An
  interface type gives a dispatch (`?iface`). Listed as possible: a receiver of
  an anonymous struct type, the result of a function literal or of a function
  kept in a field, a `(*T)(x)` conversion, a variable that two builds declare
  with different types, and a type from outside the indexed files (`vendor` is
  not indexed).
- TypeScript and JavaScript: no Node or type checker. Uses resolve through
  scopes, imports (relative, tsconfig `paths`, workspace packages, re-exports,
  CommonJS), `this`, objects of functions and receivers whose class is written.
  An exported `const x = new C()` (or `export default new C()`) is a `C`
  wherever it is imported, also when annotated `C`. A `let`, a CommonJS property,
  a constant annotated with another type and one set to anything but
  `new C()` are not: their calls stay `possible`. A static method is never one
  of an instance call.
  Inside a file too, `x: C = new D()` leaves the calls on `x` `possible`, as
  does a `var` declared again with a value of another class, or a `var` or
  `let` assigned one as `x = new D()` or `x ??= new D()`. Other assignments
  (`x = (new D())`, `x = make()`, `({x} = o)`) are not followed: the calls stay
  on `C`. A `var` leaves only braces that are known to be statement blocks, and
  a block `var` that declares a parameter again leaves the later calls
  `possible`.
  A member of an instance that is written (`x.m =`, `x[k] =`, `delete x.m`,
  `Object.assign(x, …)`, `Object.defineProperty`, `Reflect.set`) in the file
  that declares it makes it no instance for other files; the calls of that
  member in the writing file are `possible`. `call`, `apply` and `bind` write
  nothing. Another file that writes `x.m` leaves the answer about `m` not
  `complete`; one that writes through `x[k]`, `Object.assign`,
  `defineProperty` or a function that `x` is handed to is not seen.
  `this.m()` is the static `m` in a static member and the instance one in
  another. Where the member is not named by an identifier, or the class has no
  name, and the class chain has both, it is `possible`.
  A function written in an object that a function returns, or that an `effect`
  service tag is given, is an element (`file.ts::makePush.register`,
  `file.ts::Service.get`). It resolves through a variable, field or
  destructured name set from the function (`makePush()`, `await`, `yield*`,
  `Effect.gen`) or from the tag (`yield* Tag`, `(yield* Tag).m()`,
  `Tag.use((x) => x.m())`); a shorthand or alias member resolves to what it
  names. The tag must be of `effect` by its import, and every place that gives
  it an object, outside tests and mocks, must name the same definition: a
  `Layer` constructor, `Tag.of`, `Effect.Service` options, `provideService`,
  `Context.make` or `Context.add`. A `Layer.mock` replaces only the members it
  names. Left as possible: several different or unreadable providers, a member
  a later spread may replace, returns that do not all name it or are more than
  one value (`x ?? y`), a nested object, and a name or a member that is written
  again (the other members of its object stay). A tag handed to another `Layer`
  constructor counts as an unreadable provider, and so does a tag handed to a
  function of your own beside what could implement it: an object literal, a
  function, a `new` value or a name the file sets to one of these, unless that
  function is written in the same file and only `yield*`s the tag. Not seen:
  an implementation given to such a function that is imported, built by a call
  or a member of an object; such a function called in a file that spells none
  of the providers above or imports nothing from `effect`; `Layer['succeed']`;
  a tag passed inside an object (`{ service: Tag }`); and a member written
  from another file. Nor is a change to a returned object by a call that it is
  handed to (`patch(api)`) or through another name of `this`; the call of the
  first function then stays certain. A function put there by `api[key] =` or
  `Object.defineProperties` is not listed as called.
  A member of any other receiver is listed as possible, as is a call on a class
  that the target's class extends or implements. A property a function is stored
  under (`{ save }`, `{ user: getUser }`, `Card.Header = CardHeader`) is another
  name of it, so common names list many possible sites. A bare import that no
  `package.json` above it declares is not taken as external. A call of a
  variable of a module that no symbol holds (`const load = wrap(function* () {})`,
  a destructured name, a default export without a name) is listed as possible
  when its value names anything of the project or calls a parameter of a
  function written there, or when it is a `let` or `var` that is assigned
  again; a value made of packages and globals alone
  (`debug('app')`, `promisify(execFile)`) stays outside. Not listed: a member of
  such a value (`api.save()`, `this.save()` for a class field) unless the
  project has a function of that name, and `.call` or `.apply` on it. A name in
  many files is not looked for in all of them (see below). Not seen:
  computed names, a class that matches another by shape alone. An
  answer is not "complete" when a file holding the name is not indexed (`.mjs`,
  `.cjs`, `.vue`, `.svelte`, `.astro`, `.mdx`, HTML with scripts or bindings)
  or not fully parsed (broken syntax, an unknown wrapper around a default
  export, a file past the parser's bounds, such as 5,000 definitions).

#### Common names in TypeScript and JavaScript

The unresolved sites are found by reading the files that spell the name. When
more than 100 may hold it, a question reads 100 of them: those in the asked
symbol's directory, then those that use the symbol or anything else of its file
(as the index resolves it, re-exports included), then those sharing the most
directories with it. The choice depends on the index and the files only, never
on time or load. A name found further on the way (a function stored under a
property) gets 100 more, twice at most. The rest is counted by the word filter,
without parsing:

```
-- callers of lib/pot.ts::Pot.pour: 1, possible=2 near, pour also in up to 340 other files, not read (--mode full reads them); index fresh
```

Such an answer is never `complete`, and its `possible` counts only the files
read. With no row and no possible site, up to 5 unread files are named, the
likeliest first (`not read, nearest first: ...`). `--mode full` (MCP
`args.mode` `"full"`) reads every file: on a large project that takes tens of
seconds. JSON answers say the same in `not_searched`. Certain rows come from the
index and do not depend on this.

`leankg index --hook` exits 0 without indexing when HEAD has more than
`LEANKG_HOOK_MAX_FILES` (default 10000) indexable files, or when another index
of the store is running. It runs under a time budget (`--hook-budget`, else
`LEANKG_HOOK_BUDGET`, default 10s) and resumes on the next run.

### Turning embedding on

Embeddings are off by default. `index`, `refresh`, `serve` and the
`LEANKG_SETUP=1` pipeline embed only with `LEANKG_EMBED_PROVIDER` or
`LEANKG_EMBED_BASE_URL` set, or when asked by flag (`index --embed`,
`refresh --embed`, `setup --embed`, `serve --embed-provider`). See
[Embeddings](embedding.md#when-leankg-embeds).

### Turning embedding off

`{"embed": false}` in `<project>/.leankg/config.json` or
`$LEANKG_HOME/config.json` stops every automatic embed: `index` (also
`--hook`), `refresh`, the `serve` setup pipeline and auto-config. Nothing is
spawned or contacted, and one `embed skipped: turned off by <file>` line names
the file. Precedence: `--no-embed`, then `--embed` (`index`, `refresh`, `setup`),
then the project file, then the home file, then the opt-in above. `leankg-embed run|full` always embeds.

The key covers queries too: `serve` (also with `--embed-provider` or
`LEANKG_EMBED_PROVIDER`) and the one-shot query verbs then start, contact and
wait for no provider. Semantic search degrades with its reason and memory
recall answers from the text index; `serve` logs `embed provider not used:
turned off by <file>`. A routed project whose own file says `false` gets no
provider either.

With a provider on, a served memory recall waits at most 500 ms for it, then
answers from the text index; the provider call finishes in the background, and
no other starts while one is late.

`index` reads and writes the setup config of the directory whose store it writes
(`--project`, else the path argument, else the current directory), never another one.

Earlier releases wrote `"embed": false` next to `"setup"` without being asked,
so that pair is ignored unless the file also has `"config_version": 2`, which
LeanKG adds to every file it writes (the next `index` removes the unasked key
from the project file and says so).
Every process that would embed because of this (`index`, `refresh`, `serve`, `setup`)
says so once on stderr.

With embedding on, an `index` or `refresh` with nothing to embed does not spawn
the sidecar. It still does when the configured model, dimensions, sidecar
command line or a model file it names changed since the last embed.

## Entry points

`leankg query [filter] --action entrypoints [--kind k] [--scope all] [--limit N] --compress` (MCP: `query {action: "entrypoints", query, limit, args: {kind, scope}}`). One line an entry, `kind label file:line handler`, 50 by default; without `--compress` the CLI prints JSON.

- An entry point is a registration that tells a framework to call code of the repository, in TypeScript or JavaScript. Fields: kind (`http`, `schedule`, `message`, `event`, `websocket`, `queue`, `command`), label (`GET /v2/x/:id`, topic, queue, cron expression, command), file and line of the registration, handler (qualified name, `inline`, or `unresolved: why`).
- A framework is proven through imports, never by a name alone. Read:
  - NestJS decorators (controller and method paths joined, a version written in a decorator, `Cron`, `Interval`, `Timeout`, events, messages, `SubscribeMessage`, `Processor`) and `handleConnection`, `handleDisconnect`, `afterInit` of a `@WebSocketGateway`.
  - Routes by call in Express, Hono and Fastify (and `.route`, `.on`, mounts of routers of the same file, also mounts of mounts).
  - BullMQ `new Worker`; commander, yargs and `vscode.commands.registerCommand`; Effect `HttpApiEndpoint` with the `.handle` of the value that `HttpApiBuilder.group` passes to its callback, `Command.make`, `Effect.repeat` and `Effect.schedule` with a `Schedule` call that does not end (no `until`, `while`, `times`, `recurs`, `upTo` and their like).
  - A function or method that registers under a name it is given (a parameter, a member of one, or a field or parameter of a constructor): its calls, `new` calls and `super(CONSTANT, …)` calls of subclasses are the entries. It stays one `{name}` row only when none is proven.
  - Commands as nested objects of `() => import(…)` passed to a function of a module that imports a command line library: the key path is the command; a declaration without a handler that the map covers is its repeat and is left out, as is a declaration that only groups others.
  - MCP SDK servers (`setRequestHandler`, `tool`, `registerTool`, `prompt`, `resource`); `on` and `once` of `ws` and `socket.io` objects and of the client a `connection` hands over; `on`, `once`, `addListener`, `subscribe`, `listen` of an object made or typed as an `events`, `eventemitter2`, `eventemitter3` or `mitt` emitter.
  - `setInterval` at the top of a file that calls no `clearInterval`.
- A listener on an emitter or a client socket made inside a function is left out (a server that a function starts stays), and so is all of a minified file.
- A commander entry whose action is on another line than its command shows both (`file:line … at :line`). A command that only groups subcommands is left out.
- A `const` in a label is read when asked, from the file that declares it; a `let`, a `var` and a value built by a call or an operator are not constants. A value that the repository does not hold stays as written, `{Name}` or `${expr}` in a template, and the line ends with `(unresolved)`.
- Not found: mount prefixes across files, global prefixes and default versions set at start-up; a function that only passes its own parameter on to a registering function stays one row; an emitter that is a project class or comes from another module; `net` and `http` raw servers, `process.on`; route tables built in a loop; file-based routes; lifecycle hooks other than the gateway ones.
- The list is `complete for known forms` at most. It is `not verified` when nothing is indexed, the repository imports a framework that is not read, has a route-like call on an unproven receiver, a mount prefix that is not joined, a script file not read whole, code in another language, or a form that is seen and not read, named as `seen, not read: net/http servers, process.on, project event buses`. An interval not proven to last is counted apart (`N timers not judged`). Test files, and handlers that only tests give, are left out unless `scope` is `all`.
- The store holds one row, a line for each file that registers something; no migration. PostgreSQL uses the same key-value rows and was not run.

## Query actions

An empty action tries L1 exact identifier, L2 keyword, then L3 semantic.

For behaviour the calling agent's model is the semantic part, so do not send the
question. Send, in English and in one search:

- 4 to 8 likely identifiers (`retryPolicy maxAttempts`),
- 6 to 10 other words (`backoff jitter attempt delay`),
- the doc line and signature you expect
  (`Waits longer after each failed attempt. func retryDelay(attempt int) time.Duration`).

Choose from the one-line rows by meaning. If nothing fits, search again with
names in the style of the rows; if that misses too, use `rg`.

| Question | Call |
| --- | --- |
| Any identifier (default) | `query "parseConfig"` |
| Who calls X? | `query --action callers --to <qualified-name>` |
| Who does X call? | `query --action callees --to <qualified-name>` |
| Blast radius of a change | `leankg impact <file>` or `query --action impact --to <qualified-name>` |
| How does A reach B? | `query --action path --to <qualified-name>` |
| Element details | `query --action explain --to <qualified-name>` |
| Pattern search | `query --action pattern --pattern "func $_(...)"` |
| Read a file (compressed) | `query --action read --path src/main.go` |
| Session-start memory | `query` with `action=memory`, `args.command=session_recall` |
| Session-end retain | `import` with `action=memory`, `args.command=session_retain` |
| Health and freshness | `status` |

All actions: `leankg help`, [MCP tool contract](mcp-tool-contract.md).

A file read or import refuses files that may hold secrets (`.env`, keys,
credentials, `.git/`); see [deployment](deployment.md#security-and-access-control).
On a server of several projects, or one others can reach, `lsp` is refused and `pattern` answers with
keyword search.

`session_retain` is idempotent: `args.retained_through_user_turn` counts the
user turns the batch covers, and a retain at or below the stored cursor writes
nothing (`written: 0` and a `warning`).

## Server

```bash
leankg serve --stdio                    # MCP over stdio (what harnesses spawn)
leankg serve --http 127.0.0.1:9699      # MCP over streamable HTTP (/mcp, /health)
leankg serve --rest 127.0.0.1:8080      # REST API (/health, /api/v1/*)
leankg serve --rpc 127.0.0.1:9090       # ConnectRPC (gRPC + gRPC-Web + JSON)
leankg serve --ui 127.0.0.1:8081        # embedded dashboard
leankg serve --read-only                # reader role: store opened read-only
leankg serve --memory                   # enable the agent memory layer
leankg serve --embed-provider local     # embedding provider for query vectors
```

With `LEANKG_WEBHOOK_SECRET` set, the REST listener also serves
`POST /api/v1/webhook/git?project=<name>`, which fast-forwards that project's
checkout and reindexes it. See
[Updating a hub from git](deployment.md#updating-a-hub-from-git-webhook).

With neither `--stdio` nor an address, the default is
`--http 127.0.0.1:9699`. `--project` defaults to the working directory.

### One index run per store

At most one process indexes a project's store at a time, held by
`<project>/.leankg/index.lock`. Different projects index in parallel, also in
the shared store. The lock covers the graph only: the embed stage of `index`,
`refresh` and `setup` runs after it is released and takes `embed.lock` instead,
so a long embed does not hold off another index.

The opt-in post-index summarize pass (`LEANKG_SUMMARIZE_AFTER_INDEX`) calls the LLM
after the lock is released, and takes it again only to write its nodes.

| Writer | When the lock is held |
| --- | --- |
| `leankg index`, `refresh`, `setup`, the `LEANKG_SETUP=1` pipeline, `writer`, the watcher | waits |
| `leankg index --hook` | skips, exit 0 |
| `serve` start-up auto-index, REST auto-config index | skips with one log line; the server answers from the store at once and sees the holder's writes as they land |
| MCP `import` (`repo`, `dir`), a received `push` and its removal step (HTTP 503), `leankg gc`, `leankg vacuum` (the sweeping pass, not `--full` or `--page-size`) | waits up to 2 minutes, then returns an error |
| hourly maintenance (HEAD reconcile and orphan sweep) | skips that store until the next pass |

Start-up auto-index checks freshness again after it takes the lock. A store that
mirrors the current HEAD is fresh. A store that was written after the newest
commit but does not record that commit is indexed again. A run that changes the
graph marks the store until it finishes: an interrupted, budget-paused or failed
run makes `status` say `possibly_stale` and the next auto-index resume it. A store
written before this mark existed reads as finished.
Under `--stdio` the index summary goes to stderr; stdout carries MCP frames only.

A first start on a project that has a `.leankg` directory and no index builds it.
Start-up auto-index is switched off by `mcp.auto_index_on_start: false` in
`leankg.yaml`, by `mcp.require_git_for_auto_index` for a project without git
(true by default; the `.leankg/leankg.yaml` that `setup` writes sets it to
false), by `LEANKG_SKIP_FRESHNESS_CHECK=1` and by `--read-only`. The stored
auto/manual setup choice does not switch it off. It builds the graph only and
embeds nothing. `index`, `refresh`, `setup` and the `LEANKG_SETUP=1` pipeline
embed only when asked (see [Turning embedding on](#turning-embedding-on)); with
the local provider that may start a model server and download a model.

At startup `serve` loads the deny-list `<central root>/scrub.txt` (see
[Memory](#memory)) once and applies it to every memory write it accepts. A
missing file is a no-op. `serve --hosted` loads no deny-list at all.
Restart `serve` after editing the file.

Fail-open: a `scrub.txt` with an invalid line, or one that cannot be read, does
not stop the server. It logs one line that names the file and the reason, then
starts with no deny-list, so writes are not masked until the file is fixed and
`serve` is restarted.

### Projects in the dashboard

`leankg dashboard` lists the projects that have an index. Add project opens a
folder chooser; the Projects panel (Measurements, Index) updates, rebuilds, or
updates all of them, one at a time, and Stop ends a run between directories.
Figures cover all recorded look-ups until a project is chosen. The actions are
offered only to a browser on the same machine, not with `--allow-remote` and not
by `serve --ui`.

The project choice also offers a folder that holds two or more listed
repositories, above them and with their number, as in `opensources (4)`. It is
read from the list, and is never the home folder or the root. A folder is offered
when two or more repositories below it are in no offered folder deeper down, so
one offered folder may lie inside another: each repository is listed once, under
the deepest, and the outer entry counts all it holds. With a folder chosen, the usage figures and lists cover its
repositories and name the repository of each row, the Overview shows each index
with one Update all for these repositories, search asks every one of them, and
the code map asks which repository. A repository that is not listed is neither
counted nor named. A memory event counts when its working directory lies in one
of them.

## Push and pull

```bash
leankg push --remote URL --token TOKEN [--env local] [--project DIR] [--name NAME] [--allow-empty]
leankg pull --remote URL --token TOKEN [--env production] [--project DIR]
```

Both exit 0 on success, 1 when the remote cannot be reached or refuses the
request (the reason goes to stderr), and 2 when `--remote` or `--token` is
missing.

`push` refuses (exit 1) a store with no indexed elements, or one whose last
index did not finish: the remote would read the gap as deletions. Run
`leankg index` again, or pass `--allow-empty` to remove every row of this source
on purpose.

**Source name.** The remote files a push's rows under a name: `--name`, else
`federation.name` in `leankg.yaml`, else the directory name. The first write
binds the name to the repository it came from (a hash of the `origin` URL's host
and path plus the directory inside the checkout; the URL itself is not sent). A
push of another repository under that name is refused (exit 1) before anything
is written; give it its own name. A repository reached through another host name
or path, or moved, counts as another one. A client from before identities, and a
directory with no `origin`, send none and are not checked against it.

**Ownership.** The first write also binds the name to the account that sent it,
or to the token when it has no account (`LEANKG_TOKEN_*` tokens are one owner
per role). Another Contributor gets 403; an Admin may write any source. After
rotating a token that has no account, push with an admin token or under another
name. A source pushed before this release is bound by its next write. The server
also refuses (400) a `push_id` it cannot have issued: another format, or more
than five minutes ahead of its clock.

**Collisions.** Qualified names carry no source, so two repositories can both
have `main.go::main`. A push writes only rows the server does not hold, or holds
from this source. Rows from the server's own index or from another source are
left unchanged, together with the edges of a skipped element, and the output
counts them as not written.

`pull` downloads first, then writes under the index lock
([one index run per store](#one-index-run-per-store)); it gives up (exit 1)
after two minutes of another run.

`push` sends only the files the remote does not already hold, in requests under
1 MiB, and then removes on the remote what you deleted locally. A query on the
remote URL selects the project on a multi-project server
(`--remote 'https://leankg.example.com?project=my-repo'`). See
[Keeping a hub current](deployment.md#keeping-a-hub-current).

## Authentication

```bash
leankg auth register --email EMAIL --password PW --name NAME
leankg auth admin init                  # create the site admin, write LEANKG_ADMIN_* to .env
leankg auth token create --name NAME --role admin|contributor|viewer [--ttl 24h]
leankg auth token list
leankg auth token revoke --token-id ID
```

`auth admin init` generates the password. It refuses an env file that git
tracks, and one that already sets `LEANKG_ADMIN_PASSWORD` while the account does
not exist; `--env-file` picks another file.

### Authentication and the HTTP gate

A client calls the `authenticate` tool with `{"username": ..., "password": ...}`
and receives `{"token": "lkg_...", "role": "admin", "expires_at": "<RFC3339>"}`.
Later requests send `Authorization: Bearer <token>`.

With the gate on, a request with no `Authorization` header can reach only the
protocol handshake, `tools/list`, and `authenticate`. A request with an invalid
or expired token gets HTTP 401. The REST and ConnectRPC surfaces have no login
tool, so they need a token minted with `leankg auth token create`.

The gate is on when any of these holds:

- an env token is set (`LEANKG_TOKEN_ADMIN`, `LEANKG_TOKEN_CONTRIBUTOR`,
  `LEANKG_TOKEN_VIEWER`);
- a database token exists (`leankg auth token create`);
- a site-admin account exists (`leankg auth admin init`).

Project grants limit a token to named repositories:

```bash
leankg auth token create --name ci-alpha --role viewer --scopes project:alpha
```

A token with at least one `project:` scope reaches only the named projects. A
withheld project and an unknown name get the same refusal, so the response
never reveals which projects exist. A token with no `project:` scope is
unrestricted for projects.

A token minted over REST by another token keeps its org and project scopes,
expires no later than it and stops working when it is revoked. With the gate on,
registering an account and claiming a project need an admin token with no org or
project scope.

stdio is not gated: it runs as a local subprocess started by the user, and
runs as Admin.

While the gate is off, a connection over loopback must name `localhost` or a
loopback address in `Host`. Every listener also refuses cross-origin
state-changing requests from a browser. CLI, curl and agent clients, which send
no `Origin`, are unaffected.

### Non-loopback binds

`leankg serve --http/--rest/--rpc <non-loopback>` exits with an error unless a
bearer token is configured. With no token and no site admin, every caller would
resolve to Admin, which would expose the project graph, the file reader and the
memory write path to the network.

Bind `127.0.0.1` (the default), or configure a token first with
`leankg auth token create` or `LEANKG_TOKEN_*`. `--ui` is the one deliberately
public listener; its `/api/file` reader answers 403 on a non-loopback bind when
the gate is off.

## Embedding pipeline

```bash
leankg-embed run                        # incremental embed
leankg-embed full                       # stamp-guarded full rebuild
leankg-embed status                     # stamp, coverage and drift
leankg-embed export | import            # NDJSON offsite flow (pairs with scripts/hf-embed.sh)
```

See [Embeddings](embedding.md) for providers, the EmbeddingGemma 2 bulk path
and the write cap.

## Knowledge and governance

```bash
leankg prd --source docs/prd.md         # ingest requirements
leankg prd-trace FR-3T-01               # trace a requirement to code
leankg incident add | list | show       # incidents
leankg note --target SERVICE --content TEXT
leankg env-conflicts --service NAME     # configuration conflicts across environments
leankg service-context --service NAME
leankg team-map                         # ownership map
leankg annotate | link | search-annotations
```

## Stored source text

For a file indexed from git, the SQLite store keeps no copy of the text. A read
takes it from the working file when the file's bytes are the indexed blob, which
starts no process, and from `git cat-file` otherwise (one process per store
handle, never a fetch: a partial clone answers from what it has). A plain folder
keeps its text in the store, as does PostgreSQL. Indexing fetches nothing either:
a file whose blob a partial clone does not hold is counted as failed ("N files
are not present in this partial clone"), and the index stays incomplete.

An existing store is converted once, when a writer migrates it: the keyword
index is rebuilt and the text of the files whose blob can be read is dropped,
then the file is vacuumed (if that fails, the next index run tries again). No
index run is needed, and a file whose blob cannot be read keeps its text.
After the upgrade the store is converted once, and older versions of `leankg`
cannot query it ("no such function"). Restart running servers after upgrading.

When neither has the indexed version (the object was pruned, the repository
moved, git is missing), the answer says so instead of showing source: the
element's text and source column read `[source not available: <reason>; index
behind, run `leankg index`]`, the compact form ends with
`-- source not available: ...`, and a JSON answer carries `source_unavailable`.
An embedding run or export skips such a file and reports it with the same reason.

## Maintenance

```bash
leankg audit export | verify            # read and check the audit ledger
leankg metrics --session                # agent session metrics from the telemetry ledger
leankg dashboard                        # dashboard on 127.0.0.1:9701
leankg telemetry status | enable | disable | purge | link | accounts
leankg gc [DIR]                          # remove abandoned embedding collections
leankg vacuum [DIR]                      # reclaim store space
leankg migrate [--engine sqlite|postgres]
leankg refresh [PATH]                    # re-ingest an external source
leankg export [--format json|dot|mermaid]
leankg update [--check]                  # follow published GitHub releases
leankg version
```

Telemetry capture is off by default and needs explicit consent. See
[Telemetry](telemetry.md).

## Memory

`leankg memory` keeps a central copy of Claude Code's per-repository memory
files, so a preference saved in one repository can be recalled from another.
The guide is [Central agent memory](central-agent-memory.md). Placeholders below
are `<leankg-binary>` and `<project-dir>`.

```bash
leankg memory sync [--dry-run] [--rebuild] [--project SLUG] [--json]
leankg memory migrate [--project SLUG] [--dry-run] [--json]
leankg memory restore --into DIR [--project SLUG] [--deleted] [--json]
leankg memory recall <query...> [--scope project|global|all] [--type KIND] [--limit N] [--dir DIR] [--json]
leankg memory remember <name> <content...> --type KIND [--description TEXT] [--scope project|global] [--dir DIR] [--json]
leankg memory supersede <old> <name> <content...> [--type KIND] [--description TEXT] [--scope project|global] [--dir DIR] [--json]
leankg memory forget <name|id> [--scope project|global] [--dir DIR] [--json]
leankg memory hook                      # SessionStart, PostToolUse and SessionEnd hook; reads hook JSON on stdin
leankg install --target claude-code --register-memory [--hook-only]
leankg install --target claude-code --unregister-memory
leankg install --target claude-code --register-search [--hook-only]
leankg install --target claude-code --unregister-search
```

The `memory` verb with no subcommand prints the usage and exits 1. An unknown
subcommand does the same.

`serve --memory` never waits for `index.db`. After an upgrade, or while another
process rebuilds it, the server answers `initialize` at once and prepares the index
in the background; a memory call that needs it then returns "the memory index is being
prepared; try again shortly". Every bank write and rebuild takes `<root>/banks.lock`,
so several servers may share one root, and a finished rebuild is not repeated.

### memory sync

Makes every `cc-` bank under the central root equal the Claude Code memory
files under `~/.claude/projects` (`CLAUDE_CONFIG_DIR/projects` when that is set).
It waits for a sync that is already running.

| Flag | Meaning |
| --- | --- |
| `--dry-run` | Print the plan; change no bank. On a missing central root it works in a temporary directory that it removes, so the root is not created. |
| `--project SLUG` | Limit the run to this project slug. With `--rebuild`, forget that project's rows without archiving them. |
| `--rebuild` | Delete every `cc-` row, then sync from scratch. The only way to delete when the scan is empty. Rows of files that have gone are archived to `ccarchive`, except under `--project`. |
| `--json` | Print the result as JSON. |

Removed rows are copied to bank `ccarchive` (with `deleted_at`) before they are
deleted. Rows of a project on the exclude list are deleted without a copy.

An `isolate <path>` line in the exclude file makes a project isolated: its rows
live in `cci-p-<16 hex>` banks and their copies go to `cci-archive`. The text
output marks such a bank `(isolated)`, the JSON bank entry has `"isolated": true`,
and the result has an `isolated` count of documents. The registry file
`isolated-projects` under the central root keeps a project isolated after its
marker line is removed; an unreadable file stops the run. See
[isolated projects](central-agent-memory.md#isolated-projects).

Text output: a count line, then one line per bank. A withheld delete prints a
`WARNING` line. JSON result (fields as the code emits them):

```json
{
  "root": "<central root>",
  "projects": "<projects root>",
  "documents": 3,
  "upserted": 0,
  "deleted": 0,
  "skipped": 0,
  "deletes_withheld": false,
  "banks": [{"bank": "cc-global", "project": "", "rows": 2}]
}
```

`migrated` (present when not zero) counts an isolated project's archive rows moved
from `ccarchive` to `cci-archive`; they are not in `deleted`. The text summary
does not print it. `projects` is the projects root path, not a count. `deletes_withheld` is `true`
when deletes were held back (see Safety below).

Exit codes: 0 on success, 1 on error (for example an invalid deny-list line or
an unreadable central root).

### memory migrate

One explicit run that copies all existing Claude Code memory into the central
root. The Claude Code files are read, never modified. It runs the same apply path
as `memory sync`, then verifies that every bank holds exactly the desired rows.

| Flag | Meaning |
| --- | --- |
| `--project SLUG` | Migrate only this project slug. An unknown slug fails with `no memory found for project <slug>`. |
| `--dry-run` | Print the inventory and plan; write nothing. |
| `--json` | Print the result as JSON. |

JSON result:

```json
{
  "root": "<central root>",
  "projects": [{"slug": "<slug>", "bank": "cc-p-<hex>", "files": 2, "global": 1, "skipped": 0}],
  "documents": 3,
  "upserted": 3,
  "skipped": 0,
  "verified": true,
  "mismatches": []
}
```

`mismatches` entries are `{"bank", "document_id", "reason"}` with reason
`missing`, `extra`, `hash` or `isolation` (a row in the wrong kind of bank for its
project's isolation). An isolated project's inventory entry has `"isolated": true`
and a `cci-p-<hex>` bank. The JSON result has no `deleted` field.

Exit codes: 0 when verified, or on a dry run. 1 when verification fails
(mismatches are listed) or on error.

### memory restore

Rebuilds Claude Code memory files from the central banks. It writes
`<slug>/memory/<file>.md` and a `MEMORY.md` index per project under `--into`.
The guide is [Restore](central-agent-memory.md#restore).

| Flag | Meaning |
| --- | --- |
| `--into DIR` | Required. Directory to write under. Refused when it is the Claude Code projects directory or inside it. |
| `--project SLUG` | Restore only this project slug. The only way to write an isolated project's files. |
| `--deleted` | Also restore rows kept in bank `ccarchive` (and `cci-archive`, for an isolated project only with `--project`). A live row wins over an archive copy of the same file. |
| `--json` | Print the counts as JSON. |

Text output: `memory restore: N written, N skipped, N archived-included`, plus
`N skipped-isolated` when isolated rows were left out. JSON result:
`{"written": 0, "skipped": 0, "archived_included": 0, "skipped_excluded": 0}`,
with `"skipped_isolated"` present when it is not zero. An existing file is
never overwritten and counts as skipped. Every row is checked before the first
write, so one refused row writes nothing. An unreadable `isolated-projects`
registry also stops the run before any write. A missing `--into` exits 2.

### memory recall

Ranks the central memories for a query. It calls the same function as the
`agent_recall` MCP command. On this CLI path no embedder is wired, so the ranking
is keyword (BM25) only.

| Flag | Meaning |
| --- | --- |
| `--scope project\|global\|all` | Default `project`. See [scope mapping](central-agent-memory.md#how-memory-types-map-to-scope). |
| `--type KIND` | Keep only this kind (`user`, `feedback`, `project`, `reference`, `unknown`). Repeatable. Applied before the limit. |
| `--limit N` | Maximum rows. Default 8. |
| `--dir DIR` | The caller's repository. Default: the current directory. |
| `--json` | Print the result as JSON. |

Text output is one block per memory: `N. [kind] name (project or global)`, the
description, and the first line of content (cut at 120 characters). With no
match it prints `recall: no memories match`.

JSON result (also the `agent_recall` result shape):

```json
{
  "command": "agent_recall",
  "scope": "global",
  "project": "<caller slug or empty>",
  "banks": ["cc-global"],
  "count": 1,
  "memories": [{"id": "ccm-...", "name": "...", "kind": "user", "project": "<slug>", "description": "...", "content": "...", "links": [], "timestamp": 0, "score": 1.5}]
}
```

Exit codes: 0 on success (including no match), 2 when no query is given (the
usage error), 1 on other errors. An unknown `--scope` exits 1 and lists the
valid scopes. When the central root has no index yet, it exits 1 with
`` run `leankg memory sync` once ``.

### memory remember, supersede, forget

Write the LeanKG notes that `agent_recall` reads; the same functions as the
`import` action `memory` commands. `--dir` is the caller's repository (default:
the current directory). `remember` prints the id, the file and up to 3 similar
memories; `forget` and `supersede` of a Claude Code memory print the file to
edit. A missing argument exits 2; a refused or failed write exits 1. See
[Saving memories](central-agent-memory.md#saving-memories).

### memory hook

One binary handles three events, chosen by `hook_event_name` in the hook JSON on
stdin. Other events fall through to the SessionStart behaviour.

| Event | Registered as | What it does | Stdout |
| --- | --- | --- | --- |
| `SessionStart` | sync, timeout 10 | Sync, then inject (below). | The memory block |
| `PostToolUse` | matcher `Write\|Edit`, async | If `tool_input.file_path` is a memory `.md` file (not `MEMORY.md`), sync that project only. | None |
| `SessionEnd` | timeout 10 | Sync the session's project only. | None |

Empty stdin runs as SessionStart. Stdin that is not one JSON object, is cut off
at 1 MiB, or is not complete within 500 ms makes the hook do nothing and print
nothing (fails closed). Valid JSON without a usable `cwd` falls back to
`CLAUDE_PROJECT_DIR`, then to the working directory.

SessionStart does this:

1. Sync the `cc-` banks at every session start. The sync takes a non-waiting
   lock; when another sync holds it, the sync step is skipped and the stored rows
   are used. The sync has a 2 s budget covering the file scan and the bank
   writes; a scan cut short by it writes and deletes nothing.
2. Print the cross-repository block for the caller: one context line, the
   newest `user` and `feedback` memories saved by other repositories as one line
   each (at most 30 lines and about 1,500 tokens), and one hint line that names
   `args.cwd`.

SessionStart also refreshes an existing [harness index](harness-index.md) after
the block is printed (2 s budget, within the deadline below). It injects nothing
from it.

Nothing is printed when there is nothing to inject. The process always exits 0.
A failure writes at most a couple of lines on stderr. The run has a 3 s deadline
inside the process; `settings.json` allows 10 s.

### install --register-search

Opt-in. `leankg install --target claude-code --register-search` adds one
`PostToolUse` hook (matcher `Grep|Bash`, timeout 5) running `leankg hook search`
to the Claude Code `settings.json`, beside the hooks already there. The file is
backed up first. `--unregister-search` removes only that hook.
`--hook-only` writes no MCP entry.

`leankg hook search` reads one JSON object on stdin: `cwd`, `session_id`,
optional `agent_id`, `tool_name`, `tool_input`, optional `tool_response`. With
`hook_event_name` (Claude Code) the answer is
`hookSpecificOutput.additionalContext`; without it, one plain line.

```
leankg: function ProjectID at internal/store/tenant.go:24; 3 call sites in 2 files, possible=0. Transitive impact: leankg query ProjectID --action impact --compress
```

It speaks only when the search was for one plain identifier (the `Grep`,
`grep` or `grep_search` pattern, or a simple `rg`, `bgrep`, `grep` or
`git grep` command) that names exactly one function, method or type, and the
result was cut, the call sites span 3 or more files, or some are unresolved. It
is silent when the index is missing, unfinished or behind HEAD, when an
uncommitted change touches the answer, the second time for one session and
agent, and after 75 ms. It opens the SQLite store read-only and always exits 0.
`LEANKG_SEARCH_HOOK=off` switches it off. It keeps empty files named by hashes
under `$LEANKG_HOME/hook-search` (64 sessions, 200 symbols each).

### install --register-memory

`leankg install --target claude-code --register-memory` writes the leankg MCP
entry (as `install` always does) and merges three command hooks, each running
`<leankg-binary> memory hook`, into the Claude Code settings file:
`$CLAUDE_CONFIG_DIR/settings.json` when `CLAUDE_CONFIG_DIR` is set, else
`~/.claude/settings.json`. The events are `SessionStart` (`timeout` 10, no
matcher), `PostToolUse` (matcher `Write|Edit`, `async`) and `SessionEnd`
(`timeout` 10). Other hooks are preserved, and a second run changes nothing.
Before a change the settings file is copied to
`settings.json.leankg-bak-<YYYYMMDD-HHMMSS>` (GMT+7, same directory, mode kept). Only `claude-code` accepts the flag; any other target fails with an
error before anything is written. The target name is `claude-code`, not
`claude`, which the command rejects as unknown.

### install --unregister-memory

`leankg install --target claude-code --unregister-memory` removes the three
memory hooks that leankg wrote, matched by the `memory hook` command. Other hooks
and settings stay. An event left empty is dropped, and a file with nothing to
remove is not rewritten. It is the rollback for `--register-memory`. The
settings file is backed up first, as above. It cannot be combined with
`--register-memory`, `--register-cwd`, `--hook-only`, `--http`, `--url` or
`--project` (exit 2, nothing written). Only `claude-code` accepts it.

`--hook-only` (with `--register-memory`) merges the same hook and writes no MCP
config, so `~/.claude.json` is left as it is. Use it when you manage the MCP
entry yourself or already registered leankg at user scope. It needs
`--register-memory` and is a usage error (exit 2, nothing written) with
`--register-cwd`, `--http`, `--url` or `--project`. Its output is
`registered claude-code session-start memory hook (MCP config not written)`.

### Safety

- The memory verbs read `~/.claude/projects` and write only under the central
  root `~/.leankg/memory` (`GlobalRoot`). A dry run on a missing central root
  writes only to a temporary directory it removes. They never write into `~/.claude`.
- `install --register-memory` writes exactly one hook entry into the Claude Code
  settings file (`$CLAUDE_CONFIG_DIR/settings.json`, else `~/.claude/settings.json`),
  and the MCP entry that `install` always writes into `~/.claude.json`. With
  `--hook-only` only the hook entry is written.
- Deletes are withheld when the projects root is missing or holds no memory
  files while central rows exist, and a scoped run withholds the delete of a
  project's last memory file. The run reports `deletes_withheld: true` and
  deletes nothing. `--rebuild` is the only way to clear those rows. A project
  whose memory directory is absent keeps its rows too, unless `--rebuild`.
  The table in [central agent memory](central-agent-memory.md#archive-and-deletion)
  lists each case.
- A row whose file is gone is copied to `ccarchive` before it is deleted. Rows
  of excluded projects, and the forget of `--project SLUG --rebuild`, are deleted
  without a copy; excluded projects' archive rows are purged. An isolated
  project's archive copies go to `cci-archive`, not `ccarchive`. `restore` reads
  the archive only with `--deleted`.
- `migrate` never modifies Claude Code's files. A dry run never creates the
  central root.
- Deny-list: `<central root>/scrub.txt` (`~/.leankg/memory/scrub.txt`). One
  regular expression per line; blank lines and lines starting with `#` are
  ignored. A match is replaced with `[SCRUBBED]` on write and on read. An invalid
  line fails the load with its line number. The hook then skips sync and injects
  from the stored rows; `memory sync` and `migrate` exit 1. `serve` logs the
  failure once and starts without the list (see [Server](#server)).

## Harness index

`leankg harness` indexes the instruction, rule, skill, agent and command files
of Claude Code, opencode, Antigravity and `~/.agents`, and answers which one
covers a subject. The guide, with every indexed path, is
[Harness index](harness-index.md).

```bash
leankg harness sync [--project DIR] [--dry-run] [--json]
leankg harness list [--harness H] [--kind K]
leankg harness search <query...> [--kind K] [--harness H] [--limit N]
```

## Environment variables

| Variable | Purpose |
| --- | --- |
| `LEANKG_DB_ENGINE` | `sqlite` (default) or `postgres` |
| `LEANKG_PG_URL` | PostgreSQL URL when `LEANKG_DB_ENGINE=postgres` |
| `LEANKG_INDEX_MAX_MB` | Memory an index run may use, default 2048; above it the run ends and `status` says so under `last_index_run` until the next run starts (SQLite store only); `0` turns the limit off |
| `LEANKG_PROJECT_DIRS` | Comma-separated repositories served by one process |
| `LEANKG_TRUST_REPO` | `1` lets a server that others can reach trust the repository's own settings and links again, and a listening serve start on a store or root the repository names; ignored with a webhook secret ([deployment](deployment.md#updating-a-hub-from-git-webhook)) |
| `LEANKG_PROJECT` | Default project for `query` and `impact` |
| `LEANKG_EMBED_PROVIDER` | `local` (default), `openai`, `deterministic` (tests) |
| `LEANKG_EMBED_*` | Model, dimensions, endpoint, prefixes and timeouts |
| `LEANKG_TOKEN_ADMIN` / `_CONTRIBUTOR` / `_VIEWER` | Static bearer tokens |
| `LEANKG_HOOK_MAX_FILES` | File-count gate for `index --hook` (default 10000) |
| `LEANKG_HOOK_MAX_EMBED` | Embedding backlog gate for `index --hook` (default 500) |
| `LEANKG_ADMIN_USERNAME` / `LEANKG_ADMIN_PASSWORD` | Credentials written by `auth admin init` |

The commented list with examples is in [`.env.example`](../.env.example).
PostgreSQL is used only when explicitly requested; unsetting both variables
returns to the SQLite default.

## The dashboard server

`leankg dashboard` and `leankg serve --ui` serve the same app, the code API
(`/api/...`) and the usage API (`/api/dashboard/v1/...`). `leankg dashboard`
opens the index of the working directory (or of `--project` when it names a
directory) read only. When the auth gate is on, the code API needs a token and
the usage API needs a server admin token (no org or `project:` scope). With
`--allow-remote --token` and the gate on, every request must carry such a LeanKG
server admin token, and the value of `--token` is not accepted on its own; with
the gate off, every request must carry the `--token` value.

The usage ledger is one per home, so its protection does not depend on the
folder. The ledger remembers each SQLite store it saw with accounts on (a live
token or a site admin; env tokens do not count): when `auth admin init`,
`auth token create` or a listener switches accounts on, when a process of such a
store serves or records into the ledger, and once, when an older ledger is
migrated, for the stores of the projects it holds. Where the store of the folder
has no accounts, only the remembered stores are asked:

- accounts on: the usage API answers 403; start the dashboard from that project;
- missing, moved or unreadable: 403; restore it, or forget it;
- readable with accounts off again: it is forgotten;
- a store never seen with accounts on closes nothing, readable or not.

`leankg telemetry accounts` lists the remembered stores, and
`leankg telemetry accounts --forget <store path>` forgets one; it refuses while
that store is readable and has accounts on. `telemetry purge` and a purge from
the dashboard keep the list. A request's project selector goes into the ledger
only when it resolved to an indexed project.

### Benchmark pass rule results

`leankg telemetry import-ab <dir>` also reads one record per question group that
carries the verdict of the benchmark's pass rule. The dashboard shows it as
"met" or "not met"; without it the page does not say whether LeanKG passed.

```json
{"group":"relation questions","token_change_pct":-4.5,"target_pct":-20,"score":0.9,"score_target":0.9,"met":false}
```

**Difficulty.** A run record and a pass rule record may carry
`"level":"easy"`, `"medium"` or `"hard"`. The Benchmark section then adds one
row per level with its token change, score and verdict; a level with fewer than
6 questions is marked "direction only". A level with pass rule records shows
their figures, one row per group. A level with runs only shows the figures of
those runs (tokens against plain search, mean judge score with LeanKG) and no
verdict. "Questions" counts the level's questions that have runs in both arms.
An unknown level is reported: the run is kept without it, the pass rule record
is skipped. Give the level in the first import: a changed record is stored as a
new run. Records without a level show as before.

```json
{"group":"relation questions","level":"hard","token_change_pct":-12,"target_pct":-20,"met":false}
```
