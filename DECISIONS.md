# Yoru — Architectural Decisions Log

Format: `[SessionN] Package.Component: decision — rationale`

---

## Session 1 — Lexer

[Session1] lexer.Token: Token is a struct with Type, Literal, Line, Col fields
— error messages need position info from the start; retrofitting it later breaks everything

[Session1] lexer.TokenType: TokenType is a string-typed constant, not iota int
— string token types make test failures readable without a lookup table

[Session1] lexer.Lexer: hand-written, not using text/scanner
— text/scanner doesn't support Yoru-specific tokens like |>, <-, ??, ->

[Session1] lexer.Keywords: keywords stored in a map[string]TokenType
— O(1) lookup, easy to extend in later phases

[Session1] lexer.Strings: strings use double quotes only, no backtick or single quote
— simplifies lexer; raw strings deferred to Phase 1

[Session1] lexer.Comments: // single-line and /\* \*/ multi-line supported
— needed for spec examples from day one; not optional

[Session1] lexer.Newlines: NEWLINE tokens emitted but treated as whitespace by parser
— Yoru uses braces and commas for structure; significant newlines deferred

[Session1] lexer.Keywords: `state` is NOT a keyword token — it lexes as IDENT
— contextual keywords parsed by the parser based on position;
reserving it would prevent identifiers like `appState`, `get_state`, `StateManager`
— same pattern as Go's `make`/`len` and Swift's `get`/`set`

[Session1] lexer.CollectAll: free function, not a method on Lexer
— keeps Lexer's public API to just New + NextToken; CollectAll is a test/convenience helper

[Session1] lexer.LookupIdent: exported function for keyword lookup
— parser may need to check if an identifier is a keyword in contextual positions

[Session1] lexer.SEND_OP: separate token type from SEND keyword
— `send` is a keyword (statement), `<-` is an operator (channel send); parser needs to distinguish

---

## Session 2 — Parser

[Session2] parser.NEWLINE: parser's nextToken() silently skips NEWLINE tokens
— Yoru uses braces/commas for structure; parser never sees NEWLINEs

[Session2] parser.Pratt: hand-written Pratt parser with 13 precedence levels
— correct operator precedence without ambiguity; prefix/infix function maps by token type

[Session2] parser.TypeExpr: type annotations stored as strings, not AST nodes
— Phase 0 simplification; avoids premature type-system complexity; supports generics like `Result[T, Error]`

[Session2] parser.TypeExpr.Dotted: dotted type paths supported (e.g. `SearchOrders.Input`)
— needed for tool input type references and module-qualified types

[Session2] parser.NoReturnType: functions with no `->` get ReturnType = ""
— empty string means "unspecified"; parser doesn't assume void/unit

[Session2] parser.CallArg: CallArg{Name, Value} unifies positional and named arguments
— Name="" for positional args; parser checks for `ident:` pattern to detect named args

[Session2] parser.ObjectLiteral: uppercase identifier + `{` triggers object literal parse
— distinguishes `User { id: "1" }` from block expressions; lowercase + `{` = block

[Session2] parser.KeywordAsIdent: SEND, RECEIVE, EMIT, YIELD registered as prefix identifiers
— allows using these keywords as function names in expression position (e.g. `send(...)`)

[Session2] parser.PipelineStages: source/transform/sink/partition matched by keyword token type
— on_error/checkpoint matched by IDENT literal string; PIPE_FORWARD skipped as delimiter

[Session2] parser.ToolDecl: tool body parsed by matching IDENT literals ("description", "input", "output")
— effect and fn keywords matched by token type; input block uses shared parseFieldList

[Session2] parser.Assignment: ASSIGN, PLUS_ASSIGN, MINUS_ASSIGN at SEND_PREC (low precedence)
— right-associative by using LOWEST for right-side parse; assignments bind loosely

[Session2] parser.Question: `?` at POSTFIX precedence (11), `??` at NULLCOALESCE precedence (3)
— `?` is postfix/error propagation, `??` is infix/null coalescing; different binding powers

---

## Session 3 — Type Checker

[Session3] typechecker.TwoPass: Pass 1 collects declarations, Pass 2 checks bodies
— enables forward references between objects, functions, actors

[Session3] typechecker.TypeEquality: string-based via TypeName() comparison
— structural generics deferred to Phase 2; sufficient for Phase 0

[Session3] typechecker.UnknownType: TypeUnknown sentinel matches any expected type
— gradual typing for effect method returns and external calls where types can't be inferred

[Session3] typechecker.EffectDetection: namespace-prefix based (HTTP.*, DB.*, etc.)
— simple, no custom effect declarations needed in Phase 0

[Session3] typechecker.UnusedEffectIsError: declaring unused effects is a type error, not a warning
— matches Yoru's strict philosophy

[Session3] typechecker.IsoConsumption: boolean Consumed flag per binding
— sufficient for Phase 0 linear typing; full linear type system deferred to Phase 2

[Session3] typechecker.SelfBinding: self bound as ref to current actor inside receive blocks
— matches Pony semantics

[Session3] typechecker.UppercaseIdents: unknown uppercase identifiers resolve to TypeUnknown
— Phase 0 has no import system; constructors, message types, external refs need lenient handling

[Session3] typechecker.EffectNamespaces: known effects (HTTP, DB, IO, etc.) are special identifiers
— not variables, not types; return EffectNamespaceType for field access to detect effect usage

[Session3] parser.ReceiveBlock: added Params []Param field
— required for capability checking on message parameters; uses parseFnParams() for consistency

---

## Session 4 — Interpreter

[Session4] interpreter.TwoPass: Pass 1 registers decls in maps/env, Pass 2 executes statements
— mirrors typechecker; enables forward references between functions, enums, actors, pipelines

[Session4] interpreter.ReturnSignal: sentinel value (not panic/recover) for return statement unwinding
— cleaner, testable, composable; caught at function call boundaries

[Session4] interpreter.FunctionVal.Env: captures defining *Environment for closures
— standard lexical scoping; enables make_adder(5)(37) pattern

[Session4] interpreter.EffectStack: dynamic scope stack, push on handle entry, pop on exit
— matches algebraic effect semantics; top-down search finds innermost handler

[Session4] interpreter.ActorGoroutine: one goroutine per actor, sequential mailbox (chan ActorMessage, 256)
— ITP guaranteed by Go channel semantics; buffered to avoid blocking sends in tests

[Session4] interpreter.ActorAsk: intercepted at CallExpression AST level, not after eval
— preserves raw identifier (e.g. GetCount) and named args (e.g. Greet(name: "Yoru"))

[Session4] interpreter.actorSelf: proxy value wrapping actor state Environment
— self.count reads from state env; self.count += 1 updates via Environment.Update

[Session4] interpreter.PipelineRun: Pipeline.run() intercepted in evalCall via FieldAccess check
— pipelines are declarations, not values; .run() triggers evaluation of stages

[Session4] interpreter.PartitionedPipeline: each worker goroutine gets its own child Interpreter
— avoids data race on interp.env; shares read-only decl maps and effect stack

[Session4] interpreter.EffectTests: handler ObjectLiterals pre-bound to let variables
— avoids parser ambiguity with nested braces in handle blocks

[Session4] interpreter.EnumConstruction: Color.Red via FieldAccess on enum registry; Shape.Circle(r: 5) via CallExpression
— no special enum value type at identifier level; construction happens at access/call

[Session4] interpreter.OptionFiltering: pipeline transforms returning Option.None or NilVal are filtered out
— Option.Some(val) is unwrapped to val; provides built-in filter semantics

[Session4] parser.ObjectLiteral: fixed loop to use peek-based termination after field value
— prevents inner expression's closing brace from being consumed as ObjectLiteral's close

---

## Session 5 — CLI + REPL + Phase 0 Completion

[Session5] parser.ForInExpression: for IDENT in EXPR BLOCK — standard iteration needed for examples; FOR keyword already reserved

[Session5] interpreter.evalIndex: panic on out-of-bounds — silent nil is unsafe; runtime error with exit code 3

[Session5] cli.main: os.Args switch, no flag library — 5 simple commands don't warrant cobra

[Session5] cli.run: main() detection via AST walk — parse once, scan for FnDecl named "main", avoid re-parsing

[Session5] cli.run: no-main mode evaluates top-level silently — users use println() explicitly; not a REPL

[Session5] cli.repl: no typechecking per line — typechecker validates whole-program invariants (effect usage, iso consumption) meaningless on fragments

[Session5] cli.repl: banner+prompts to stderr, results to stdout — clean output for piped/scripted use

[Session5] cli.fmt: line-based formatter — AST printer requires ~20 node types; deferred to Phase 1

[Session5] cli.exit_codes: 0=ok, 1=usage, 2=compile error, 3=runtime panic — mirrors rustc/tsc conventions

[Session5] interpreter.NewInterpreter: constructor for persistent REPL state — non-breaking; existing EvalSource/Eval unchanged

---

## Session 6 — tool + agent Keywords

[Session6] tool.InvokeFunc: callback func(json.RawMessage)(string,error) avoids circular import — tool/ imports nothing from interpreter
[Session6] tool.ToolDeclLike: interface abstracts over parser.ToolDecl — tool/ never imports parser directly
[Session6] tool.YoruTypeToJSONSchema: unknown types default to "string" — safe fallback for custom types
[Session6] tool.OptionField: Option[T] unwraps to T, not in required array — matches Anthropic API semantics
[Session6] interpreter.ToolRun: intercepted in evalCall via FieldAccess check — same pattern as Pipeline.run()
[Session6] interpreter.ToolInput: named call args packed into ObjectVal{TypeName:"Input"} — run fn sees i.fieldName
[Session6] interpreter.AgentDecl: validated in EvalProgram after collectDeclarations — tool refs must exist
[Session6] agent.LLMClient: interface enables MockLLMClient for deterministic tests — no real API in unit tests
[Session6] agent.Run: synchronous loop, not goroutine — spawn integration deferred to Session 7
[Session6] parser.AgentDecl: config{} block parsed as key-value pairs — max_turns/budget_tokens int, temperature float
[Session6] agent.Integration: skip in -short mode, skip on API error — cleanly skipped without xfail
[Session6] agent.AnthropicClient: uses anthropic-sdk-go v1.26.0 — official SDK, reads ANTHROPIC_API_KEY from env

---

## Session 7 — MCP Server Declaration

[Session7] mcp.HandleRequest: pure function, no I/O, no goroutines — fast deterministic tests (1-25)
[Session7] mcp.Notifications: return nil from HandleRequest — transport checks for nil, skips write
[Session7] mcp.Request.ID: interface{} — JSON-RPC spec allows int, string, or null
[Session7] mcp.InitializeGate: tools/list and tools/call require initialization first — error -32600
[Session7] mcp.InitializeIdempotent: second initialize succeeds gracefully — no error
[Session7] mcp.ScannerBuffer: 1MB — default 64KB too small for large tool results
[Session7] mcp.Transport: newline-delimited JSON over stdio — matches MCP spec for stdio transport
[Session7] build.CodeGen: generate Go source embedding Yoru source as string literal — replace directive for local module
[Session7] parser.MCPDecl: transport parsed as DOT + IDENT (`.stdio`) — extensible to `.http` later
[Session7] interpreter.MCPDecl: validated same as AgentDecl — tool refs must exist in toolDecls
[Session7] interpreter.InvokeToolJSON: bridges JSON → synthetic CallArg → evalToolRun — reuses existing tool execution path
[Session7] interpreter.EvalSourceInto: instance method on Interpreter — generated binaries need persistent state

---

## Session 8 — Service Keyword (REST HTTP Server)

[Session8] parser.ServiceDecl: HTTP methods (GET/POST/etc.) parsed as IDENT tokens, not keywords — avoids polluting lexer; isHTTPMethod() helper in parser
[Session8] service.Router: pattern matching via segment comparison, :param segments are dynamic — simple, no regex; exact routes beat param routes by registration order
[Session8] interpreter.ResponseVal: first-class Value type with Status+Body — cleaner than encoding status in ObjectVal fields
[Session8] interpreter.ResponseBuiltins: ok/created/no_content/bad_request/not_found/internal_error registered globally — matches existing builtin pattern
[Session8] interpreter.CallFunctionWithValues: creates child interpreter per call — thread-safe for concurrent HTTP requests (same pattern as callTransformFn)
[Session8] service.Server: auto-registers GET /openapi.json endpoint — not configurable in Phase 0
[Session8] service.OpenAPI: :id in Yoru patterns → {id} in OpenAPI paths — conversion happens only in OpenAPI generation
[Session8] build.HTTP: mirrors MCP build pattern — generated Go source embeds Yoru source, uses service.Server at runtime
[Session8] service.Handler: path params + body + request object passed as named args to handler functions — handler param names must match route param names

---

## Session 9 — Dependency Cleanup

[Session9] agent.AnthropicClient: replaced anthropic-sdk-go with hand-rolled net/http + encoding/json client — zero-external-dep mandate (only testify permitted); SDK pulled in 5 transitive deps (tidwall/gjson, tidwall/sjson, tidwall/match, tidwall/pretty, golang.org/x/sync); LLMClient interface unchanged; ToolSchema JSON tags already match Anthropic API wire format

---

## Session 9 — Standard Library + Advanced REST

[Session9] stdlib.EffectProvider: interface{EffectName(), Methods()} installed via Interpreter.InstallProvider — avoids circular imports; stdlib package imports interpreter, cmd/yoru wires them together
[Session9] stdlib.CryptoProvider: backed by crypto/hmac, crypto/sha256, crypto/subtle, crypto/rand, encoding/base64, encoding/hex — zero external deps; hmac_sha256 returns hex-encoded string (Yoru has no bytes type)
[Session9] stdlib.TimeProvider: backed by time — now_unix/now_ms/now_iso/sleep/add/format/parse
[Session9] stdlib.LogProvider: backed by encoding/json + io.Writer — accepts writer param for testability; level filtering via LogLevel enum
[Session9] stdlib.JSONProvider: backed by encoding/json — encode/decode/pretty/get/merge; valueToGo/goToValue bidirectional conversion
[Session9] service.auth.yr: JWT sign/verify implemented entirely in Yoru — no Go JWT library; uses Crypto+JSON+Time effects; internally consistent encoding (base64url of hex HMAC, not raw bytes) since Yoru lacks bytes type
[Session9] service.auth.yr.constant_time_eq: enforced by test 39 via code inspection — regular == leaks timing info; crypto/subtle.ConstantTimeCompare runs O(n) regardless of mismatch position
[Session9] service.ratelimit.yr: token bucket as Yoru actor — ITP guarantees sequential Allow processing without mutex; integer arithmetic (multiply before divide) prevents precision loss
[Session9] interpreter.actor.evalReceive: now calls registerBuiltins() on child interpreter — actors need access to min/len/split builtins
[Session9] interpreter.AskActor: Go-bridge method for sending synchronous messages to actors — used by RateLimitMiddleware
[Session9] interpreter.evalIndex: extended to support ObjectVal[StringVal] — needed for JSON.decode results
[Session9] interpreter.builtins: added split(str, sep), min(a, b), unauthorized(msg) — split needed by auth.yr, min by ratelimit.yr
[Session9] service.middleware: CORS/Recover/RequestID/Logger/AuthMiddleware/RateLimitMiddleware/AuthRequired — all backed by Go stdlib (net/http, crypto/rand, encoding/json, sync)
[Session9] service.streaming: SSE via SSEWriter wrapping http.Flusher — data/event/done methods; mandatory Flush() per event
[Session9] dependency.audit: only testify (+ indirect deps: go-spew, go-difflib, yaml.v3) — zero runtime deps; DB driver deferred (interface + MemoryDriver only)

---

## Session 10 — DB Effect Handler + Supervision Trees

[Session10] stdlib.DBDriver: interface with Query/QueryRow/Exec/Begin/Close — mirrors database/sql semantics without importing it; enables swappable backends (MemoryDriver for tests, SQLite for production)
[Session10] stdlib.MemoryDriver: regex-based SQL pattern matching on INSERT/SELECT/UPDATE/DELETE — supports both `?` and `$N` placeholders via normalization; storage is `map[table][]map[col]value`; thread-safe via sync.RWMutex
[Session10] stdlib.MemoryDriver.Transaction: deep-copy snapshot of tables — commit replaces driver tables, rollback discards snapshot; prevents partial writes on error
[Session10] stdlib.DBProvider: wraps DBDriver as EffectProvider — same pattern as JSONProvider/CryptoProvider; methods: query, query_one, exec, transaction; reuses valueToGo/goToValue from json.go
[Session10] stdlib.DBProvider.query_one: returns NilVal on 0 rows, error on 2+ rows — matches SQL QueryRow semantics
[Session10] interpreter.Actor.panicRecovery: defer/recover in run() catches panics — close(done) before launching onCrash goroutine to prevent deadlock; unsupervised actors (onCrash=nil) recover cleanly instead of crashing the process
[Session10] interpreter.spawnSupervisedActor: spawnActor delegates to spawnSupervisedActor(decl, args, nil) — eliminates code duplication; onCrash callback added without changing existing API
[Session10] interpreter.Supervisor: Erlang-style supervision with OneForOne/OneForAll/RestForOne strategies — crash budget via rolling time window of crash timestamps per child; handleCrash runs in goroutine to avoid deadlocking the crashed actor's defer
[Session10] interpreter.Supervisor.restartChild: select on Done before closing mailbox — prevents double-close panic; crashed actors have Done already closed, healthy actors are gracefully shut down
[Session10] interpreter.Supervisor.AddChild/RemoveChild: dynamic child registration — enables runtime-configurable supervision trees

---

## Session 11 — Import System + Data Structures Showcase

[Session11] parser.ImportStatement: single AST node covers all 3 forms (simple, aliased, selective) — Path+Alias+Names fields; `from` and `as` are contextual identifiers (IDENT tokens), not keywords
[Session11] interpreter.FileReader: interface with ReadFile/ListDir/IsDir — enables MemoryFileReader for deterministic tests without touching the filesystem
[Session11] interpreter.moduleCache: map[string]*Module shared across interpreter instances — ensures each file is evaluated exactly once, even with diamond imports
[Session11] interpreter.importStack: cycle detection via string slice of resolved paths — O(n) scan per import, sufficient for real-world module graphs
[Session11] interpreter.Module: captures Env + ObjectDecls + EnumDecls + ActorDecls — enough to re-bind declarations into importing scope
[Session11] interpreter.bindModule: three modes based on ImportStatement fields — flat (merge all), aliased (namespace object), selective (named only)
[Session11] interpreter.privateNames: `_` prefix convention for module-private names — Exports() filters them; even selective import skips `_`-prefixed names
[Session11] interpreter.directoryImport: `import "./models"` resolves all .yr files via ListDir — merged into single namespace
[Session11] typechecker.ImportStatement: no-op in all three switch blocks — cross-module typechecking deferred; each file typechecked independently
[Session11] cli.runCmd: skip typechecking when imports present — typechecker can't see cross-file names; import errors caught by interpreter
[Session11] interpreter.EvalSourceRaw: skips typechecking for programs using builtins the checker doesn't know about — used by showcase tests
[Session11] interpreter.builtins: added slice, char_at, contains_key, keys, append, type_of, hash, abs, max — needed by data structure showcase programs
[Session11] interpreter.evalIndex: extended to support StringVal indexing — `str[i]` returns single-char string

---

## Session 12 — High-Impact Showcase Demos

[Session12] showcase.structure: 7 demos in examples/showcase/, each self-contained and runnable via `./yoru run` — demonstrates Yoru's unique advantages over Go/Python/Rust
[Session12] showcase.effects_testing: nested handle() blocks replace DI/mocking frameworks — 3 lines to swap all I/O vs Go's 65+ lines
[Session12] showcase.circuit_breaker: actor-based resilience pattern — thread-safe by construction, no external library (sony/gobreaker) needed
[Session12] showcase.worker_pool: fan-out/fan-in via Collector actor — zero sync primitives (WaitGroup, Mutex, channel close)
[Session12] showcase.etl_pipeline: pipeline DSL + actor aggregation — pipeline is a language primitive, not channel plumbing
[Session12] showcase.ai_agent: tool/agent/mcp in one file with direct invocation — schema auto-generated from type declarations
[Session12] showcase.db_crud: DB CRUD via handle(DB) with mock provider — demonstrates effect swapping for tests, no Docker needed
[Session12] showcase.comparison: side-by-side Yoru vs Go with comparison table — concrete line-count and feature comparison
[Session12] showcase.db_crud.handle: DB functions declare `effect [DB]`, main() uses handle block — satisfies typechecker while demonstrating effect system

---

## Session 13 — JWT Middleware + Parser Fix

[Session13] parser.parseExpressionList: trailing comma before closing delimiter is now allowed — after consuming comma, check if next token is `end` and break; consistent with Go, Rust, JSON5 conventions; prevents confusing parse errors
[Session13] examples.app.auth: JWT sign/verify/make implemented in Yoru userland, not as stdlib — mirrors service/auth.yr pattern; uses Crypto/JSON/Time effects; proves language is capable of non-trivial crypto without Go escape hatch
[Session13] examples.app.auth.check_auth: extracts Bearer token from Request object via field access chain — `req.headers.Authorization` works because ObjectVal field access is recursive; split on space to parse Bearer prefix
[Session13] examples.app.orders: role-based access control via claims.role string comparison — admin check for delete_order; no RBAC framework needed
[Session13] examples.app.main: programmatic JWT flow demo, not HTTP server — demonstrates full auth lifecycle (login, protected access, invalid/missing token, admin role) without requiring a running server

---

## Session 14 — Real HTTP API + forbidden() builtin

[Session14] interpreter.forbidden: added forbidden() builtin returning ResponseVal{Status:403} — mirrors unauthorized() pattern; needed for role-based 403 responses in HTTP APIs; DELETE /orders/:id requires admin role
[Session14] examples.app.api: single-file HTTP API with inline JWT — `yoru build --target http` embeds source as string literal, relative imports won't resolve; all models/JWT/handlers/service in one file
[Session14] examples.app.test_api.sh: curl-based integration test — builds real binary, starts server, tests all 5 endpoints with 15 assertions (auth, CRUD, role check); proves JWT works end-to-end over HTTP

---

## Session 15 — Multi-File HTTP API with Service Auto-Start

[Session15] cli.runCmd.serviceAutoStart: after EvalProgram + optional main(), check GetServiceDecls() and auto-start HTTP server — eliminates need for `yoru build --target http` during development; `yoru run app.yr` works like `go run` for web servers
[Session15] cli.runCmd.serviceAutoStart.firstDecl: picks first service decl from map — matches buildHTTP behavior; multiple service decls not yet supported
[Session15] examples.app.multiFile: split api.yr into handlers/auth.yr + handlers/orders.yr + main.yr with imports — proves import system + service auto-start work together for real apps; deleted single-file api.yr
[Session15] examples.app.handlers.orders: imports "./auth" for check_auth — cross-module function calls work via import system; JWT_SECRET comes from config.yr via auth.yr's transitive import
[Session15] cli_test.serviceAutoStart: uses StderrPipe instead of bytes.Buffer — avoids data race between subprocess stderr writer goroutine and test reader; stderrCh channel for deferred read after kill

---

## Session 16 — Spec Gap Audit (Tiers 1-3)

[Session16] interpreter.postfix.questionMark: `?` operator on PostfixExpression unwraps Result.Ok or returns ReturnSignal with Err — matches Rust `?` ergonomics; panics on non-Result values
[Session16] interpreter.infix.doubleQuestion: `??` operator short-circuits — unwraps Result.Ok/Option.Some, returns right operand for Err/None/nil; evaluated before right side to avoid unnecessary computation
[Session16] interpreter.protocol+impl: protocolDecls and implDecls stored at interpreter level — resolveImplMethod searches all impls for type+method; method dispatch binds self via FunctionVal.Self field
[Session16] interpreter.callFunction.selfArgIdx: separate argIdx counter in callFunction for positional args — skips self param in index but not in param loop; fixes off-by-one when impl methods have self
[Session16] parser.objectDecl.delegate: delegate parsed as keyword inside object body — `delegate name: Type` creates DelegateField; field forwarding checked after own fields and impl methods in evalFieldAccess
[Session16] interpreter.delegate.forwarding: delegate forwarding checks delegated ObjectVal fields and impl methods — first matching delegate wins; own fields always take precedence (no shadowing)
[Session16] parser.serviceDecl.inlineHandler: `-> fn(params) { body }` parsed as FnDecl with generated name `__inline_METHOD_PATTERN__` — registered in env at server construction; reuses existing handler dispatch
[Session16] service.server.inlineHandler: inline handlers registered as FunctionVal in interpreter env during NewServer — avoids changing coreHandler dispatch logic; handler name string is the lookup key
[Session16] parser.serviceDecl.prefix: `prefix: "/v1"` stored as string on ServiceDecl — prepended to all route patterns in NewServer
[Session16] service.middleware.resolve: resolveMiddlewares maps string names to Go middleware functions — Logger, CORS, Recover, RequestID; chain applied in Handler() wrapper
[Session16] parser.toolDecl.capability: `capability: .ident` syntax — dot-prefix stripped, stored as string for schema generation
[Session16] mcp.resources: resources/list and resources/read handlers added to MCP server — ResourceDefinition and ResourceContent types follow MCP spec; resources capability advertised in initialize
[Session16] mcp.auth: apiKey-based auth in HandleRequest — skips initialize and notifications; 401 for missing/wrong auth token
[Session16] parser.effectDecl: `effect Name { op(params) -> ReturnType }` parsed as EffectDecl with Operations — distinguished from effect clause by peeking for IDENT after EFFECT token
[Session16] interpreter.effectDecl: custom effect names registered in runtimeEffects during collectDeclarations — allows handle() blocks to reference custom effects; operations invoked via Effect.operation() namespace syntax
[Session16] interpreter.pipeline.faultPolicy: on_error stage triggers applyTransformWithErrorPolicy — Result.Ok unwrapped, Result.Err dropped; checkpoint stage currently acknowledged but not persisted
[Session16] lexer.delegate: DELEGATE is a full keyword token — not a contextual identifier; simplifies parser detection in object body

---

## Session 16 (continued) — Lambda Shorthand, Spread/Rest, Export, Super, Bytes

[Session16c] parser.lambdaShorthand: `fn(x) => expr` desugars to `fn(x) { expr }` at parse time — no AST change needed; `LambdaExpression.Body` is already `*BlockExpression`; single expression wrapped in synthetic block with one `ExpressionStatement`

[Session16c] parser.parseLetStatement: return type changed from `*LetStatement` to `Statement` — enables returning `*LetDestructureStatement` when destructure pattern `[a, b, ...rest]` is detected after `let`

[Session16c] parser.spreadExpression: `...expr` parsed as prefix operator at LOWEST precedence — `SpreadExpression` wraps an inner expression; handled specially in `evalList` (splice) and `parseLetDestructure` (rest capture)

[Session16c] interpreter.letDestructure: runtime panics on non-list value, consistent with existing convention — `evalIndex` and `for-in` both panic on type errors; `assert.PanicsWithValue()` in tests

[Session16c] interpreter.spreadInList: `SpreadExpression` in list literals splices elements inline — runtime panic if spread value is not a list; consistent with destructure error convention

[Session16c] interpreter.exportStatement: `ExportStatement` is a thin wrapper — `collectDeclarations` unwraps to inner statement and tracks name in `exportedNames` map; `evalStatement` unwraps and evaluates inner; backward-compatible: no `export` statements means `_` prefix convention applies

[Session16c] interpreter.explicitExports: `Module.HasExplicitExports` gates `bindModule` behavior — if any `export` statement exists in file, only exported names are visible; `Environment.ExportsFiltered()` returns only names in the set; prevents accidental exposure of helper functions

[Session16c] interpreter.superExpression: `super` resolves to first delegate's target `ObjectVal` — looks up `self` in env, gets object declaration's `DelegateFields`, finds delegate name in self's fields; returns `NilVal` if no delegate or no self

[Session16c] interpreter.BytesVal: `[]byte` wrapper with hex encode/decode, slice, index, concatenation — `Bytes.from(str)`, `Bytes.from_hex(hex)`, `Bytes.new(size)` as namespace builtins; `.to_string()`, `.to_hex()`, `.len()`, `.slice(start, end)` as methods; index returns `IntVal`; invalid hex returns `NilVal` (builtin errors swallowed per existing convention)

[Session16c] typechecker.newNodes: `ExportStatement` unwrapped in both passes, `LetDestructureStatement` binds all names as `TypeUnknown`, `SuperExpression` returns `TypeUnknown`, `SpreadExpression` infers from inner value — Phase 0 gradual typing; no deep list element type inference

---

## Session 17 — Runtime Gap Fixes

[Session17] cli.hasFnMain.exportUnwrap: added ExportStatement type assertion before FnDecl check — `export fn main()` was invisible because hasFnMain only checked top-level FnDecl; ExportStatement wraps the FnDecl
[Session17] lexer.readString.escapeSequences: rewrote readString from substring slicing to byte-append loop — processes `\"`, `\\`, `\n`, `\t`, `\r`; unknown escapes keep backslash+char verbatim for forward compatibility; zero new imports
[Session17] interpreter.builtinVal.panicOnError: changed `return &NilVal{}` to `panic("runtime error: " + err.Error())` at 3 call sites — evalCall, pipeline sink, callTransformFn; consistent with existing convention (index-out-of-bounds, effect-not-found, etc.)
[Session17] interpreter.resolveFieldOnDelegate: recursive method with cycle protection via visited map — replaces inline single-level loop in evalFieldAccess; checks fields, impl methods, then recurses into delegate's own delegates; BundleItem->DiscountedProduct->Product now works

---

## Deferred Features (Tier 4 — Phase 2+)

These were identified in the Session 16 spec gap audit but deferred as multi-session efforts:

- **Blueprint (generics)**: `BLUEPRINT` token exists in lexer, not parsed. Requires type parameter system, instantiation, monomorphization or type erasure. (Spec §11.1)
- **Row polymorphism for effects**: Effects are `[]string`, no type variables. Requires effect row variables, unification, polymorphic effect inference. (Spec §8.1)
- **Structured concurrency (task_group / await)**: Not lexed or parsed. Requires new tokens, AST nodes, task scheduler with cancellation propagation. (Spec §3.3)
- **gRPC service variant**: `service Foo : grpc { ... }` syntactically recognized but no codegen. Requires proto3 emission, gRPC server stubs, streaming. (Spec §7.1)
- **Stream type + windowing + merge + back-pressure**: Pipelines are eager list transforms. Requires lazy stream abstraction, windowing operators, merge combinator, bounded buffers. (Spec §5.2-5.3)
- **Missing stdlib effect providers**: HTTP, LLM, IO, Stream, Spawn, Metric, Clock recognized as labels but unimplemented. Each is a medium-effort provider. (Spec §4.2)

## Session 18 — Language Completeness, Developer Credibility, Go Interop

[Session18] parser.WhileExpression: `while` parsed as prefix expression with condition + block body — mirrors ForInExpression pattern; WHILE token already existed in lexer

[Session18] interpreter.applyCallback: shared helper for invoking FunctionVal/BuiltinVal with args — used by map/filter/reduce/find; same closure-over-interpreter pattern as actor ask

[Session18] interpreter.MapVal: ordered map with string keys + insertion-order tracking via Order slice — matches JSON semantics; avoids value hashing complexity; Phase 2 can add generic keys

[Session18] interpreter.MapVal.methods: methods dispatched via field access switch (get/set/has/delete/keys/values/entries/size) — follows BytesVal pattern; size is a property not a method call

[Session18] interpreter.env: `env("KEY")` returns StringVal if set, NilVal if not — uses os.LookupEnv to distinguish empty-string from unset; works with ?? operator for defaults

[Session18] Go interop strategy: No new FFI infrastructure. The existing EffectProvider pattern IS the Go interop mechanism — JSON, Crypto, Time, Log, DB are all Go stdlib wrappers already. Adding more providers follows the exact same pattern. `yoru build` generates Go code with embedded interpreter. Future phases can consider `import "go:..."` syntax.

## Session 19 — Tier A: Silent Error Fixes

[Session19] interpreter.makeErrResult: new helper constructs `EnumVal{Result, Err, error: ObjectVal{kind, message}}` — reuses existing Result enum and `?`/`??` operators rather than inventing a new ErrVal type; "kind" is a stable string for pattern-matching at the call site

[Session19] interpreter.evalIntInfix: `/` and `%` by zero now return `Result.Err{div_by_zero}` instead of `NilVal` — silent nil masked downstream bugs; Result.Err participates in `?` propagation and `??` fallback

[Session19] interpreter.evalFloatInfix: float `/` by zero also returns Result.Err — previously produced ±Inf/NaN which corrupted later arithmetic

[Session19] interpreter.evalPostfix `?`: passes plain (non-Result) values through unchanged — enables `(a / b)?` to work whether the divisor was zero (propagates Err) or not (passes Int through); the old "panic if not a Result" was too restrictive

[Session19] interpreter.AskTimeout: extracted hardcoded `5 * time.Second` to package-level var so tests can override — default unchanged; tests use `t.Cleanup` to restore

[Session19] interpreter.evalActorAskFromAST: timeout now returns `Result.Err{ask_timeout}` instead of `NilVal` — callers can distinguish "actor explicitly replied nil" from "actor never replied"

[Session19] interpreter.evalIndex: list/string/bytes out-of-bounds returns `Result.Err{index_out_of_bounds}` instead of `panic(...)` — Go panics were uncatchable from Yoru code (only via supervisor); Result.Err is a proper value the program can pattern-match

[Session19] supervisor_test.makeCrashableCounterDecl: crash mechanism switched from `[][0]` (no longer panics) to `for _ in 0 {}` — different panic site for the same supervisor-recovery test coverage

## Session 19 — Tier B: Per-Instance Effect Maps (Concurrency Safety)

[Session19] interpreter.runtimeEffects: moved from package-level `var` to `Interpreter.runtimeEffects map[string]bool` field — package-level mutation by `effect Foo {...}` declarations raced under concurrent EvalSource calls (e.g., per-HTTP-request interpreters)

[Session19] typechecker.knownEffects: same fix applied to typechecker `Checker.knownEffects` field — typechecker also mutated a package-level map when it saw `EffectDecl`; race detector flagged this independently from the interpreter race

[Session19] interpreter.defaultRuntimeEffects + typechecker.defaultKnownEffects: factory functions returning fresh maps so each `New*` call gets its own copy — preserves the constant-by-default semantics while making mutation instance-scoped

[Session19] Child interpreters (actor.evalReceive, partition workers, CallFunctionWithValues): inherit parent's `runtimeEffects` map by reference — reads are safe concurrently (the parent finishes registration before forking), and we want children to see custom effects registered in their parent's source

## Session 19 — Tier C: Effect Resolve Cache

[Session19] interpreter.EffectStack.cache: added `cache map[string]Value` rebuilt eagerly on Push/Pop — Resolve is the hot path (every effect call inside pipelines/tools/services), Push/Pop happens once per `handle()` boundary; amortized win is large

[Session19] interpreter.EffectStack.rebuildCache: reuses existing map via `clear()` instead of `make()` — eliminates per-Push/Pop heap allocation; bench shows Push/Pop allocs back to baseline (4 allocs from caller code, 0 from rebuild)

[Session19] Eager rebuild vs lazy memoize: chose eager because lazy populate during Resolve would race when multiple actor goroutines share an EffectStack — eager rebuild happens single-threaded on the main eval path, leaving Resolve as a pure read (no map writes, concurrent-safe)

[Session19] Bench results: deep-stack Resolve 10.45 → 5.97 ns/op (1.75x faster); miss-path Resolve 7.71 ns/op (single map lookup); Push+Resolve+Pop cycle 102.8 → 163.8 ns/op (acceptable — Push/Pop is amortized over many Resolves)

## Session 19 — Tier D: break / continue

[Session19] lexer.BREAK + CONTINUE: added two new keyword tokens — needed because the existing identifier-based path would silently bind `break` as an undefined name and return NilVal at runtime (the very kind of silent bug Tier A addressed)

[Session19] parser.BreakStatement / ContinueStatement: simple statement-level AST nodes; parseStatement leaves curToken AT the keyword (not past it) so parseBlockExpressionBody's nextToken() advances correctly — this matches the convention used by other statement parsers (parseExpressionStatement, parseReturnStatement)

[Session19] interpreter.BreakSignal / ContinueSignal: unwinding Value types parallel to ReturnSignal — chosen over a panic/recover approach so that ordinary defer logic in actor.run() doesn't see them as crashes; evalBlock propagates them up identically to ReturnSignal

[Session19] interpreter.evalWhile / evalForIn: catch the signals; BreakSignal converts to NilVal{} (the loop's "natural" end value), ContinueSignal triggers the next iteration

[Session19] interpreter.callFunction: panics with "'break' outside loop" / "'continue' outside loop" when a signal escapes a function body — matches the convention from `?` and effect-not-installed runtime errors

## Session 19 — Tier E: Match Guards

[Session19] parser.MatchArm.Guard: optional Expression field; parser consumes optional `if cond` between pattern and `=>` — keeps the AST shape backward-compatible (Guard==nil for old code)

[Session19] interpreter.evalMatch: evaluates guard with bindings in scope; on false, restores env and continues to next arm — matches Rust/ML semantics and prevents accidental scope leakage when a guard fails

[Session19] interpreter.matchPattern (identifier kind): bare lowercase identifiers now bind the whole subject; uppercase identifiers still resolve to enum variants — needed to support `match n { x if x > 0 => ... }`; chose ASCII-first-letter dispatch because it matches Yoru's existing Type/value naming convention without requiring a separate keyword

## Session 19 — Tier F: Agent-Actor Bridge

[Session19] interpreter.llmClient + SetLLMClient: per-Interpreter LLMClient field — injected by the CLI/host or by tests using MockLLMClient; no global default keeps per-request isolation

[Session19] interpreter.spawnAgent: builds an `agent.Agent` and runs it in a goroutine reading from an ActorMessage mailbox — reuses ActorRef so callers can hold an opaque handle whether the spawned thing is an actor or agent

[Session19] Reused ActorMessage envelope: chat messages set Method="chat" and Args["prompt"] — avoids inventing a parallel message type; keeps mailbox dispatch unified

[Session19] interpreter.evalAgentChat: synchronous like .ask, bounded by AskTimeout; agent errors and timeouts return Result.Err{kind: "agent_error"|"chat_timeout"|"llm_not_configured"} which composes with the ?? operator from Tier A

[Session19] Tool registry construction: each agent gets its own `tool.Registry` populated from `interp.GetToolSchema(name)` + `interp.InvokeToolJSON(name, json)` — reuses the existing JSON bridge so agents see exactly the same tool behavior MCP clients do

[Session19] typechecker.collectDeclarations: AgentDecl now seeds c.globalActors with a minimal ActorType — lets `spawn AgentName()` pass type checking; full agent-vs-actor typing deferred (agent message protocol is still Chat-only)

## Session 19 — Tier G: HTTP Effect Provider

[Session19] stdlib.HTTPProvider: GET/POST via net/http; Response is an ObjectVal{TypeName:"Response", Fields:{status, headers, body}} — headers exposed as a MapVal so Yoru can iterate them; multi-value headers joined with ", " to match Go's http.Header.Get semantics

[Session19] HTTP error path: bad URL, timeout, connection refused all collapse to Result.Err{kind:"http_request_failed"} — single recovery shape lets callers use ?? without distinguishing transport-layer failure modes; client error responses (4xx, 5xx) still surface as a normal Response so app logic can branch on status

[Session19] HTTPProvider.Client: exposed as a struct field so tests can shorten the timeout (50ms in the timeout test) and production can plug a custom transport (proxies, TLS config); NewHTTPProvider() supplies a 30s-timeout default

[Session19] typechecker.checkMatch: now binds bare-lowercase identifier patterns (mirrors interpreter Tier E change) and evaluates guard expressions — caught when writing the HTTP showcase, which used `match resp { r => r.status }` and tripped over "undefined variable r"

## Session 19 — Tier H: Tool Capability Enforcement

[Session19] interpreter.capabilityStack: per-Interpreter slice of granted capability names; `with_capability(name, fn)` builtin pushes the name, runs fn, pops in a defer — defer ensures stack stays balanced even if fn panics or returns ReturnSignal

[Session19] interpreter.evalToolRun: capability check happens AFTER decl lookup but BEFORE building the input — denying tools at the gate avoids any side-effects (especially future ones once input default exprs can themselves call tools)

[Session19] Result.Err{kind:"capability_denied"} composes with `??` and match — same shape as div_by_zero, ask_timeout, http_request_failed from earlier tiers; users have a single error-handling vocabulary

[Session19] Why a builtin function instead of a `with_capability { ... }` block: avoids adding parser surface; lambdas already exist; `with_capability(name, fn() => ...)` is idiomatic Yoru — the same approach that effect handlers use via `handle(E) { using: x } in { ... }` could be added later if the lambda form proves clunky

## Session 19 — OpenRouter Client + Real-World End-to-End

[Session19] agent.OpenRouterClient: translates Yoru's Anthropic-style CompletionRequest/Response to OpenAI's chat-completions format — one user message with multiple tool_result blocks expands to N `role=tool` messages (OpenAI requires one per tool_call_id); finish_reason mapped to Yoru/Anthropic stop_reason vocabulary

[Session19] cmd/yoru.installLLMClient: env-var-driven client selection — OPENROUTER_API_KEY wins over ANTHROPIC_API_KEY since OpenRouter is multi-provider; neither set means agents return Result.Err{llm_not_configured} (graceful fallback, not a startup error)

[Session19] interpreter.ChatTimeout: separated from AskTimeout because LLM round-trips run 30s–120s while actor asks should fail fast at 5s — same vocabulary (Result.Err{chat_timeout}), different bound

[Session19] stdlib.HTTPProvider.UserAgent + DefaultUserAgent: needed because Wikimedia (and other APIs) reject Go's default `Go-http-client/1.1` with 403; default is `yoru/0.1` with attribution URL; struct field is exposed so production code can override

[Session19] Child interpreter propagation: llmClient and capabilityStack now copied alongside effectStack and runtimeEffects when forking child interpreters (actor.evalReceive, partition workers, CallFunctionWithValues, applyCallback FunctionVal branch) — without this, service handlers spawn an agent that has no LLM client and chat() silently returns NilVal; caught while building examples/realworld/agent_service.yr

[Session19] examples/realworld/: travel_briefing.yr exercises spawn+chat+capability gating in a 3-scenario single-process flow; agent_service.yr is the production shape — REST endpoint per request, each request spawns an isolated agent, /admin routes wrap in with_capability for privileged tools

## Session 19 — MCP Server + Multi-Agent

[Session19] cmd/yoru.escapeBackticks: codegen now turns each literal backtick in user source into `+"\`"+` so the embedded Go raw-string literal stays valid — was a latent bug since the MCP/HTTP build targets shipped; surfaced when realworld/research_mcp.yr documentation included a markdown-style backtick reference to the `yoru build` command

[Session19] examples/realworld/research_mcp.yr: minimal MCP server with auto-generated JSON Schema for two HTTP-effect tools (Wikipedia, FX); verified end-to-end with raw JSON-RPC: initialize returns proper serverInfo, tools/list returns schemas, tools/call invokes the tool and returns the actual upstream response

[Session19] examples/realworld/multi_agent.yr: 4-agent pipeline (HistoryAgent → FinanceAgent → SynthesizerAgent → CriticAgent) coordinated from main(); each agent is sized to a narrow concern with a deliberately small tool surface — tool selection becomes deterministic because the agent literally cannot reach for a tool it does not own; the SynthesizerAgent + CriticAgent stages prove zero-tool agents work (their job is pure composition / judgment over prior outputs)

[Session19] Multi-agent sequencing strategy: main() drives the pipeline synchronously. True fan-out parallelism would require futures/channels at the Yoru level (deferred); for the typical pattern of "ask N specialists, then synthesize", sequential chats are within the same order of latency as parallel because LLM call time dominates and OpenRouter rate-limits per key anyway

## Session 19 — Supervised Agent Trees

[Session19] interpreter.ChildSpec: added AgentDecl field alongside ActorDecl — exactly one is set per child; the supervisor branches on whichever is non-nil. Kept the Args field even for agents (unused today) so the spec shape stays uniform if we later add agent-time configuration

[Session19] interpreter.Supervisor.spawnChild: extracted from Start/restartChild/AddChild so the spawn-path is in one place — supports both spawnSupervisedActor and the new spawnSupervisedAgent

[Session19] interpreter.runAgent: added panic recovery via defer; on panic it closes the done channel (so Stop() and restart logic still work) and forwards the reason string to onCrash if a supervisor is attached. Without a supervisor (the spawnAgent default path) it just exits cleanly — same behavior as before, no surprise for non-supervised users

[Session19] interpreter.spawnSupervisedAgent: thin wrapper around spawnAgentWithCrash that downcasts to *ActorRef (the underlying value type agents and actors share). Returns nil if the LLM client is absent (caller must have wired it before bringing the supervisor up)

[Session19] supervise_agents builtin: signature is `(names: [String], strategy: String, max_restarts: Int, window_seconds: Int) -> Map`. Chose strings for strategy/names rather than enum values because the name-list comes from user code at runtime and the enum syntax would need a parser extension; strategy is validated against three strings ("one_for_one", "one_for_all", "rest_for_one") with a clear error on typo

[Session19] Test_SupervisedAgent_RestartsAfterCrash: uses a panickyClient (LLMClient that panics on the N-th call) to prove the supervisor catches the panic and swaps in a fresh ActorRef — without my runAgent defer/recover the goroutine would die silently and no restart would happen

## Session 20 — GAPS.md Tier 1 (ergonomic gaps)

[Session20] interpreter.range: extended the builtin to accept `(lo, hi)` in addition to `(n)`. Single-arg keeps `(0, n)` semantics; two-arg returns `[lo..hi-1]`. Negative-or-equal `hi <= lo` yields an empty list rather than erroring — matches Python's `range` ergonomics and avoids forcing callers to pre-check

[Session20] parser.parseIfExpression: added an `else if` shortcut that wraps the chained `IfExpression` in a single-statement `BlockExpression`. Chose to wrap rather than introduce a new AST node so the rest of the type-checker / interpreter sees the same shape it always did (Alternative is always `*BlockExpression`). The chained if itself is recursive, so arbitrary `else if … else if … else` chains fall out for free

[Session20] parser.parseImplDecl: made the `for Protocol` clause optional. When omitted, `Protocol=""` and `Target=<first IDENT>`. The interpreter's `resolveImplMethod` already keyed off `impl.Target` only, so no interpreter change was needed — methods attach to the type the moment the parser stores them. Plain `impl Type {…}` blocks are the natural shape for type-local helpers; protocols stay for cross-type polymorphism

[Session20] parser/ast.MatchPattern: added `ObjectFields []ObjectFieldPattern` plus a new `Kind = "object_destructure"`. `ObjectFieldPattern.Subpattern == nil` is the shorthand (`{ x }`) that binds the field to a same-named variable. Non-nil Subpattern is a recursive match — gives literal-equality (`{ x: 0 }`), rebind (`{ x: a }`), and (eventually) nested patterns. Kept the existing positional `Bindings` field for enum-variant destructure so old patterns still work

[Session20] parser.parseBlockExpression: split into block-vs-object-literal at the LBRACE prefix. Disambiguation rule: after `{`, if curToken is IDENT and peekToken is COLON, it's a bare ObjectLiteral; otherwise a BlockExpression. `{}` stays a block. Chose single-token-peek disambiguation (no lexer rewind) because the syntax happens to make IDENT-COLON uniquely identify object literals — a block statement starting with `IDENT :` is not currently valid syntax

[Session20] interpreter.evalObjectLiteral: bare literals get `TypeName="Object"` to match what `JSON.decode` returns. Same rule applied in `typechecker.checkObjectLiteral` so the type of `{ k: v }` is `BuiltinType{Name:"Object"}` — keeps the bare form interchangeable with decoded JSON anywhere downstream

[Session20] interpreter.Map.of: added a single-`ObjectVal` overload that copies fields into a new `MapVal`. Kept the varargs `(k, v, k, v, …)` form working unchanged. The overload check is `len(args)==1 && args[0] is *ObjectVal` — anything else falls through to the varargs path, so `Map.of("k", "v")` still works and `Map.of(123)` still errors

[Session20] tests: added `evalRuntimeError` helper alongside the existing `evalError`. Builtin argument-count failures panic via `evalCall`'s "runtime error: ..." path; the existing helper only catches errors that the interpreter *returns* (parse / type / declaration validation). Without the panic-recovering sibling, arity guards on new builtins can't be tested

## Session 20 — GAPS.md Tier 2 (semantic asymmetries)

[Session20] interpreter.Map.set/delete: switched from mutate-in-place
returning nil to building a new MapVal. Original is untouched. Aligns
with the "values not references" framing in the language tour and
eliminates a real cross-actor corruption vector (a Map shared between
actors couldn't be mutated by one without surprising the other).
Updated brainfuck.yr and pubsub_bus.yr to capture the result via
`mut x = ...; x = x.set(...)`. The "for the cost of one line" pattern
is the same shape every immutable-collection language uses.

[Session20] interpreter.evalToolSchema: changed the JSON shape emitted
by Yoru-visible `Tool.schema()` to use `inputSchema` (MCP camelCase)
instead of `input_schema` (Anthropic snake). The Anthropic API client
still serializes `tool.ToolSchema` with the snake form via `ToJSON()`;
added `ToMCPJSON()` for the user-visible path. Reasoning: the most
common consumer of `Tool.schema()` from Yoru code is going to be
hand-rolled MCP-server logic; matching the wire format means the output
can be passed through verbatim.

[Session20] interpreter.spawnAgentWithCrash + spawnDeadAgent: when no
LLMClient is installed, `spawn AgentName()` now returns a dead-config
ActorRef whose goroutine replies `Result.Err{llm_not_configured}` to
every chat. Previous behavior: spawn itself returned the Result.Err,
which forced callers into an awkward `match spawn { Err => ...; ref => match ref.chat... }`.
The single-match-at-chat-site shape matches how regular `spawn ActorName()`
already works (always returns an ActorRef) and is the form every
documented example uses.

[Session20] .ask symmetric Result return: initially marked the
asymmetric shape as "won't fix" after audit found 50+ call sites
depending on it. User pushed back — the consistency win (matching
`HTTP.get` / `DB.query_one` / `JSON.decode(...,T)`) and the future
direction (structured Result types for typed payloads) made it worth
the migration. Reversed the decision and wrapped: `.ask` now returns
`Result.Ok(reply)` on success and `Result.Err{ask_timeout}` on timeout.
Special case: if the receive body itself returns a `Result`, the value
is passed through without double-wrapping — so an actor that surfaces
its own errors via `Result.Err` looks the same to the caller as a
timeout.

[Session20] interpreter.MakeOkResult: added an exported helper paired
with the existing `MakeErrResult`, so any provider that wants to emit
a symmetric Result has a single canonical constructor.

[Session20] .ask migration: updated ~17 call sites across `examples/`
(counter, queue, pubsub, worker_pool, etl_pipeline, circuit_breaker,
comparison, webhook_ingress, pubsub_bus, streaming_pipeline, queue_worker,
realworld/event_driven, plus four event_driven/*_consumer.yr files) and
`interpreter/showcase_test.go`, `interpreter/interpreter_test.go`,
`interpreter/error_handling_test.go`, `cmd/yoru/cli_test.go`. Two
idioms used: `actor.ask(M) ?? default` at top-level, and `actor.ask(M)?`
inside functions that return Result. Match-on-Ok/Err was used where
both arms needed distinct handling.

[Session20] stdlib.JSONProvider.decode: added two-arg form
`JSON.decode(json, "TypeName")` that looks up the named object decl
via the new `Interpreter.GetObjectFields(typeName)` accessor, validates
that every declared field is present in the JSON, and re-tags the
returned ObjectVal's TypeName. Surfaces failure as Result.Err with
`kind: "json_decode_failed"`. The annotation form
`let x: T = JSON.decode(body)` still doesn't coerce — that would
require typechecker→interpreter wiring of let-bind type annotations
into runtime coercion, which is a Tier 3 item. The explicit two-arg
form gives users the validation they want today.

[Session20] JSONProvider now holds an optional `*interpreter.Interpreter`
reference, set by `stdlib.InstallAll`. The provider can lookup user
object declarations via the interpreter handle. Other providers can
adopt the same pattern when they need declaration lookup; existing
providers that don't (Crypto, Time, Log, HTTP) are unchanged.

[Session20] interpreter.MakeErrResult: exported alias for the internal
`makeErrResult` so stdlib providers can construct Result.Err shapes
without re-implementing the EnumVal/ObjectVal layout. Internal callers
still use the unexported name.

## Session 20 — GAPS.md Tier 3 (service middleware, partial)

[Session20] parser.MiddlewareRef: replaced `Middlewares []string` with
`Middlewares []MiddlewareRef{Name, Method, Args}`. Args are raw
`Expression` nodes; the server evaluates them with the interpreter at
server construction time. The bare form (`Logger`) becomes
`MiddlewareRef{Name: "Logger", Method: "", Args: nil}` — back-compat.

[Session20] parser.parseMiddleware: read optional `.method(...)` suffix
after the leading IDENT. Args reuse the standard expression parser
(LOWEST precedence) so any Yoru expression is allowed — strings, ints,
lists, even fns. This means `RateLimit.per_key(100, fn(req) => req.headers.get("X-Tenant"))`
parses correctly without further parser work.

[Session20] service.RegisterMiddleware/UnregisterMiddleware: added a
process-level registry for user-defined middleware factories. Locked
with sync.RWMutex (registration is rare, lookup is per-route). User
factories override built-ins of the same name — lets applications swap
the stock Logger for an OTel-aware one without forking the runtime.

[Session20] service.buildCORSMiddleware: implements three forms behind
one switch — bare `CORS` (defaults to `*`), `CORS.allow_origin(s)`
(one origin), `CORS.allow_origins([s1, s2])` (allow-list). Used as the
proof-of-concept for parameterised middleware; the same shape works
for any future built-in.

[Session20] interpreter.EvalExpressionPublic: exported the unexported
`evalExpression` so the service package can evaluate middleware-config
args. Considered passing an `EvalFunc` callback type via the
service.ServiceConfig instead, but the public method is the minimal
intrusion for now.

[Session20] service.SetRequestContext + Request.context field: added a
per-request bag stored on the Go-side `http.Request` via context.WithValue
(unexported key type to prevent collisions). GoRequestToYoru
materializes the bag as a MapVal on the Yoru-side Request's `context`
field. Copy-on-write inside SetRequestContext — each call returns a
*new* bag so chained middleware writes don't alias.

[Session20] Tier 3 deferred items: JWT.verify(secret) and RateLimit.*
as middleware are *enabled* by this work but not yet implemented;
they're security-sensitive and deserve their own focused pass. The
infrastructure (parameterised refs, RegisterMiddleware, SetRequestContext)
is what's needed; the JWT/RateLimit factories can ride on top.

[Session20] service.JWTMiddleware: pure-Go HMAC-SHA256 verifier compatible
with the token shape `service/auth.yr` produces (signature is
`base64url(hex(HMAC))` not `base64url(raw HMAC)` — internal Yoru quirk).
Registered via `init() RegisterMiddleware("JWT", ...)` so any service
declaring `JWT.verify("secret")` picks it up automatically. Fails closed
on every failure path; uses constant-time signature comparison
(`hmac.Equal`). Claims surfaced as a MapVal on `req.context["jwt_claims"]`
— MapVal not ObjectVal so handlers can use the same `.get(k)` interface
as the rest of req.context.

[Session20] service.RateLimitMiddleware / RateLimitPerIPMiddleware: pure-Go
token buckets with continuous refill (computed on each Allow call rather
than a background timer). `rps(n)` is global; `per_ip(n)` shards by
X-Forwarded-For-then-RemoteAddr. Deleted the legacy
`service/middleware.go::RateLimitMiddleware` Yoru-actor bridge — it took
an `*interpreter.FunctionVal` and an interpreter handle, but the resolver
never dispatched to it, so it was dead code (the audit had flagged it).
Per-key bucketing (`RateLimit.per_key(n, key_fn)`) deferred — requires
calling back into the interpreter for each request, which is fine but
adds a measurable per-request cost we'd want to design around first.

[Session20] service.valueToJSON: added MapVal handling so handlers
returning a Map-shaped payload (e.g. `ok(claims)` from a JWT-protected
endpoint) serialize as a JSON object instead of falling through to
`v.Inspect()` (which would emit `"{k: v}"` style debug strings).

[Session20] service.SetRequestContext copy-on-write: each call returns
a *new* bag inside the request context so chained middleware don't
alias each other's writes. Tested by JWT-then-RateLimit chain
(JWT stamps claims; RateLimit doesn't care; handler reads claims) —
no aliasing-induced bugs.

## Session 20 — Tier 3 (pipeline on_error + time-unit literals)

[Session20] lexer.DURATION_LIT: new token type emitted by readNumber
when the numeric prefix is immediately followed by a recognised unit
suffix (ns/us/ms/s/m/h) and a non-identifier boundary. The
boundary guard prevents `1seconds` from being mis-lexed as `1s` +
`econds` — split happens cleanly to INT 1 + IDENT seconds. The lexer
preserves the original literal (`60s`) on the token; canonicalization
to milliseconds happens at the parser level so the lexer stays
context-free.

[Session20] parser.parseDurationLiteral: a duration literal becomes an
IntegerLiteral carrying the canonical ms count. Float prefixes are
allowed (`1.5s` → 1500). Considered introducing a DurationVal runtime
type but the only consumer today is config metadata in the pipeline DSL
— an Int makes existing arithmetic, comparison, and to_string work
without new code paths. The original literal is kept on the token for
error messages.

[Session20] parser.LeadingDotExpression + parseLeadingDotExpression:
prefix parser for DOT. Accepts `.name`, `.name()`, `.name(args...)`
with positional and named args. Picked the "tagged Policy ObjectVal"
runtime shape (`{tag, args, named}`) over type-directed dispatch
because: (a) the consumer is metadata-driven runtime code, not user
expressions; (b) it leaves the door open for proper enum inference
later without breaking what we ship today; (c) it works *now* without
needing the typechecker to know about the enum a slot expects.

[Session20] interpreter.evalLeadingDot: builds the Policy ObjectVal.
Args evaluated in source order; positional land in a ListVal,
named in a MapVal (Order preserved so debugging is deterministic).
Treating it as evaluated-on-encounter rather than lazy means
introspecting runtimes get fully-resolved values for free.

[Session20] parser.parsePipelineDecl: added `back_pressure` to the
contextual identifier set alongside `on_error` and `checkpoint`.
Previously back_pressure fell through to the default branch which
consumed tokens silently — the test would pass but the AST wouldn't
contain the stage. Now it's a first-class metadata stage.

## Session 20 — Tier 3 (DB.transaction with Yoru closures)

[Session20] interpreter.ApplyCallback: exported alias for the existing
unexported `applyCallback`. Stdlib providers that take a callback (now:
DB.transaction; future: anything else needing to invoke a Yoru fn from
Go land) call through this rather than re-implementing FunctionVal /
BuiltinVal dispatch. Same pattern as `MakeOkResult` / `MakeErrResult` —
minimal exported surface, internal callers keep using the lowercase form.

[Session20] stdlib.DBProvider.Interp + WithInterp: provider now optionally
carries an interpreter handle, mirroring JSONProvider. When non-nil,
`DB.transaction` accepts Yoru `*FunctionVal` and invokes via ApplyCallback.
When nil (rare — only happens if someone constructs `NewDBProvider(...)`
without WithInterp and bypasses stdlib.InstallAll), Yoru closures are
rejected with a clear message; BuiltinVal continues to work. Chose the
optional-handle approach over forcing it into NewDBProvider's signature
to keep back-compat with any external callers constructing the provider
manually.

[Session20] stdlib.DB.transaction Result shape: matches the symmetric
return shape adopted by `.ask` in Tier 2.5. Non-Result returns wrap as
`Result.Ok(v)`; `Result.Err(...)` from the closure rolls back and
propagates verbatim (no double-wrap); Go-side panics roll back and
surface as `Result.Err{kind: "db_transaction_panic"}` instead of as a
Go error returned from the builtin. Picked the panic-as-Err design
because Go-error returns from builtins panic the interpreter
(interpreter.go:2225 wraps them as "runtime error: ..."), which would
bubble out of the transaction as an unrecoverable failure — defeating
the whole point of declaring a transaction boundary.

[Session20] stdlib.install.go: fixed two earlier near-misses where the
JSON and DB providers were registered without their interpreter handles.
Now both call WithInterp(interp) at install time. JSON.decode typed form
and DB.transaction Yoru-closure form both depend on this wiring.

[Session20] DB.transaction panic-rollback test uses a synthetic
`panicker` builtin: the interpreter has been hardened so that Yoru
runtime errors (div-by-zero, out-of-bounds index, etc.) surface as
Result.Err rather than Go panics. The only realistic way to trigger the
panic-rollback path from a test is to plant a Go builtin that panics.
Documented in the test so future-me reading it doesn't try to rewrite
it as a "natural" Yoru panic.

## Session 20 — Tier 3 (Supervisor.new + safe ask on stopped actor)

[Session20] interpreter.SupervisorVal: new Value type wrapping
`*Supervisor` so user code holds the supervisor as a value and dispatches
methods on it like any other reference (`.start()`, `.stop()`,
`.children()`, `.add_child("Name")`). Carries the declared child names
in declaration order so .children() can rebuild the name→ref Map.
Chose to add a new type rather than reusing ObjectVal because the runtime
needs to do method dispatch on it the same way it does for MapVal /
ActorRef — typed cases in evalCall, not name lookup in Fields.

[Session20] Supervisor.new builtin: lookup order is actorDecls first,
then agentDecls. Unknown name → Result.Err{supervisor_bad_args}
("unknown actor or agent: <name>"). Picked actor-first lookup because
actor declarations are more common and the agent path requires an
LLM client; failing fast on unknown names matches how every other
supervisor primitive behaves.

[Session20] Supervisor.new does NOT auto-start. The whole reason to
choose this over supervise_agents is to control lifecycle: configure,
inspect, then start when ready. .children() returns empty before
.start() — documented invariant in supervision.md so callers don't
get confused.

[Session20] interpreter.safeMailboxSend + Done arm in evalActorAskFromAST:
`.ask` on a stopped actor previously panicked the program (send on
closed channel). Now wraps the send in recover() and surfaces a
Result.Err{actor_stopped}. The matching Done arm in the select makes
"actor crashed mid-handle" a fast Err instead of waiting for AskTimeout.
Two failure modes: actor_stopped (mailbox closed before send, or Done
closed while waiting) vs ask_timeout (actor alive but slow).

[Session20] Test_ActorAsk_Timeout_ReturnsErrResult rewrite: pre-existing
test used `Time.sleep(500)` to simulate a slow receive, but `evalOK`
creates a fresh interpreter without stdlib providers, so Time was
unbound and the receive crashed through the panic-recover path
(closing Done). With the new Done arm, that crash now reports as
actor_stopped — semantically more accurate but breaks the test. Fixed
by rewriting to use a `while true` busy loop so it actually tests the
timeout path without needing stdlib.

## Session 20 — Tier 3 wrap-up (let-coercion, transport host, mcp auth args)

[Session20] interpreter.maybeCoerceByLetAnnotation: at LetStatement
evaluation, if TypeExpr matches a declared object decl AND the RHS
produced a generic ObjectVal (TypeName="Object"), validate required
fields and re-tag. Three guard rails:

  - No annotation → return val unchanged
  - Annotation doesn't match any decl → return val unchanged (could be
    a primitive alias, forward ref, or typo the typechecker will catch)
  - RHS already has a non-"Object" TypeName → leave the existing tag

This makes `let u: User = JSON.decode(req.body)` work the same as
`JSON.decode(req.body, "User")` — the natural Yoru shape now matches
the explicit-arg shape we added in Tier 2.

[Session20] parser.parseServiceDecl transport: rewrote the transport
arg loop from a single hard-coded "port" lookup to a named-arg loop
that recognises `port:` and `host:` in any order, with the rest
silently ignored. ServiceDecl gained a `Host string` field; empty
means bind all interfaces (the historical default).

[Session20] service.Server.ListenAndServe: changed bind address from
`":{port}"` to `"{host}:{port}"`. Empty host stays semantically
equivalent to the old behaviour (Go's net package treats empty host
as INADDR_ANY).

[Session20] parser.parseMCPDecl auth: added optional `.name(args...)`
suffix to the auth-mode parser. Args land in `MCPDecl.AuthArgs` as
`[]CallArg`, supporting both positional and named arguments. Bare
label form (`auth: .api_key`) keeps AuthArgs nil — preserves the
existing AST contract for any caller that only checks the Auth string.

## Session 20 — Tier 4 (.chat symmetry + USAGE.md deprecation)

[Session20] interpreter.evalAgentChat: wraps success in Result.Ok to
match the .ask symmetry adopted in Tier 2.5. Same passthrough rule: if
the agent itself surfaced a Result (e.g. agent_error or
llm_not_configured from a dead-config ref) it passes through without
double-wrapping. Was overlooked during Tier 2.5; the audit-after-Tier-3
caught the inconsistency.

[Session20] .chat migration: updated ~16 call sites across
examples/event_driven/*_consumer.yr, examples/realworld/multi_agent.yr,
supervised_team.yr, travel_briefing.yr, event_driven.yr,
agent_service.yr, examples/showcase/agent_chat.yr, plus three
interpreter tests in agent_bridge_test.go and supervised_agent_test.go.
Two idioms: `?? "fallback"` for top-level call sites that need a bare
String, `match Ok(text) Err(e)` for sites that need to distinguish
arms. The wider implication: `.ask`, `.chat`, `HTTP.get`,
`DB.query_one`, `DB.transaction`, `JSON.decode(body, "T")`,
`Supervisor.start`, all return `Result` — no asymmetric surfaces left
in the user-facing API.

[Session20] docs/USAGE.md deprecation: replaced the 482-line dense
reference with a 35-line pointer page mapping old sections to their
new book locations. The compounding cost of dual-maintaining was
exactly what produced the original audit findings; cutting it off at
the source prevents regression. Pre-book references in introduction.md
and tour/errors-and-result.md cleaned up; the error-kind table moved
from "see USAGE.md" to inlined-in-book with the new kinds added
(actor_stopped, json_decode_failed, db_transaction_panic,
supervisor_bad_args, supervisor_start_failed).

## Session 20 — Tier 4 Pass 1 (first-class Tool values)

[Session20] interpreter.ToolVal: new Value type wrapping
`{Name string, interp *Interpreter}`. Picked the name+interp shape over
storing `*parser.ToolDecl` directly so the value stays small and the
look-through-the-registry pattern matches how SupervisorVal references
its underlying *Supervisor. Equality is name-based (`v.Name == other.Name`),
not pointer identity — lets ` Map.of("a", Foo).get("a") == Foo` work.

[Session20] interpreter.evalIdentifier: when a bare identifier matches a
tool decl, returns *ToolVal instead of falling through to NilVal. Order
matters: env lookup wins first (so `let Search = "something"` shadows
the tool — same precedence rule that already applies to other identifier
resolution). Tools come BEFORE enums and pipelines because the use case
of holding a tool as a value is the more common one we expect.

[Session20] interpreter ToolVal method dispatch: lives in the field-
access switch in evalCall alongside MapVal and SupervisorVal. Each
method returns a `*BuiltinVal` (Yoru's callable Value shape). `.run()`
dispatches to evalToolRunFromValues which takes pre-evaluated positional
args; the original evalToolRun special-form path (named CallArgs)
stays for back-compat with `Foo.run(named: arg)` syntax. Trade-off:
named-arg dispatch is preserved through the special-form path but lost
through the value path — most call sites still use the bare form.

[Session20] interpreter.evalToolInputSchema: returns just the
inputSchema portion as JSON, without the surrounding {name, description,
inputSchema} envelope. Pairs with the existing evalToolSchema which
returns the full envelope. Lets callers introspect input shape
independently of metadata — useful for building runtime validators or
form generators.

[Session20] Tier 4 Pass 2 (output block / output schemas) deferred to
its own session — Pass 1 deliberately scoped to just the value plumbing
so the schema upgrade can ride on top cleanly. ToolVal now has the
method-dispatch hook (.output_schema() will land alongside output { ... }
parsing).

## Session 20 — Tier 4 Pass 2 (Tool output { ... } block + LLM-side schemas)

[Session20] parser.ToolDecl.Outputs: added `Outputs []Field` alongside
the existing `OutputType string`. Two parser dispatch paths on the
`output` keyword: peek `{` → block form (Outputs populated), peek `:` →
type-expression form (OutputType populated). Either-or, not both.
Existing `output: Type` callers untouched.

[Session20] interpreter.validateToolOutput: runtime hook after the run
body returns. When Outputs is non-empty: pass-through Result.Err (the
tool surfaced its own failure); unwrap Result.Ok(v) so the validator
sees v directly; require result is an ObjectVal with all declared
fields; re-tag TypeName as "<ToolName>.Output". Missing field →
Result.Err{kind: "tool_output_invalid"}. Type expression form is a
no-op pass-through to preserve back-compat for the dozens of existing
tools.

[Session20] tool.InputSchema + tool.OutputSchema kept as distinct types.
First instinct was to extract a shared ObjectSchema and have both
slots reference it; user pushed back ("having the same schema for both
could create future conflicts"). They're right — inputs and outputs
play different roles in a tool contract and will evolve independently
(inputs may grow Examples for few-shot prompting, outputs may grow
Streaming flags, etc.). Cost of duplication today is ~5 lines; benefit
is permanent: the typechecker enforces "don't pass an output schema
where an input schema was expected."

[Session20] mcp.ToolDefinition.OutputSchema: MCP wire layer mirrors the
tool/ layer split — `OutputSchema *OutputSchema` on the wire
ToolDefinition with `omitempty`, populated from schema.OutputSchema in
schemaToToolDef. Verified live via stdio MCP smoke: tools/list emits
both inputSchema and outputSchema; the LLM sees the full contract.

[Session20] interpreter ToolVal `.output_schema()`: method dispatch hook
returns the schema as JSON String, or NilVal when no output block is
declared. Distinguishes "no structured output" from "schema generation
failed" — the nil-vs-error distinction matters for callers building
schema-aware tooling on top.

[Session20] schemaToToolDef refactor: extracted the
PropertySchema→map[string]interface{} conversion to propsToMCP so it
works for both input and output schemas without duplicating the
flattening logic. The MCP spec treats each property as an arbitrary
JSON-Schema fragment, so we still emit the loose interface map there
even though our internal model is typed.

## Session 20 — Tier 4 Pass 3 (Agent output { ... } block + auto-retry)

[Session20] agent.AgentConfig.OutputSchema + RetryInvalidOutput: schema
lives on the same struct the reasoning loop already consumed, so
adding validation didn't require plumbing a new parameter through
every call site. RetryInvalidOutput defaults to 2 when a schema is
declared (1 attempt + 2 retries = 3 total LLM calls before giving
up); 0-with-schema is the default-default rather than "no retries",
because the realistic failure mode is "model forgot the JSON
contract on first turn" — one retry isn't enough.

[Session20] augmentSystemPromptWithSchema: the schema is appended to
the system prompt as raw JSON plus a "respond with ONLY valid JSON"
instruction. Deliberately provider-agnostic — works on any model
without relying on OpenAI `response_format` or Anthropic forced-tool
shenanigans. Native structured-output paths can layer on later
without ripping out the fallback.

[Session20] validateAgainstSchema: presence-checking only, not
type-checking. JSON's int-vs-float distinction is too fuzzy to enforce
at the wire layer (the model returning `0.9` vs `0.90000001` shouldn't
fail), and the cross-agent contract really only cares "did the field
arrive?" Strict per-field typing can ship in a later pass if real
drift bugs show up. Fenced JSON (```json ... ```) is stripped because
several providers wrap structured replies in fences "for readability"
no matter how loudly the system prompt forbids it.

[Session20] runAgent signature grew agentName + outputs: needed both
to re-tag the parsed JSON as `<AgentName>.Output` so handlers can
pattern-match on the type. Alternative was carrying these via a
struct on the Agent itself, but the agent layer should not know
about Yoru AST types — keeping the projection at the interpreter
boundary preserves the layering.

[Session20] jsonToOutputObject + jsonValueToYoruValue: minimal JSON→Yoru
recursive walker. Numbers become FloatVal when fractional, IntVal
otherwise — matches what JSON.decode does elsewhere in the
interpreter. Nested objects produce untagged ObjectVal (TypeName: "")
because nested types aren't declared in the output block today;
declared nested types is a future enhancement that would slot in
here.

[Session20] agent_output_invalid error kind: distinct from agent_error.
Callers need to differentiate "the model is up but produces garbage"
(retry with a different prompt, or escalate to a human) from "the
model is down / over budget" (back off, try later). Same reason
`llm_not_configured` is its own kind.

## Session 21 — Tool schema fidelity (objects + tagged enums)

[Session21] tool.TypeResolver: optional interface threaded into
FromASTWithResolver (FromAST stays as the nil-resolver entry point).
Schema generator previously fell through any non-primitive type to
`{type: "string"}`, which silently misinformed the LLM about object
fields and made tagged-union inputs unrepresentable. Resolver path
lowers object decls to nested `properties`/`required`, lowers
unit-only enums to `{type: "string", enum: [...]}`, and lowers
enums-with-payloads to `anyOf` of variant objects.

[Session21] tool.DiscriminatorField = "kind": Yoru-wide convention for
the JSON tag in tagged-union variant objects. Other candidates were
"tag" (serde idiom), "op" (llm_tools-specific), "type" (collides
with JSON Schema's own `type` keyword). Picked "kind" once at the
language level so users never configure it per enum — fewer knobs,
easier model prompting, k8s-style discoverable. Per-enum override
via annotation deferred until a real use case shows up.

[Session21] interpTypeResolver + enumDeclAdapter + enumVariantAdapter:
new adapters in interpreter.go bridge parser.ObjectDecl / EnumDecl to
the tool package's interfaces. Kept in interpreter.go alongside the
existing fieldAdapter rather than a new file — they're a coherent
group of "tool package's view of the interpreter's type tables."

[Session21] Interpreter.jsonValueToAST became a method (was a free
function) and now takes a typeExpr so it can drive enum/object
reconstruction. JSON `{kind: "FuzzyReplace", ...}` arriving for a
PatchOp-typed field becomes a CallExpression
`PatchOp.FuzzyReplace(old_text: ..., new_text: ...)` rather than nil
(which used to silently drop the call arg). Untyped JSON objects
still fall through to anonymous ObjectLiteral matching JSON.decode.

[Session21] Unit-variant short form: when the LLM sends a bare string
for an enum field whose declared variants are all unit, the bridge
accepts it (matches the `{type:"string", enum:[...]}` schema). For
mixed enums, the model must send `{kind: "..."}` because individual
unit variants in mixed enums still lower to anyOf branches.

[Session21] validateArgType is now type-aware (lists, objects, enums)
and runs before AST construction. Missing `kind`, unknown variant,
and missing required field all become "type mismatch for 'X': ..."
errors at the tool invocation boundary — caller never sees a
dropped-arg silent failure.

## Session 22 — FS + Path stdlib providers (native, no shell-out)

[Session22] stdlib.FSProvider + PathProvider split across two files:
FS owns IO, Path owns pure manipulation. Two providers because non-IO
code can compose paths without taking the FS dependency, and because
the sandbox primitive (Path.is_within) lives next to the abs/symlink
machinery it relies on. Effect names "FS" and "Path" added to
defaultRuntimeEffects so `FS.read(...)` resolves at the identifier
layer without requiring an `effect [FS]` annotation at top level.

[Session22] FS.write is always atomic (sibling tempfile + rename) and
always creates parent dirs. Non-atomic or non-creating modes were not
added because every consumer the author can imagine wants both — and
the cost of skipping is silent half-written files when a process dies
mid-write. Backup and no_overwrite live behind `write_with(opts)` so
the common case stays one line.

[Session22] Backup strategy is copy-then-write (write to `path.bak`
first, then atomic-rename new content over `path`). Rename-then-write
loses atomicity for the writer; copy-then-write preserves it at the
cost of one extra I/O. Acceptable for the agent use case where the
files are small enough to be agent-edited.

[Session22] list_recursive depth contract: max_depth = number of
separator characters in the relative path. max_depth=2 surfaces
`a/b/deep.txt` (2 separators) and lists the directory `a/b/c`, but
prunes descent into `a/b/c` because its children would carry 3
separators. Equivalent to "include items at directory depth ≤
max_depth, with the deepest dirs themselves listed but not entered."
The depth-as-separator-count metric was chosen because it composes
naturally with `filepath.Rel` output and never confuses dirs and
files (both use the same counter).

[Session22] resolveForCompare: when a path doesn't exist (typical for
"I'm about to create this"), walk up to the longest existing
ancestor, EvalSymlinks on that, reattach the tail. Without this,
macOS's /tmp → /private/tmp symlink breaks every is_within(child,
parent) call where the parent exists but the child doesn't —
EvalSymlinks returns different prefixes and filepath.Rel reports
"..". The longest-existing-ancestor trick preserves symlink safety
on the prefix you can verify while still letting the function answer
about not-yet-created paths. Documented as a separate helper so the
same logic backs both `Path.resolve` and `Path.is_within`.

[Session22] Path.is_within answers Bool, not Result. The wrapper for
"sandbox violated, reject with structured error" is two lines of
user code; baking it into the primitive would force every caller
into the Result-handling shape even when they're just deciding which
of two branches to take.

## Session 23 — FS read-before-edit tracker

[Session23] interpreter.FSSession + fsSessionStack: tracker state lives
on the Interpreter, not on FSProvider. Mirrors capabilityStack — both
are scoped runtime state pushed/popped by builtin calls. Putting the
stack on the provider would break thread isolation: concurrent
EvalSourceRaw calls (e.g. HTTP handlers) share the provider but each
gets its own Interpreter. fsSessionStack is propagated to every child
interpreter clone site (actor, tx callback, agent bridge) so spawned
work sees the active session.

[Session23] FS.with_session(fn) chosen over FS.session(fn) and
with_fs_session(fn). Matches the `with_capability` precedent so
readers learn one pattern. Namespacing under FS makes the
discoverability path obvious: anyone reading FS.read documentation
finds it. with_capability isn't namespaced because capabilities are
cross-cutting; sessions are FS-specific.

[Session23] FS.read auto-records inside an active session, with no
opt-in. The alternative was FS.read_tracked as a separate method, but
that doubles the surface and asks the user to remember which one to
call. The model "all FS reads inside with_session participate in the
tracker" is simpler. Outside a session there's zero overhead — no
hash, no stat, no map write.

[Session23] FS.write_tracked is a distinct method (not a flag on
write). Writes change the failure model — they can now return
fs_no_session / fs_not_read / fs_stale_read — and the name reflects
that. Cross-cuts cleanly: FS.write stays as the unchecked primitive
for stdlib-side or non-tracker code; FS.write_tracked is what the
LLM-agent path uses.

[Session23] SHA-256 hash + ModTime for record. Hash is the load-bearing
bit (catches content changes regardless of mtime tricks); mtime is
recorded for future "cheap pre-filter" use (skip the hash compare
when mtime matches the recorded value — not implemented yet because
the agent files are small). crypto/sha256 import lives in stdlib
where the hashing happens, not interpreter where the data is stored.

[Session23] Nested with_session blocks are independent. Inner doesn't
inherit outer's records. Rejected the alternative ("merge inner reads
into outer") because it would let inner code accidentally widen the
outer session's safety contract. Independence is the safer default;
nesting is rare enough that the explicit-passing pattern can layer on
later if needed.

[Session23] Block exit clears the tracker via deferred Pop. Errors
inside the fn body don't leak the session — `FS.with_session`
panicking during ApplyCallback would still hit defer. Stack push/pop
keeps the contract local even if the user nests with_session blocks.

## Session 24 — Fuzzy + Diff + replace_regex

[Session24] stdlib.FuzzyProvider: ports llm_tools' 4-level matcher
(exact → trim_trailing → trim_all → unicode_normalized) with indent
preservation at levels ≥ trim_all. Chose Yoru-side reimplementation
over wrapping a Go crate because (a) the algorithm is ~120 LOC, (b)
the levels-with-names contract is part of the public surface and
deserves to live alongside its consumers, and (c) the Unicode
normalization table is the same handful of LLM-friendly substitutions
the Rust crate ships — small enough to copy and keep auditable.

[Session24] Fuzzy.find_replace returns Object{result, match_level,
replacements} on success, Result.Err{kind: "fuzzy_*"} on failure.
Asymmetric Result shape matches FS.read / HTTP.get: the success path
is the unwrapped value, the failure path is Result.Err. Callers use
`?? default` or `match` the same way as elsewhere in stdlib.

[Session24] DiffProvider uses github.com/pmezard/go-difflib, promoted
from indirect → direct dep. Already present via testify; importing
it directly adds zero new third-party code. Implementing a Myers
diff from scratch would have cost ~100 LOC for output bytes that
already work — the time is better spent on Yoru, not reinventing
patience-style diff.

[Session24] Diff.unified vs Diff.unified_named: two methods rather
than one with an optional path. Yoru tool args don't have a clean
"omit me" form for trailing strings; offering two named methods
matches how Yoru tools elsewhere expose name-only and name+config
variants (FS.write vs FS.write_with).

[Session24] replace_regex as a top-level builtin, not a provider
method. `replace` is already a top-level builtin; the regex variant
sits next to it for symmetry. Invalid patterns return Result.Err
{kind: "regex_invalid"} — distinct from a `nil` return that would
collide with `replace`'s "no error" contract. Provider-flavored
naming (e.g. `Text.replace_regex`) was rejected because there is no
other Text method to anchor a namespace around; adding one would be
premature.

[Session24] Unicode normalization table is intentionally narrow:
smart quotes, dashes, NBSP, ellipsis, multiplication sign, arrows.
NFKC normalization (the unicode-aware full-form normalizer) was
considered but the LLM-failure cases that actually matter in
practice are the punctuation substitutions, not the
composed-vs-decomposed character forms. Smaller table = faster
matching loop = simpler audit.

## Session 25 — FS bytes + binary detection

[Session25] FS.read became strict: any file with a null byte or
invalid UTF-8 is rejected with `fs_binary` instead of silently
producing `string(badBytes)` which would mangle PNGs/zips/etc. into
nonsense. The behavior change is safe because Session 22 was the
first session to ship FS.read at all — no external code can rely on
the prior lenient behavior yet. Strictness is the correct default
for an agent-safety story: errors are louder than corruption.

[Session25] FS.read_bytes / FS.write_bytes work on the existing
BytesVal (no new value type). Round-trips raw binary, participates
in the tracker (read_bytes auto-records under an active session
just like read does). Kept separate from FS.read so the success
type stays unambiguous — read returns String, read_bytes returns
Bytes, callers know what to expect from the signature.

[Session25] FS.is_binary as a separate pre-flight check, not an
allow_binary opt-in on FS.read. Llm_tools fuses these into a single
`read_file --allow-binary` toggle that returns base64; Yoru splits
them because (a) base64 is a presentation concern, not an IO one
(if the agent needs base64, it calls Crypto.base64_encode), and (b)
splitting makes the contract of FS.read clean: always returns
String or `fs_binary`, no mode switching. Composes the same way:
`if FS.is_binary(p) { Crypto.base64_encode(FS.read_bytes(p)) }
else { FS.read(p) }`.

[Session25] Binary heuristic is the standard "null byte OR invalid
UTF-8" check, identical to git and most editors. Rejected the
alternative of sniffing magic bytes per type — too brittle, too
domain-specific, slow for stdlib. The cheap check is enough: every
real binary format has null bytes early in the file.

## Session 27 — CLI args + build --target cli

[Session27] args() builtin returns the post-filename CLI arguments
as List[String]. Mirrors env() in spirit (read-only access to
process context) but for argv instead of envp. scriptArgs lives on
the Interpreter struct so child interpreters (actors, callbacks)
inherit it — same pattern as capabilityStack / fsSessionStack.
Setter is exported (SetScriptArgs) so both cmd/yoru/run.go and the
generated CLI binary template can populate it.

[Session27] `yoru build --target cli` produces a single Go binary
that embeds the Yoru source verbatim and re-evaluates it at runtime.
Considered AOT-compiling the AST to Go but that would multiply the
maintenance surface (every interpreter feature would need a code
generator). Embed-and-eval is one line of template, and the cost is
unmeasurable for a CLI agent — startup is dominated by the LLM
round-trip anyway.

[Session27] CLI binary template re-runs the env-based LLM client
selection (OPENROUTER_API_KEY → OpenRouter, then ANTHROPIC_API_KEY
→ Anthropic). The selection lives in two places — cmd/yoru/run.go's
installLLMClient and cliMainTemplate's inline logic. Tolerable
duplication: both paths are small (3 lines each), and routing logic
in stdlib would force every consumer to take the agent dep.

[Session27] os.Args[1:] becomes args() inside the compiled binary.
That means flags like `-p "..."` parse inside Yoru, not via the Go
flag package — kept deliberate to avoid leaking Go's flag conventions
into the Yoru program. If a script wants real flag parsing it can
match args() patterns or wrap with a small parser; the default
contract is "positional strings in order."

[Session27] Live demo uses two-mode dispatch (no-args = seeded /tmp
sandbox with deterministic prompt; args = user workspace + optional
prompt). Default-prompt safety: never edit the user's files when
the demo runs without a prompt — fall back to a read-only "list and
describe" task so curiosity-driven runs are non-destructive.

[Session27] resolve_in_workspace helper inside the live demo: agent
inputs that look like relative paths get joined to the workspace.
Without this, the LLM (which thinks of "files in the workspace" as
bare names) consistently bounces off Path.is_within. The convention
is documented in the tool's `description` and the path field's @doc.

[Session27] Live demo collapsed to a single freeform prompt with paths
inline. The earlier two-arg shape (workspace + prompt) was clunky
for natural LLM interaction — the user thinks in sentences, not
positional arguments. Now: 0 args keeps the safe sandboxed seed-and
-edit demo; ≥1 args concatenates everything via `join(args, " ")`
and sets workspace=`/` so the prompt's own absolute paths just work.
Trade-off: prompt-mode drops the sandbox (workspace=`/`), matching
how aider/cursor operate — the user named the targets explicitly
when they wrote the prompt, so the agent's blast radius equals the
shell's. Default-mode (no args) keeps the sandbox tight, so curious
runs stay non-destructive.

## Session 28 — Agent self-minting tools

[Session28] define_tool(source) builtin parses a Yoru source String
and adds any tool/object/enum declarations to the live interpreter's
decl tables. Parse errors return Result.Err{kind:
"define_tool_parse_failed"} with the lexer/parser messages
concatenated. ToolDecls in the source are returned by name so the
caller (an agent's `fn run` body) can confirm what was minted.

[Session28] AgentConfig.RefreshTools is the hook that makes minted
tools visible to the LLM mid-conversation. Set by agent_bridge.go;
called by agent/loop.go before every CompletionRequest. The callback
returns the full ToolSchema list for the next request (declared tools
+ runtime-minted tools); it also Register()s any new tools into the
agent's Registry so dispatch works on the next call.

[Session28] Mid-response refresh inside processToolCalls: after each
successful Invoke, the loop calls RefreshTools again. Without this,
the model's common shortcut of "DefineTool + new tool call in the
same response" fails — the second block in the batch hits an empty
Registry. Caught by the live test; one of the first issues the
real LLM exposed.

[Session28] No effect declaration is required on minted tools. Yoru's
typechecker only runs against the program at load time; define_tool
sidesteps it. The Yoru-side fn run body still has full effect access
because it's evaluated through the same path as statically-declared
tools. Documented in the system prompt template ("no effect [...]
annotation needed").

[Session28] System prompt MUST include a concrete tool template. The
live demo first failed with Sonnet emitting `Str` instead of `String`,
`fn run()` without `(self, i: ToolName.Input)`, and `output { ... }`
block where `output:` type was needed. After the prompt was rewritten
with the exact shape and a list of allowed types ("String, Int, Float,
Bool, [String], Option[String] — never Str"), Sonnet got the syntax
right on the first try. Stronger version: pass the BNF or a small
known-good example into the system prompt; for the demo, the
human-readable template was enough.

[Session28] YORU_AGENT_DEBUG=1 env var flips Agent.Debug to log each
tool call's name, input prefix, and result prefix to stderr. Off by
default — only useful while wiring an agent integration. Kept it
rather than ripping out because the next person debugging
mid-response tool dispatch will need exactly this.

## Session 29 — Agent circuit breakers & degradation

[Session29] CircuitBreaker is internal Go-side machinery, not a
user-facing Yoru actor. Typed channels (acquireCh, releaseCh, resetCh,
closeCh) instead of ActorMessage envelopes — avoids per-call Value
marshalling on the hot path and keeps decisions strongly typed
(breakerDecisionKind). The serialized receive loop gives the same ITP
guarantees as a real actor for state transitions, so we get
"actor semantics" without paying for the generic actor machinery.

[Session29] Breaker state is keyed on `*parser.AgentDecl` pointer, not
on the agent name string. Reparses (e.g. between tests) produce a
fresh AgentDecl pointer → fresh breaker → no stale state leak. Name
keying would have silently shared state across test runs.

[Session29] Per-decl scope (not per-ref) means every `spawn Foo()`
shares the same breaker. This matches the user-facing framing — "if
Agent Foo fails three times" — and gives worker-pool patterns the
correct semantics: any failing worker bumps the same counter, and
healthy workers see the same open state. A per-ref breaker would
have made the feature useless for the standard fan-out pattern.

[Session29] Atomic Acquire/Release protocol with a fourth internal
state (csProbeInFlight) prevents the half-open TOCTOU race. Without
it, two concurrent .chats in half-open could both see "probe allowed"
and both run. The breaker's serialized receive loop transitions
half_open → probe_in_flight atomically when it hands out the probe
token, and won't hand out another Proceed until the matching Release
lands. Cost: one mailbox round-trip per .chat call (microseconds,
rounding error against LLM latency).

[Session29] Open→half_open transition is *lazy*: checked on each
Acquire (`if state == open && clock.Now().Sub(openedAt) >= cooldown`),
not driven by a timer goroutine. Means the breaker has only one
long-lived goroutine, and FakeClock.Advance() is enough to drive
transitions deterministically in tests — no goroutine bookkeeping to
sync with.

[Session29] Panic recovery in `runAgent` MUST record a breaker failure
via a deferred `releaseFailure()` that reads a local `acquiredToken`
flag. Without this, a tool-induced panic kills the agent goroutine
but never increments the failure counter, leaving the breaker open
to the same panic over and over. Each panic kills its ref's goroutine
(close(done)); the breaker is per-decl, so panic-induced failures
accumulate across spawns until the breaker opens.

[Session29] Fallback runs synchronously inside primary's runAgent
goroutine via a freshly constructed `agent.Agent` (depth-1 cap by
construction — we bypass the fallback's own breaker / actor
machinery). Chained fallbacks (A → B → C) are impossible by
architecture, not by runtime check. Trade-off: a separate goroutine
per fallback call is avoided, at the cost of "fallback chat
contributes to primary's effective ChatTimeout budget." Acceptable
because fallbacks should be fast/cheap by definition.

[Session29] Degraded envelope shape: `Result.Ok(Degraded { reply,
degraded: true, fallback_from })`. The bare-reply path is unchanged
(no back-compat break for callers that never hit a fallback). New
`degraded(value) -> Bool` builtin returns true iff the value is a
Degraded ObjectVal — false for any other shape, so existing pattern
matches continue to work. This is the only design that lets UI code
render "running on backup model" without making every caller wrap
their .chat handling. Side-channel alternatives (`Circuit.last_call`)
were rejected as racy across concurrent callers.

[Session29] Parse-time validation is *strict* inside `circuit { ... }`,
unlike the outer `config { ... }` block which silently drops unknown
keys. The semantics are too consequential for typos: `cooldown: 30`
(missing the `s` suffix) would be wildly wrong if accepted as 30ms.
Rejected at parse time with explicit error messages: cooldown must be
a DURATION_LIT, threshold must be ≥1, fallback must be IDENT or
`.cached(STRING_LIT)`. Distinguished DURATION_LIT vs INT_LIT via
`Token.Type` since parseDurationLiteral lowers both to IntegerLiteral
with the original token preserved.

[Session29] New `interpreter/clock.go` (Clock interface + realClock +
FakeClock). Only `Now()` is required by v1 — the breaker compares
`Now().Sub(openedAt)` against the cooldown rather than scheduling
a timer. Future consumers (supervisor restart windows, ChatTimeout)
can extend the interface without breaking the breaker. Cooldown tests
now run in microseconds instead of 30 wall-clock seconds — without
this, the test suite would have grown from ~10s to minutes.

[Session29] `agent_circuit_reset(name) -> Bool` is the ops escape
hatch. Forces a transition back to csClosed (failures=0, openedAt
zeroed). Returns true iff the agent was declared with a circuit block
and has been spawned at least once. Cheap to add now, painful to
retrofit; the same pattern will likely be wanted for upcoming HITL
(unstick a stuck approval) and mesh (force-clear a subscription).

## Session 30 — Bidirectional MCP triggers

[Session30] mcp.Publisher owns the lone goroutine that writes to the
underlying io.Writer. Both inbound responses (formerly written
directly by `ServeStdioWithReaderWriter`) and outbound notifications
go through one bounded channel. This is the only correct way to keep
stdout writes serialized once notifications can fire from anywhere in
user code. Cost: one goroutine + one channel send per frame. Win: no
possibility of byte-interleave mid-line under concurrency.

[Session30] Publisher lives on Server (not inside ServeStdio) so the
build template can hand it to the interpreter BEFORE calling
ServeStdio. Sequence in the generated main is: NewServer → grab
Publisher → SetMCPPublisher → StartTriggers → ServeStdio. Reversing
the order would mean any top-level emit at program startup hits a nil
publisher.

[Session30] Pre-init buffer (cap 16) holds notifications until the
client sends `notifications/initialized` per MCP spec
(`mcp/server.go:74-79`). Without it, a trigger that fires during
program startup silently drops its first notification. Buffer
overflow returns `mcp_not_initialized` to the Yoru caller — explicit
error beats silent loss. 16 was picked as a small upper bound that
covers practical startup-time emits without unbounded memory.

[Session30] Cross-wire by NAME MATCH (not via an extra `subscribes:`
field). When a `trigger` and an `MCPNotificationDecl` share a name,
a single `emit Name({...})` fires both. One verb, two destinations.
Considered a separate `subscribes: ["Name"]` field; rejected as
over-engineering for v1. Name-collision is a feature (the user
clearly wanted both); adding decoupling syntax can come later if
real cases demand it.

[Session30] `emit` claimed as a Statement keyword (was previously a
no-op `parseKeywordAsIdentifier` fallback in `parser.go:104`).
Confirmed by grep that no examples used `emit` as an identifier.
Statement form gives us parse-time existence checking, parallel
shape with `send <-`, and clear error sites when the user gets the
payload syntax wrong.

[Session30] Trigger handlers run on a CHILD interpreter built via
`interp.cloneForChild(NewEnclosedEnvironment(handler.Env))`. The
parent interpreter's env mutates during block scope entry; running
the handler on the parent interp directly produces races with
concurrent EvalSourceRaw callers (same isolation problem actors
solve at `actor.go:117`). Spotted while writing the cross-wire
race test — the assertion needed an actor-mediated read because the
test goroutine and the trigger goroutine both touched `interp.env`.

[Session30] `cloneForChild(env)` helper centralizes child-interpreter
construction. There were three sites doing the same field-by-field
copy with the same risk of forgetting a field — and Session 29 had
indeed forgotten `clock` and `circuitBreakers`. Centralizing was a
small refactor with a permanent payoff: adding a shared field
touches one place, the compiler tells you nothing if you forget.

[Session30] StartTriggers moved inside EvalProgram (between
collectDeclarations and the statement loop) so top-level emits work.
Originally placed in `cmd/yoru/run.go` after EvalProgram; that meant
top-level `emit Foo(...)` returned early because activeTriggers was
empty. Idempotent — Reset+EvalProgram re-collects and re-starts;
multiple EvalProgram calls reuse existing runtimes.

[Session30] Trigger debounce uses trailing-edge semantics — replace
pending payload on each emit, reset timer, fire once when window
elapses. Emits during handler execution start a fresh window
(documented contract). Picked over the "drop-during-handler"
alternative because users will accidentally lose updates either way;
documenting "you might re-fire" is less surprising than "you might
silently drop." Uses the Session 29 Clock interface for fake-clock
testability.

[Session30] Notification payload validation distinguishes specific
failure kinds — `mcp_notify_payload_missing_field` vs
`mcp_notify_payload_type_mismatch` vs `mcp_notify_unknown_method` vs
`no_mcp_transport` vs `mcp_publish_timeout` vs `mcp_not_initialized`.
Lumping them all into a single `mcp_notify_failed` would have made
debugging significantly worse. Cheap to enumerate; permanent
debugging payoff.

[Session30] Session 29 latent bug fixed in passing: actor receive,
partition transform, and CallFunctionWithValues child-interp sites
did NOT propagate `clock` or `circuitBreakers`. A circuit-using
agent spawned from inside an actor receive would have panic'd on
nil-map-write in `getOrCreateBreaker`. Not caught by Session 29
tests because all spawn sites were on the parent interp. The
cloneForChild refactor lifts all three sites to share the propagation
code, eliminating this class of bug going forward.

## Session 31 — HITL approval gates

[Session31] Approval gate runs BEFORE Registry.Invoke (in
`processToolCalls`), which means the human is asked to approve a tool
that may still fail capability gating inside InvokeToolJSON. Picked
that ordering because the alternative would require the agent package
to reach into interpreter-level capability state — a layer
inversion. Users who care can re-implement the capability check
inside their `when:` predicate. Documented limitation in code
comments at agent_bridge.go:buildApprovalGate.

[Session31] `webhookApprovalChannel` uses a package-local `*http.Client`
in the interpreter package, NOT the stdlib HTTPProvider. Importing
stdlib from interpreter would invert layering (stdlib already
imports interpreter for Value types). Side benefit: the approval
webhook's HTTP client lifetime is fully controlled by the channel —
timeout matches approval.timeout, no shared state with user-facing
HTTP.get/HTTP.post.

[Session31] Webhook transport errors (DNS, conn refused, hung
connection) return a deny with reason prefixed `approval_transport_error`
so the gate code can distinguish them from semantic denies (which
have no transport prefix). Transport errors fire the on_timeout
policy; semantic denies are passed through verbatim. Without this
distinction, a flaky webhook would always look like "user denied".

[Session31] Predicate non-Bool returns → deny with reason
`approval_predicate_non_bool` (runtime check). Same pattern as
`with_capability` arg validation. Did NOT add a type-checker pass
for predicates — would have required reaching into a new typecheck
path for a single feature; runtime check is cheap and surfaces the
problem at the same time the gate fires (i.e. when the user can
observe it).

[Session31] `on_tools: []` (empty) is a PARSE ERROR with hint
"did you mean to omit the approval block?". Flipped from the
plan-agent's initial recommendation of "empty list means none";
omitting the block IS how you opt out. Catching the typo at parse
time beats catching it via "approvals never fire" at runtime.

[Session31] `set_approval_handler(fn)` is process-global, not
per-spawn. All agents using `channel: .program` share the same
handler. Per-spawn handlers would have required either a `spawn_id`
parameter on the handler (complicates the API) or a separate
`set_approval_handler_for(agent_name, fn)` builtin. Skipped both for
v1; document the contract.

[Session31] ChatTimeout enforced caller-side (in evalAgentChat) is
auto-bumped to `ChatTimeout + approval.TimeoutMs` when the spawn
target declares an approval block. Simpler than the plan-agent's
recommendation of moving the timeout fully into runAgent — the
auto-bump preserves the existing one-line select pattern and just
extends the budget. Tradeoff: ChatTimeout is now per-spawn-effective
rather than truly global; acceptable because the same chat can't
exceed both budgets simultaneously.

[Session31] Approval denials and timeouts are POLICY decisions, NOT
breaker failures. The breaker (Session 29) sees one Release per
chat, not per tool call — approval-denied tool calls still let the
agent's overall chat succeed (LLM sees the error block and reasons).
Approval *handler panics* (.program handler crashing) DO trip the
breaker because they're agent crashes, not user policy.

[Session31] Clock interface extended with `After(d) <-chan time.Time`.
Implementing on FakeClock required registered-timer tracking — each
After() pushes a deadline; Advance() fires every channel whose
deadline is now ≤ now. This is a strict superset of the Session 29
FakeClock; no consumer migration needed (breaker doesn't use After).
Future consumers (supervisor restart windows, ChatTimeout
migration) can use it without further changes.

[Session31] CLI channel reads from `io.Reader` configured via
`InstallApprovalIO`, defaults to os.Stdin/os.Stderr. Mutex around
reads — stdin is a single shared resource and concurrent CLI
approvals across multiple spawns would interleave reads if not
serialized. Tests inject `strings.NewReader("approve\n")` or a
blocking reader (for timeout tests) without touching real stdio.

## Session 32 — Agent mesh

[Session32] `mesh M { pipeline: [...] }` is a TOP-LEVEL declaration,
not a sub-block of an agent. Rationale: a mesh composes MULTIPLE
agents into a pipeline; attaching it to one agent would create
ambiguity about which agent "owns" the mesh. Top-level matches the
existing decl families (agent / actor / tool / mcp / service) and
lets the cross-map collision check live in one place.

[Session32] `pipeline` is a reserved Yoru keyword (the existing
stream-DSL PipelineDecl). When used as a field key inside `mesh
{ ... }` the lexer emits `lexer.PIPELINE` rather than IDENT. The
mesh parser accepts both forms via `p.curTokenIs(lexer.IDENT) ||
p.curTokenIs(lexer.PIPELINE)` — same workaround the agent decl
parser uses for `tools:` (tool names tokenize as TOOL, not IDENT).
This is the single most likely parse-time gotcha for anyone
extending mesh grammar.

[Session32] Re-spawn-per-call (NOT long-lived). `Briefing.run(...)`
freshly spawns every agent in the pipeline. Mailbox is 256-cap and
goroutines are cheap; concurrent Briefing.run() invocations don't
share state and don't contend except through per-decl circuit
breaker state (which is the correct sharing). A long-lived mesh
actor would need explicit lifecycle management and isn't worth
the API surface for v1.

[Session32] Auto-stringify at every boundary — both inter-stage
(stage N's output → stage N+1's prompt) AND at the mesh result
boundary (`Briefing.run` returns Result.Ok(String)). Symmetric;
predictable; users who want typed Output can call the last agent
directly. Inter-stage rules: bare StringVal passes through; typed
`<Agent>.Output` ObjectVal JSON-serializes via yoruValueToGo;
`Degraded` envelope (circuit fallback) auto-unwraps `.reply` and
recurses (so downstream agents never see the envelope JSON).

[Session32] Retry policy skips POLICY error kinds. `shouldRetryMeshKind`
returns false for any kind prefixed `approval_*`, and for
`circuit_open` and `llm_not_configured`. Rationale: these reflect
deliberate user/breaker decisions, not transient errors; retrying
would just re-trigger the same human denial or breaker rejection.
The Plan agent caught this; without it, `.retry(max: N)` on an
approval-gated agent would spam the human N+1 times after a deny.

[Session32] Mesh ignores supervisor-managed refs (Session 19's
supervise_agents). Each `.run` spawns fresh, unsupervised agents.
A user declaring BOTH `Supervisor.new([Triage, Refunder])` AND
`mesh M { pipeline: [Triage, Refunder] }` over the same agents
gets PARALLEL lifetimes: the supervisor's refs and the mesh's
refs are distinct goroutines. Documented but not enforced. v2
could add `mesh { use_supervisor: SupName }` to share lifetimes.

[Session32] 16-stage soft cap on `pipeline:`. Caught by parser, not
runtime. Rationale: a typo'd comma in a long list would explode
into a 100+ agent spawn cascade with no useful error. 16 is well
above any realistic linear pipeline (the longest realworld example
is 4 stages); users hitting the cap likely have a typo.

[Session32] Telemetry to stderr, one line per stage. Format:
`[mesh <Name> stage 1/4 <Agent>] ok in 1.2s` or
`[mesh <Name> stage 1/4 <Agent>] err agent_error in ...`. Matches
the visible per-step println output the old hand-rolled
multi_agent.yr produced; the new declarative form preserves the
ops-visible behavior without users adding telemetry code themselves.

[Session32] `MeshError` ObjectVal carries `{stage, agent, kind,
reason}`. Stage is 0-indexed (Yoru convention); agent is the name
string from the pipeline list. `kind` PRESERVES the original
error kind from the failing agent's Result.Err (e.g. `agent_error`,
`approval_denied`, `circuit_open`) so callers can pattern-match on
exactly the same kinds they would from a direct `.chat()` call.

[Session33] `findYoruModPath()` reads `$YORU_MOD_PATH` as its
FIRST strategy — chosen over a permanent fix (auto-symlinking into
GOPATH at install time, or burning the source path into the binary
at compile time) because env vars are the path of least surprise
for "I built yoru locally, installed the binary to ~/.local/bin,
and want builds to work from any cwd." No install-time magic,
no PATH manipulation, trivially overridable per-shell.

[Session33] If `$YORU_MOD_PATH` is set but the directory doesn't
have a yoru go.mod, fall through to the other strategies rather
than failing immediately. Rationale: a user with a stale env var
(e.g. moved their checkout) shouldn't have every build break —
they should still get the cwd-walk and GOPATH fallback. The
positive case for "explicit override beats discovery" doesn't
extend to "broken override poisons all discovery."

[Session33] Validation helper `isYoruModRoot(dir)` requires both
go.mod presence AND that it references `github.com/adriangitvitz/yoru`
— matches the strictness already in strategy 4 (cwd walk), and
prevents an unrelated module's go.mod from satisfying the override.
Strategies 2 (exe walk) and 3 (GOPATH probe) deliberately keep
their existing "go.mod exists" check — they target known yoru
layouts so the looser check is fine; not retrofitting to avoid
behavior changes to working installs.

[Session34] DBConformance: driver-agnostic conformance suite
(`RunDBDriverConformance` / `RunDBProviderConformance`) written against
MemoryDriver BEFORE any real driver exists — drivers are substitutable
only if their failures are; the suite is the contract SQLite (T2) and
Postgres (T3) must pass unmodified. Error taxonomy lives in
`stdlib/db_error.go` as `*DBError` kinds; kinds are exact-asserted,
messages are driver-specific (Contains only). Suite exposed two real
bugs the old shape-only tests missed: (1) memoryTx.Commit replaced ALL
tables with the Begin-time snapshot, so commits erased writes that
happened outside the tx while it was open; (2) every DB driver error
became an unrecovered interpreter panic — `DB.query("garbage")` crashed
the whole program instead of returning Result.Err.

[Session34] MemoryDriver tx: workspace + op-log redesign — tx writes
apply to a private snapshot (read-your-own-writes) AND append to an op
log; Commit replays the log against live tables so outside writes
survive, matching real-DB semantics. Rollback discards both. Any use
after completion → db_tx_done.

[Session34] DB.transaction tx handle: closures that declare a parameter
receive `tx` (exec/query/query_one routed through the Transaction);
zero-param closures stay accepted for pure bodies and back-compat but
their DB.* calls are direct and non-transactional — documented sharp
edge, preferred over a provider-global "current tx" that would wrongly
capture concurrent actors' writes into an unrelated transaction.

[Session34] DB error surface: provider methods return Result.Err
(kind from *DBError, fallback kind per operation) instead of Go errors
that panic the interpreter — matches the FS/HTTP failure shape.
Dropped the planned db_nested_transaction error: with explicit tx
handles, a DB.transaction inside a transaction closure opens an
independent transaction, which is exactly what pooled real drivers do;
rejecting it would diverge MemoryDriver from SQLite/Postgres behavior.

[Session34] DB value bridging: db-local dbGoToValue/dbValueToGo extend
the shared JSON converters with int64/int/[]byte (real drivers produce
these; JSON decoding never does) rather than editing goToValue itself —
keeps JSON.encode behavior for Bytes unchanged. Fixes Int columns
silently becoming nil through DB.query.

[Session34] SQLite driver: modernc.org/sqlite (pure Go) over mattn/go-sqlite3
— no CGO keeps `yoru build` cross-compilation working. File DBs run WAL +
busy_timeout(5000); `:memory:` uses the memdb VFS with a unique name per
driver instance so the database/sql pool shares ONE in-memory database
(default :memory: gives each pooled connection its own private DB — silent
data loss). memdb DSN also needs busy_timeout: without it concurrent
writers fail instantly with SQLITE_BUSY instead of waiting.

[Session34] SQLite placeholders: $N rewritten to ?N (string-literal aware),
preserving the INDEX — a naive $N→? rewrite breaks out-of-order
placeholders like `VALUES ($2, $1)`; pinned by test. Parameter count is
pre-flighted from the placeholder shape (max index for numbered, count for
bare ?) → deterministic db_param_mismatch; mixed numbered+bare statements
are left to the engine.

[Session34] DB_URL env selection (sqlite://path, sqlite://:memory:),
following the REDIS_URL/KAFKA_BROKERS opt-in pattern. A set-but-broken
DB_URL does NOT fall back to MemoryDriver — every op returns the original
db_open_failed instead. Rationale: the user asked for a real database;
silently running against one that evaporates on restart is the worst
failure mode a data-bearing service can have.

[Session34] Conformance suite gained a schema-setup step (CREATE TABLE IF
NOT EXISTS DDL) — real SQL engines need tables; MemoryDriver accepts the
DDL as a no-op registration. Suite reshaped while only MemoryDriver
depended on it, which is exactly why it ran first.

[Session34] Postgres driver: pgx/v5 through database/sql (not pgxpool) —
the DBDriver interface is database/sql-shaped and the stdlib pool is
sufficient at this scale. SQLSTATE→taxonomy mapping: 40001/40P01 →
db_tx_conflict (retryable), class 28 → db_auth_failed, classes 08+57 →
db_conn_lost (57P01 = backend terminated by admin), context deadline →
db_busy (covers pool-acquire timeout — kept db_busy rather than adding a
separate db_pool_timeout kind; both are "resource contention, try later").
$N placeholders pass through natively; bare ? is NOT counted as a
placeholder (it's a JSONB operator in PG, unlike SQLite).

[Session34] Postgres read-retry policy: Query retries ONCE when a pooled
connection died server-side (db_conn_lost) — reads are idempotent. Exec
NEVER auto-retries: an INSERT may have applied before the connection
dropped; db_conn_lost surfaces and the application decides. Pinned by
TestPostgres_ConnectionKilledMidSession_RecoversViaPool.

[Session34] Begin() deliberately does NOT use the per-op timeout context:
sql.BeginTx ties the context to the whole transaction lifetime and would
roll back mid-flight transactions after opTimeout. Statement-level
timeouts still apply inside the transaction.

[Session34] Conformance schema portability fixes found by the Postgres
run: INTEGER → BIGINT (PG INTEGER is int4; the suite pins int64 boundary
round-trips), BLOB → BYTEA (PG has no BLOB; SQLite affinity stores []byte
as blob regardless). This is the suite working as designed — every
divergence between engines must surface as a suite-level decision, not a
driver-level hack.

[Session34] .https transport: parse-time strictness (cert:+key: required,
unknown options rejected) applies to https ONLY — .http keeps its loose
historical parsing so existing programs don't break. TLS material is
validated in NewServer (startup), never on first request; failure kinds
tls_cert_not_found / tls_key_not_found / tls_cert_invalid /
tls_keypair_mismatch are API. MinVersion TLS 1.2.

[Session34] Server.Serve(ln) split from ListenAndServe and made
TLS-aware via tls.NewListener — `yoru run` auto-start and the
`--target http` build template inherit HTTPS with ZERO template changes,
and tests serve on ephemeral ports. New internal/testcert package (CA +
server/client/expired-cert issuance) shared by T4 server tests and T5
client/mTLS tests; internal/ so production code cannot import it.

[Session34] Plain-HTTP request against a TLS port: Go's http server
answers a courtesy plain-text 400 ("Client sent an HTTP request to an
HTTPS server") rather than dropping the connection — the test pins
"never reaches a handler, server survives", not a specific transport
error.

[Session34] HTTP.client({ ca, cert, key }) handle API (T5) — the DB tx
handle pattern reused: construction validates config and returns an
ObjectVal with get/post builtins bound to the configured *http.Client.
Chosen over a scoped `HTTP.with_tls(fn)` because builtins receive
positional args (no named-arg plumbing) and a handle composes with let
bindings/imports naturally. TLS verify failures get their own kind
(http_tls_verify_failed) — an identity failure must never be blindly
retried like a network blip. NO insecure_skip_verify: pinned by a test
asserting http_invalid_option so it cannot be added quietly.

[Session34] Server mTLS via `client_ca:` in .https(...) →
RequireAndVerifyClientCert. Client-cert identity (CN/SAN) is NOT yet
exposed to handlers — tracked in GAPS.md. No mtls_service.yr showcase:
examples must be runnable and Yoru cannot mint certificates; the Go e2e
tests (service + stdlib, full Yoru-source round trip) cover it instead.

[Session34] Metric effect provider (T6): counters/gauges/histograms with
Prometheus text exposition, ZERO new dependencies (the format is plain
text). Exposition is byte-pinned by golden tests — names and series
sorted so scrape diffs are stable. Default histogram buckets =
Prometheus DefBuckets. Cardinality cap (default 1000 series/metric)
returns metric_cardinality_exceeded on NEW series while existing series
keep accepting — protects against the classic unbounded-label incident
without bricking the metric. Taxonomy: metric_invalid_name,
metric_negative_observation, metric_label_mismatch (label keys locked at
first use), metric_kind_mismatch (counter reused as gauge),
metric_cardinality_exceeded. Label escaping via Go %q — identical rules
to the exposition spec. MetricProvider.Expose() exported for the T7
/metrics endpoint to scrape without interpreter round-trips.

[Session34] /metrics + Metrics middleware (T7): the endpoint resolves the
Metric provider through interp.ResolveEffectProvider (new exported
helper) so handle(Metric) overrides are honored; user-declared GET
/metrics wins over the auto endpoint (warning recorded on
Server.Warnings, asserted exactly); metrics: false opts out. Route label
is the matched PATTERN, communicated middleware→router via a *string
holder planted in the request context — context flows down, results flow
back through the pointer; raw paths never become label values (pinned:
NotContains "/users/1"). Panic accounting: Metrics defers, records 500,
and RE-PANICS so an outer Recover still owns the HTTP response.
RequestID now also stamps the Yoru request bag (req.context
.get("request_id")) — same channel as jwt_claims. Full per-request Log
auto-stamping (request_id on every Log line without handler involvement)
needs per-request interpreter scoping — added to GAPS.md instead of a
half-solution.

[Session34] Runtime benchmarks (T8): testing.B benchmarks live next to
the code (interpreter/bench_test.go, stdlib/db_bench_test.go), distinct
from the cross-language wall-clock suite in benchmarks/. Every benchmark
asserts its program's result inside the loop — a perf win that breaks
semantics fails the benchmark, by construction. Baseline recorded in
benchmarks/README.md (M2 Max, 2026-06-09). Two findings filed in
GAPS.md rather than tuned in-task: pipeline partition:4 is ~8× slower
than serial at 10k cheap items (child-interpreter cost), and
`Int += Result` silently no-ops instead of erroring (violates the
Tier A no-silent-errors doctrine; only caught because the benchmark
verified its result).

[Session34] Circuit breaker flake root cause + fix
(TestCircuitBreaker_CooldownElapsed_HalfOpen failing only under
full-suite load): release() is fire-and-forget, and Go's select picks
RANDOMLY among ready cases. When the breaker goroutine is parked in its
select, a send commits the case immediately — no race. But between loop
iterations (replied to the previous acquire, not yet re-parked), a
caller's release-then-acquire lands in BOTH buffers and the re-entered
select could decide the acquire on stale state. Invisible on an idle
machine (the breaker re-parks instantly) and IMPOSSIBLE on GOMAXPROCS=1
(the breaker holds the only P until it re-parks) — which is exactly why
it only surfaced under parallel-package test load. Fix: drainReleases()
applies every buffered release before deciding an acquire; a release
sent before an acquire on the same goroutine is guaranteed buffered by
the time the acquire is received (channel happens-before), so program
order is restored. NOT fixed by making release synchronous — the
fire-and-forget API stays (deferred releaseFailure() must not block),
and applying releases early is always the fresher-state order.
Deterministic regression test
(TestCircuitBreaker_BufferedReleaseAppliedBeforeAcquire) constructs the
exact interleaving by pre-loading both channels before run() starts —
it failed ~50%/trial pre-fix, 50 trials × -count=10 green post-fix.

## Session 35 — Governance grammar (Item 1a / 2a)

First slice of the `complete-governance-runtime` OpenSpec change: the
shared effect + permission-capability *declaration* grammar. Parser/AST
only — no checking yet (that is Item 1c/2b). Full rationale in
`openspec/changes/complete-governance-runtime/design.md → "Item 1a / 2a"`.

[Session35] parser.AgentDecl: agents gain a field-form `effect: [...]`
clause (new `AgentDecl.Effects []string`) — authority must be *declared*
to be auditable; a derived union of the agent's tools' effects can never
be "exceeded", making the later governance check vacuous.

[Session35] parser.PipelineDecl: pipelines gain a top-of-body
`effect: [...]` clause (new `PipelineDecl.Effects []string`) — unambiguous
vs stage kinds because `effect` is a keyword and source/transform/sink are
IDENTs; the effect case `continue`s rather than falling into the stage
tail (it has no stage Expr).

[Session35] parser.ServiceDecl: services gain a service-level
`effect: [...]` clause (new `ServiceDecl.Effects []string`) — a
service-scoped declared set is what the manifest records; route handlers
are checked against it in Item 1c.

[Session35] parser.CapabilityDecl: new top-level `capability <Name> {
effect: [...] }` grant (new `CapabilityDecl{Name, Effects}`) dispatched in
parseStatement's default arm on `IDENT "capability" && peek == IDENT` —
same contextual guard as `trigger`/`effect Name`; `capability` stays an
IDENT, NOT a promoted keyword, so variables named `capability` still parse.

[Session35] parser.CapabilityRef: tool/agent gain a `capability:` reference
clause accepting a single `.name` OR a `[.a, .b]` list, via shared
`parseCapabilityRefList`. New `ToolDecl.Capabilities`/`AgentDecl.Capabilities
[]string`. `ToolDecl.Capability` (single string) is retained and populated
from element 0 so the existing runtime gate + schema-gen reads keep working
until Item 2c unifies them; single-dot back-compat is total.

[Session35] typechecker.checkEffectsFormatted: effect discipline now runs
over the whole governed surface (tool.run / agent / pipeline stage / service
handler), not just FnDecl. Error strings carry construct identity via an
`effectErrors` formatter (undeclared/unused funcs; a `""` return suppresses
that direction — services/pipelines report undeclared only). The old
`checkEffects(fnName, declared)` delegates to it, preserving the exact
fn/main strings that existing tests assert. New `inEffectScope` helper owns
the fresh-map save/restore so no governed-body check can bleed effect
accounting; `checkFnDecl` migrated onto it.

[Session35] cmd/yoru.build: `yoru build` now type-checks before building
(mirrors run.go: fatal on error, skipped when imports are present) so the
governed surface is enforced in the shipped binary, not just on
`run`/`check`. Pulled forward from governance Item 3 (which now only
harvests/serializes the already-computed sets). Turning this on flushed out
the predicted batch — 7 realworld example tools declared `effect: [HTTP]`
but call `JSON.decode/get`; all corrected to `[HTTP, JSON]`.

[Session35] interpreter.addValues/subValues: the `+=`/`-=` path panics
(`"runtime error: cannot apply '+=' to X and Y"`) on any unsupported operand
pair instead of returning the LHS unchanged — closes the GAPS Tier 3 silent
no-op (`Int += Result.Ok` left the accumulator at 0). Only `+=`/`-=` call
these, so the blast radius is exactly the compound-assign path.

[Session35] typechecker.governedSurface: governance is OPT-IN BY DECLARATION
— a tool/agent/pipeline/service with no `effect:` clause is legacy and
skipped, so no pre-existing example breaks. The construct-level set is
authoritative; a tool run-fn suffix that diverges errors (D3). Agents check
`⋃(tool effects) ⊆ agent.Effects` via a new `globalTools` registry. Turning
the check on immediately caught a real under-declaration in
`examples/showcase/research_pipeline.yr` (WikiSearch/FxRate declared
`[HTTP]` but call `JSON.decode` → fixed to `[HTTP, JSON]`) — exactly the
audit-by-construction value the change exists to deliver.

[Session35] typechecker.permissionCapability (Item 2b): a top-level
`capability <Name> { effect: [...] }` grant authorizes an effect set; a tool
declaring `capability:` must have its effects ⊆ ⋃(grant effects), and an
agent must hold every grant its tools require. Opt-in on the `capability:`
clause AND independent of the effect early-return (a tool with caps but no
effects still validates its grants exist). Undeclared grant reference is a
fail-closed compile error. New `globalCapabilities` registry;
`authorizedEffects` helper. An authority-only grant `capability X {}`
(authorizes no effects) is valid — the pattern for pure runtime gates.

[Session35] interpreter.checkToolCapability (Item 2c): the two identical
capability denial sites (evalToolRun + evalToolRunFromValues) collapse into
one helper enforcing the FULL declared set — previously only
`decl.Capability` (element 0) was checked, so a tool requiring `[.a, .b]`
ran with only `.a` granted. `decl.Capability` kept as a back-compat fallback
for programmatically-built decls. `with_capability(name, fn)` now fails
closed (`Result.Err{capability_undeclared}`) on a name that is not a
declared grant; the interpreter collects `CapabilityDecl` into
`capabilityDecls`, propagated to every child interpreter (4 clone sites).
Migration (P2): the 3 opaque-label examples + all interpreter capability
test sources now declare their grants; verified `capability_scoping.yr`
runs end-to-end (deny → grant → allow).

[Session35] manifest (Item 3): new top-level `manifest` package builds a
signed, versioned governance manifest. KEY DESIGN CHOICE: the manifest
records the DECLARED effect+capability sets (the contract the checker
verified), which already live on the AST — so it is built from the
type-checked program via `manifest.FromProgram(prog)`, NOT by widening
`CheckResult` to thread computed `usedEffects` out of the checker (the
design's prerequisite framing). Declared is the authority the runtime binds
against in Item 5; the checker guarantees used ⊆ declared. Deterministic
ordering (sorted constructs/grants/effects) makes the canonical bytes — and
thus the signature — reproducible. Ed25519 signing; key from
`YORU_SIGNING_KEY` (hex 32-byte seed, reproducible + deployer-authenticated)
or an ephemeral per-build key (integrity-only); a malformed env key fails
the build loudly. `yoru build` writes `<output>.manifest.json` beside the
binary for all three targets (skipped for multi-file programs, matching the
typecheck-skip policy). Runtime LOADING + fail-closed verification is
deliberately deferred to Item 5; Item 3 only computes/serializes/signs.
Threat-model boundary: the embedded public key gives tamper-evidence
(edit-after-sign is detectable); authenticity against a maliciously
regenerated key requires the runtime to check the key against a
binary-embedded trust anchor (Item 5).

[Session35] audit (Item 4): new top-level `audit` package — an append-only,
hash-chained (SHA-256 over canonical bytes, each entry commits Seq +
PrevHash), thread-safe decision trail. `Entry` records the tool chosen, the
available tool set, declared effects, required perm-caps, allow/deny
decision, denied cap, approval outcome, and a factual `Context{Agent,
GrantedCaps}` — under WHAT AUTHORITY, never WHY (no prompt/reasoning/logits
field; an explicit test enforces this, keeping the model-interpretability
non-goal true by construction). ONE sink: `interp.auditTrail` (propagated to
child interps); agent tool calls route through the interpreter gate
(`InvokeToolJSON`→`evalToolRun`) so a single interpreter-owned trail covers
direct AND agent-driven calls without an `AgentConfig` field. Enforcement +
recording are atomic in `checkToolCapability` (no denial without a record).
Approval outcomes recorded at the real decision points in
`buildApprovalGate`→`recordApproval` (predicate-skipped / non-gated tools
record nothing). `yoru run` gains opt-in `YORU_AUDIT` (env value → correlation
id) writing the trail to `YORU_AUDIT_FILE` or stderr on exit; verified
end-to-end on `capability_scoping.yr` (deny → allow → allow, chain intact).
NOTE: the GAPS per-request Log-PROVIDER scoping (Log.info request_id) is a
separate service-layer concern and stays open; the trail's own correlation id
is done.

[Session35] interpreter.enforceManifest (Item 5): the runtime binds the
manifest and fails closed on divergence. Prerequisite resolved with a
construct-scope stack (`constructScope`) pushed per tool-run body; the
effect-dispatch point (`evalFieldAccess`) calls `enforceEffectAllowed`,
which hard-faults (panic → exit 3, recorded to the trail) on any effect not
in the current construct's manifest entry. KEY SUBTLETY: `FromProgram`
records an entry for EVERY tool (ungoverned ones get an empty set), so the
"governed?" test must key on the DECLARATION (`len(Effects)>0 ||
len(Capabilities)>0`), NOT on entry presence — otherwise an ungoverned tool
gets an empty non-nil frame that enforces zero effects. Caught exactly this
by running the full example suite under enforcement (`llm_file_editor`'s
ungoverned `ListWorkspace` faulted on FS); fixed so ungoverned tools get a
nil "unrestricted" frame that pins the scope without enforcing (so a
governed caller doesn't capture an ungoverned callee's effects).
`manifest.LoadAndVerify(path, trustAnchor)` fails closed on bad signature,
unsupported schema version, or a public key ≠ the expected trust anchor.
`yoru run` binds the type-derived manifest (always-on backstop; safe because
the checker already guarantees used ⊆ declared). The CLI build bakes the
signing public key into the binary as its trust anchor (key generated BEFORE
the build, manifest signed with the same key after); the binary loads +
verifies its sidecar at startup and exits 4 on failure — verified
end-to-end (tamper → "signature verification failed", exit 4). Remaining:
mcp/http templates (same pattern).

[Session35] interpreter.SnapshotValue + stdlib.Checkpoint (Item 6): durable
execution, resolving the serialization wall. DECISION: a checkpoint captures
only the SERIALIZABLE DATA subset (primitives + list/map/object/enum/bytes);
live handles (FunctionVal closures over *Environment, ActorRef channels,
BuiltinVal) fail LOUDLY (`cannot checkpoint a <Type> value`) rather than
silently drop — behavior is recovered from the unchanged source, only data
from the checkpoint. `SnapshotValue`/`RestoreValue` use a TAGGED JSON format
(each node carries its Yoru type) so Object↦Object / Enum-variant / Bytes /
Map-order round-trip faithfully; json.Marshal sorts keys → deterministic
bytes (reproducible checkpoint files). Exposed as a GOVERNED effect: new
`Checkpoint` namespace (typechecker knownEffects + interpreter
runtimeEffects) + stdlib provider (`Checkpoint.save`→`Result[Nil]`,
`Checkpoint.load`→`Result[Option[value]]`, atomic temp+rename). Because it's
an effect, checkpointing is effect-checked / capability-gated / manifest-
bound / trail-recorded like any other — a tool that checkpoints declares
`effect: [Checkpoint]`. Since `main()` must be effect-free, the durable
logic lives in a tool (the governed unit), which matches the whole model.
Verified end-to-end: run 1 commits step 1, run 2 resumes without repeating
it. Remaining (noted in tasks): automatic actor snapshotting, trail-driven
replay (trail records decisions not results), pipeline checkpoint stub,
partition overhead.

[Session35] interpreter.EffectBroker + RunSandboxedTool + sdk/python (Item 7):
the Python SDK adoption wedge. The CRUX (per the surface analysis) is the
effect-RPC-proxy: an out-of-process body performs NO effect directly; it
requests each effect back through the `EffectBroker`, which enforces the SAME
governance as a native tool (effect ∈ the tool's declared set → gate;
recorded to the audit trail; performed via Yoru's own provider). So a Python
`requests.get` is never available — only `yoru.effects.HTTP.get`, and only if
declared. `RunSandboxedTool` is the subprocess transport (JSON-line
stdin/stdout: host sends `invoke`, guest sends `effect` requests + a final
`result`); `sdk/python/yoru_sdk.py` is the guest SDK. Proven end-to-end with
a REAL python3 subprocess: `Crypto.sha256` routed through the gate matches
native + trailed allowed; undeclared → denied, native provider never runs,
Python sees `EffectDenied`. CRITICAL HONEST CAVEAT (must be in docs): the
broker gates YORU effects but does NOT isolate the subprocess from raw OS
syscalls — current guarantee is "a COOPERATING SDK tool is governed
identically to native"; a MALICIOUS body could bypass via raw sockets/files.
True isolation (the "drun" sandbox: namespaces/seccomp/container) is the main
remaining Item 7 work, alongside the TS SDK, compiling SDK decls into
first-class ToolDecls + MCP-export wiring, and the per-invocation cap gate.

[Session35] governance verify pass (4 adversarial reviewers) — fixed 2 real
runtime-enforcement BYPASSES a senior code review found. (1) The value-call
tool path `evalToolRunFromValues` (`let t = MyTool; t.run()`) skipped the
manifest construct-frame push, so a tool invoked as a value ran with its
effect ceiling unenforced. Fixed by extracting the frame push into a shared
`enterToolFrame(name, decl)` helper called from BOTH `evalToolRun` and
`evalToolRunFromValues` — regression test asserts the value-call path now
hard-faults. (2) Three child-interpreter construction sites
(`CallFunctionWithValues` = service/JWT handlers, `callTransformFn` = pipeline
transforms, `evalReceive` = actor receives) were hand-rolled struct literals
that dropped `auditTrail`/`manifestEffects`/`enforceManifest`, so effects run
through those paths were unenforced AND untrailed (violating "no denial
without a trail entry" on the HTTP request hot path). Fixed by routing all
three through `cloneForChild` (which the doc comment already claimed
centralized propagation — now actually true); regression test asserts the
child inherits the trail + enforcement and starts with a fresh construct
scope. Also hardened `RestoreValue` (checkpoints are unsigned) to drop
dangling Map `order` keys and reconcile Order⊆Entries. KNOWN RESIDUAL
(honestly re-scoped in tasks): runtime frame enforcement is at TOOL
granularity — a service/pipeline/agent body's DIRECT effects (not via a tool)
are statically checked but not runtime-frame-enforced; multi-file programs
skip both the typecheck and manifest binding at `yoru run`; built binaries
emit no audit trail. The static effect check + the two bypass fixes keep the
common single-file path sound; the residuals are documented, not hidden.

## Session 40 — agent effect ceiling enforced at runtime and compile time

- [Session40] agent runtime ceiling: each spawned agent invokes its tools through its own child interpreter (`agentToolInvoker`) whose base frame is the agent's manifest entry — transitive containment in `enforceEffectAllowed` then bounds every tool beneath it, declared or minted via `define_tool`, without special-casing either. Closes an escape where an ungoverned tool (no `effect:`) ran unrestricted under a governed agent.
- [Session40] governed agent with no manifest entry: frame with an EMPTY allowed set (deny all) — fail closed, matching `enterToolFrame`'s missing-entry rule.
- [Session40] agent tool calls no longer mutate the parent interpreter's `env`/`constructScope` from the agent goroutine — the per-agent invoker owns that state.
- [Session40] trail `Context.Agent` is now filled for agent-driven tool calls and manifest faults (was always empty).
- [Session40] `agent_crashed` error kind: a panic inside `ag.Run` replies to the pending chat (non-blocking send to its cap-1 channel) instead of leaving the caller blocked until `chat_timeout` (120s). Mesh-retryable (default), since not every crash is deterministic.
- [Session40] checker: `checkAgentDecl` infers an ungoverned tool's effects from its run body (`toolEffects`, reusing `checkGovernedFnBody`'s accounting) and requires them in the agent's set; body type errors of the ungoverned tool are discarded — the tool itself stays ungoverned.
- [Session40] service/pipeline frames fail closed: a governed construct with no manifest entry panics `runtime error: governed <kind> '<name>' has no manifest entry` and is trailed — was a nil (unrestricted) frame, i.e. fail-open, unlike tools.
- [Session40] ceiling inheritance: `inheritingChild` (cloneForChild + a SNAPSHOT copy of `constructScope`) is used only where a delegate is CREATED — actor spawn (snapshot stored in the actor, re-cloned per receive), agent spawn (`base` snapshot feeds the agent, its fallback and its tool invoker; the agent frame is appended, not replacing an outer ceiling), and pipeline transforms. `cloneForChild` itself stays scope-free: triggers and the approval program channel clone a LIVE interpreter from another goroutine, and copying its scope there would be a data race and the wrong ceiling.

## Session 41 — integrity-labels groups 1–2, Cred single-flight fix

- [Session41] labels: `Label` bitmask embedded in the data value types (`labelled`); labelling always copies, never mutates; `labelsOf` deep-scans with a cycle guard; `deepLabel` labels every nested node so extraction (field, index, for-in, match) never launders.
- [Session41] propagation has exactly five points: `applyBuiltin` (single application point for every `*BuiltinVal`, deep-labels the result with the union of argument labels), `evalBinary` (split out of `evalInfix`), `&&`/`||`, `evalPrefix`, `+=`/`-=`, and string/bytes indexing plus the index value. Moving values needs no code — verified by tests before any implementation.
- [Session41] `env()` is a `private` source — missing from the design D5 table; folded into group 3.
- [Session41] Cred single-flight bug (pre-existing, Session 39): the leader sent its value once on a cap-1 channel and never closed it, so with ≥2 waiters all but one blocked forever (hung the stdlib suite at 600s; reproduced with -count=200). Fixed by broadcast — `mintCall{done, val, ok}`, leader sets the result then closes `done`. Second window closed in the same pass: `inflight` delete and cache write now share one critical section, so no goroutine can become a second leader between them (seen 2/200). Deterministic test `Test_Cred_SingleFlight_EveryWaiterReceivesLeaderValue`; 500× stress under -race clean.

- [Session41] group 3: the source/sink table is STATIC, per namespace, in a new dependency-free package `flow` — not declared by providers as design D5 first said. A per-provider table would drop semantics under mocks/`handle` and could not be read by the typechecker (trifecta). Design D5 rewritten to match.
- [Session41] `TestFlowTable_EveryMixedNamespaceMethodIsDeclared` (stdlib): every method of a real DB/FS/Cred/Kafka/Rabbit/Redis/SQS provider must be listed explicitly — it caught DB.exec/transaction and three Cred methods riding the fallback on first run.
- [Session41] handles: builtins inside an effect's returned Object/Result (`HTTP.client(...)`) are wrapped with the namespace's flow, so `c.get` cannot launder. `DB.transaction`'s callback `tx` is built inside the provider and is NOT reachable — task 4.5.
- [Session41] namespaces the runtime knows but the table omits (IO, LLM, Stream, ...) source `untrusted`; a namespace the runtime does not know is not callable at all (resolves to nil), so it needs no rule.
- [Session41] external inputs: service `method`/`path`/`headers`/`query`, path params and body enter `untrusted`; `req.context` (server/middleware-set: request id, verified JWT claims, verified mTLS identity) does not. Handler arg building extracted to `buildHandlerArgs` so it is testable. MCP-exported tools run through `InvokeToolJSONLabelled(name, args, LabelUntrusted)`, which also reports the result's labels (group 6 builds the agent context on it).

- [Session41] group 4 sinks: the check runs inside the effect wrapper at CALL time (not access time) against the innermost governed frame, so a stored `let post = HTTP.post` is still checked where it is called; untrusted is refused first, then private-to-egress; denial returns `Result.Err{flow_denied}` (not a panic — policy, not divergence), never reaches the provider, and is trailed. `flow_denied` is non-retryable in mesh.
- [Session41] handles carry their namespace (`ObjectVal.HandleNamespace`) instead of having their builtins pre-wrapped: the interpreter EVALUATING `h.method` applies the manifest ceiling + flow wrapper, so the right `constructScope` is used even when the handle was created on another interpreter. Replaces the group-3 `wrapHandles` (one mechanism for returned and provider-built handles). Closes a pre-existing hole: `tx.exec` used to skip `enforceEffectAllowed` entirely (only `DB.` access was checked).
- [Session41] provider callbacks run on the CALLING interpreter: the flow wrapper binds each `*FunctionVal` argument to the calling interp (`caller`), and `applyCallback` delegates to it. Closes a pre-existing hole: `DB.transaction` callbacks ran on the root interpreter (`p.Interp`), so under an agent they escaped the agent's ceiling (verified red by disabling the delegation). Safe because the only callback-taking providers (`DB.transaction`, `FS.with_session`) invoke synchronously; `FS` session state stays on `p.Interp` and is only read by the provider, so it is unaffected.
- [Session41] example sweep after group 4: 77 examples, 0 flow denials. Network WAS available (an earlier note here said otherwise — wrong, corrected after checking); what was missing were LLM keys, so agent paths stopped at `llm_not_configured` before any sink.

- [Session41] group 5: `allow_flow:` on `capability` reuses `parseCapabilityRefList` (`.l` or `[.a, .b]`); unknown labels are a checker error at collection. At runtime each tool frame carries `allowedFlows` (namespace → labels) computed from its grants; the INNERMOST governed frame decides — an enclosing agent/service does not veto (services cannot declare capabilities, so transitivity would nullify every grant).
- [Session41] `Label` is a core effect (provider installed in `NewInterpreter`, pure in the flow table, known to checker + runtime, so undeclared use is the ordinary `used but not declared` error and the manifest ceiling bounds it). `endorse`/`declassify` strip deeply without mutating; the reason must be a non-empty String (`label_reason_required`). Its builtins carry `keepLabels` so `applyBuiltin` does not re-add the removed label from the argument.
- [Session41] approval endorsement (task 5.4) moved to 6.5: it only has meaning once LLM-produced arguments carry the agent context label, and it must endorse only the approved ARGUMENTS, never data the tool reads after approval.
- [Session41] `allow_flow` is read from the AST grants at runtime for now; binding it through the signed manifest is task 8.3.

- [Session41] group 6: `agentFlowContext{labels, endorsed}` per spawn, created by `buildAgentForDecl` (now returns it) and touched only on the agent goroutine — no lock. Each chat sets the context to the prompt's labels; every tool call runs `InvokeToolJSONLabelled(name, args, context)` and joins the result's labels; the reply (string or typed Output, and a circuit fallback's reply with the fallback's own context) carries the context.
- [Session41] the response of an egress call (`HTTP.post`) is remote content, so it is `untrusted` and joins the context: a reply after any HTTP call is untrusted. Intended, not a leak — the LLM read that response.
- [Session41] approval endorsement: only an explicit human decision on the channel path endorses (sets `endorsed = tool`); the `when:` skip, `on_timeout: .approve`, transport errors and a missing channel never do. The flag is cleared at the start of every gate pass, so a stale approval cannot leak into a later predicate-skipped call, and it is consumed by the next invocation of that tool. Endorsement zeroes only the ARGUMENT labels — data the tool reads after approval is labelled at its source as usual (`Relay` test).
- [Session41] `ApprovalRequest.Labels`: program handlers get `req.labels`; the CLI prompt shows `[labels: ...]` only when present (unlabelled prompt byte-identical); the webhook body gains `labels` with omitempty.

- [Session41] group 7 trifecta: `checkTrifecta` runs on governed agents only, over each tool's declared-or-inferred effects (`toolEffects`) lifted to namespaces with `flow.Summary` — the same table as the runtime. Exempt: tool in `approval.on_tools`, or a grant with any `allow_flow` on that egress namespace (an explicit decision about the sink). One error per ungated egress tool. No example in the corpus trips it.
- [Session41] pre-existing checker gap closed: `FS`, `Path`, `Fuzzy`, `Diff` were dispatched by the runtime but unknown to the checker, so their use was invisible to effect checking (a tool declaring `effect: [FS]` even errored "declared but never used"). New parity test `TestEffects_EveryRuntimeNamespaceIsKnownToTheChecker` (cmd/yoru) — runtime ⊆ checker. Surfaced and migrated: `main` of llm_file_editor(.yr, _live.yr) and self_minting_agent.yr now declare `FS`; their `within_workspace` / `apply_op` helpers declare `Path` / `Fuzzy`; the book's `safe_read` example (stdlib/fs-and-path.md) declares `[Path, FS]`. llm_file_editor.yr output and its CLI regression test unchanged.

- [Session41] group 8 audit: `Entry` gains `arg_labels`, `denied_flow`, `endorsement` (all omitempty; pre-change fixture `audit/testdata/pre_labels_trail.jsonl` still verifies). `denied_flow` reads `untrusted to HTTP.post`: `->` is HTML-escaped by encoding/json (`\u003e`) and turning escaping off would change the hashed bytes.
- [Session41] tool calls are now call-by-value: arguments evaluated first, under the CALLER's frame; then the capability gate (which records the allowed entry with `arg_labels`); then the tool frame; then the body. Fixes a pre-existing bug — an argument like `Inner.run(body: HTTP.get(u))` ran under Inner's manifest ceiling and faulted for an effect the caller performed (verified red). A denied tool's arguments are now evaluated (standard call-by-value); its BODY still never runs.
- [Session41] endorsements are trailed by the flow wrapper (`BuiltinVal.endorses` replaces `keepLabels`: one marker says "do not re-propagate" and "record this removal"), naming the innermost governed construct; a refused endorsement (bad reason) records nothing.
- [Session41] manifest: `Grant.AllowFlow` signed, schema_version stays "1". With a manifest bound, `allow_flow` is read from the MANIFEST's grants (`manifestFlows`), not the source — the AST-reading path was unreachable once flow checks require a bound manifest, so it was removed.
- [Session41] checkpoint: snapshot nodes carry `labels` (omitempty): unlabelled snapshots are byte-identical, old snapshots restore unlabelled, an unknown label fails loudly (`malformed checkpoint: unknown label "x"`). `yoru audit show` renders `arg_labels=`, `denied_flow="..."`, `endorsed=... reason="..."` only when present.

- [Session41] group 9: flow benchmark baseline (benchmarks/README.md): labelled data costs ~8.4µs/call for a 100-node result, almost all the deep-label copy required by D2; in-place labelling recorded in GAPS.md as a candidate, not done.
- [Session41] `handle()` mocks: methods of a Yoru-object provider are `FunctionVal`s and bypassed the flow wrapper (only `BuiltinVal`s were wrapped) — a mocked `HTTP.get` returned unlabelled data and a mocked `HTTP.post` was never checked. The wrapper now wraps both, running a `FunctionVal` method on the calling interpreter. Found while writing the showcase.
- [Session41] PRE-EXISTING BUG, found from the showcase's audit trail: every user-function call evaluated its arguments TWICE — `evalCall` evaluated them, then `callFunction` re-evaluated the AST (and a nil-valued named arg could be evaluated a third time via the positional fallback). Every effect inside an argument ran twice (two posts, two inserts, two trail entries), exponentially when nested (`wrap(wrap(x))` = 4×). `callFunction` now takes the already-evaluated values. Tests `TestCall_*`.
- [Session41] showcase `examples/showcase/prompt_injection_blocked.yr` + exact-output regression test `TestCLI_Run_ShowcasePromptInjectionBlocked`. Book chapter `governance/information-flow.md`; `Label` row in built-in effects; GAPS.md section on what information flow does not cover.
- [Session41] 9.3 sweep (network available, LLM keys unset to avoid spend): 78 examples, no new flow denials or manifest faults; `spec_gaps/export_demo` fails typecheck identically on committed HEAD (pre-existing, not from this change). Live-LLM agent runs not exercised.

## Session 42 — AGENT-SUBSTRATE §4.1 and §4.2 closed

- [Session42] §4.1 sandbox environment: the SDK guest no longer inherits `os.Environ()`. It gets an allow-list (PATH, LANG, LC_ALL, LC_CTYPE, TZ, TMPDIR), the caller's explicit entries, and `HOME` pointed at a fresh empty per-invocation directory (removed afterwards) so cloud SDKs cannot find ADC/gcloud config under `~`. Verified red against the real environment first: the guest saw VR_BITBUCKET_APP_PASSWORD, KAGGLE_API_TOKEN, KAGI_API, CLAUDE_CODE_MESSAGING_TOKEN, SSH_AUTH_SOCK and more. STILL OPEN: no syscall/filesystem isolation — the guest can read files by absolute path (GAPS.md).
- [Session42] §4.2 the default is no longer inverted, for tools: a tool must declare `effect: [...]` or opt out with `ungoverned: "<reason>"` (mandatory reason, signed into the manifest as `Construct.ungoverned`). `effect: []` is now governed — previously the most restrictive-looking declaration was the one never checked. `EffectsDeclared` (parser) distinguishes `effect: []` from no clause. Agents/pipelines/services stay opt-in; every tool they call is governed.
- [Session42] rejected alternative: inferring a tool's effects as its default declaration. The manifest built at runtime from declarations has no function signatures to infer from, so static and runtime manifests would diverge and trip `CheckManifestDivergence`; inference cannot be the source of truth.
- [Session42] minted tools (`define_tool`): must declare `effect:` (`define_tool_effects_required`), cannot be `ungoverned` (`define_tool_ungoverned_forbidden`), cannot reuse an existing tool name (`define_tool_name_taken` — closes a shadowing bypass: a model could replace a governed `Send` with its own). Validation is all-or-nothing before any registration. A minted tool's declared set is its runtime ceiling (`ToolDecl.Minted`; it cannot be in the signed manifest), still bound by every governed construct above it.
- [Session42] migration: 54 Go tests across 5 packages, 30 example tools in 17 files and 3 doc tools gained effect clauses (body-derived, then checker-corrected where effects arrive through helper functions). The two file-editor examples now endorse their write-back (`Label.endorse`, reason recorded): a file's own content, patched and written inside the sandbox, is an untrusted-to-write flow the policy refuses by default. Self-minting prompts and the book now tell the LLM to declare effects.
- [Session42] manifest builders unified: `FromProgram` is `FromPrograms([prog])`. `FromPrograms` had been dropping `allow_flow` on grants (group-8 bug, masked under `yoru run` by the post-eval rebind) — a parity test caught it along with the new `ungoverned` field.

- [Session42] PRE-EXISTING checker bug, root cause of `spec_gaps/export_demo` failing: `ObjectType.Fields` was never populated — `collectObjectDecl` created the type with an empty map and `checkObjectFields` only validated field types. Every `obj.field` inferred Void, so a fn whose tail is a field (`fn f(c: Circle) -> Int { c.radius }`) failed "must return Int but body may not return a value" and field types were never checked. Fields are now filled at the END of `collectDeclarations` (`fillObjectFields`), so declaration order, exported objects and the multi-file prelude all resolve. Tests `TestChecker_ObjectField*`.
- [Session42] `yoru check` now typechecks the whole program like `yoru run` (shared `typecheckProgram`): a module with imports was checked alone, so effects arriving through imported functions looked "declared but never used" (examples/app/handlers/orders.yr).
- [Session42] `llm_not_configured` message no longer suggests `handle(LLM)`, which does not exist: `no LLM client configured: set OPENROUTER_API_KEY or ANTHROPIC_API_KEY (embedders: Interpreter.SetLLMClient)`. A Yoru-level scripted LLM is planned as part of the eval construct.
- [Session42] the GAPS.md information-flow limits (implicit flows, Log as sink, deep-label copy cost, per-table DB integrity) are left documented, not changed: each is a policy or research decision, not a defect.

## Session 43 — agent-budgets

- [Session43] `budget_tokens` was the per-request max_tokens, not a budget: renamed to `max_tokens`; `budget_tokens` kept as an alias with a checker warning. The checker gained a warnings channel (`CheckResult.Warnings`), printed by `yoru check` and `yoru run` as `<file>: warning: ...`.
- [Session43] `config { budget { tokens, usd, tool_calls, wall, repeat_limit, scope, on_exceeded } }`, strict like `circuit`. Enforcement in `agent` (standalone package): before each completion (cap already reached), after it (actual usage, charged to every active budget before reporting), before each tool call (wall, tool_calls, repeat). No projection — with the 4096 default it would refuse the first call under any small cap.
- [Session43] scope `.chat` resets per chat, `.instance` accumulates per spawned agent — `.spawn` was planned and could not lex (`spawn` is a keyword). A mesh budget is a second budget (`MeshBudget`) on every stage, sharing one usage counter; mesh budgets cannot fall back.
- [Session43] USD from `YORU_PRICES` only; no built-in prices (they go stale silently); unknown price with a `usd` cap fails at spawn (`budget_price_unknown`).
- [Session43] `budget_exceeded` (fields dimension/limit/spent), `loop_detected` (tool/count), `budget_price_unknown`: registry entries, non-retryable in mesh, trail entry (`Entry.budget`, omitempty), `yoru_agent_budget_exceeded_total{dimension}`. `on_exceeded: .fallback(Agent)` answers with a `Degraded` reply, like the circuit fallback. Loop detection compares canonical JSON (whitespace-insensitive), exact otherwise.

## Session 44 — eval-construct

- [Session44] `eval` is a contextual declaration (like `capability`; `let eval = 5` still parses). Syntax `script: [call(Tool, arg: v), reply("x")]` / `live: true` with `runs`/`pass_rate` — the planned `llm: script [...]` is not an expression. `agent` is a keyword token and is accepted as an eval key.
- [Session44] `agent.ScriptedClient` is a real `LLMClient` (closes the nonexistent-`handle(LLM)` gap). Steps are parsed once by `parser.ParseEvalStep`, shared by the checker (unknown tool = compile error) and the runtime.
- [Session44] `RunEval` isolates each run: own trail, scripted client, mocks pushed on the effect stack exactly like `handle()`, and a per-eval `effectCallLog` (recorded by the flow wrapper at the point a provider is actually invoked — the trail records gates and flows, not provider calls) — all restored afterwards. `calls` reads trail gate entries; `never` reads the call log; `denied_flows` reads `denied_flow`. `approvals` expectations deferred.
- [Session44] `yoru eval <file|dir> [--json] [--junit]`: shares `typecheckProgram` and a new `loadProgram` (manifest bind + imports + declaration eval, extracted from `run.go`) so an eval runs under exactly the governance of `yoru run`. JSON indented with two spaces; exit 1 on failure, 2 on type error. Evals are inert in run/build (no-op statement).
- [Session44] `evals/prompt_injection.yr` runs in CI (`TestCLI_Eval_RepositoryEvalsPass`). Writing it, the trifecta check rejected the first draft (an HTTP fetch tool is also an egress, next to a DB tool) — fixed the way a user would, with approval on the egress tools and a program handler. Verified the eval is meaningful: with an approve-all handler it fails with the exact `never`/`calls` messages.

## Session 45 — effect-journal-replay

- [Session45] new package `journal` (hash-chained JSONL, fsync per entry, Verify/Load/Resume/Index), shaped like `audit`. Entries: `{seq, key, kind: effect|live|llm|approval, ns, method, args_sha256, result}`.
- [Session45] keys = instance path + per-instance sequence (`main#3`, `main/agent:Researcher#1#2`, `.../actor:Name#k`); paths from deterministic spawn counters in a shared `journalState`. Agent invokers and actor interpreters get their own path; tool bodies share their caller's.
- [Session45] the effect wrapper journals AFTER the sink check — a replay can never bypass flow policy even with byte-identical arguments (test: same string, now untrusted, is denied). The raw provider result is recorded and labels re-derived on replay. Callback-taking methods are not journaled (their inner effects are); non-serializable results become `live` placeholders; a Token/Secret result stops the run (`journal: cannot record a Token or Secret result`).
- [Session45] LLM completions via a `journalingClient` wrapper per agent; approval decisions journaled with whether a human decided (so endorsement replays correctly). Every interpreter trail write goes through `appendTrail`, which marks `replayed: true` while the journal still has unconsumed entries.
- [Session45] interface: `YORU_JOURNAL` / `YORU_REPLAY` environment variables (like `YORU_AUDIT`) instead of the planned `--journal/--replay` flags — one `Interpreter.JournalFromEnv` serves `yoru run` and all three build templates, and no flag collides with the program's `args()`. A broken replay journal is refused (`journal is broken at entry N`). `yoru journal verify|show`.
- [Session45] PRE-EXISTING: `yoru build` executed the program's top-level statements at build time (`EvalProgram` used to collect declarations) — an `HTTP.post` at top level would have hit the network while compiling. `EvalProgram` is now `LoadDeclarations` + `runStatements`; build uses only `LoadDeclarations`.
- [Session45] PRE-EXISTING (found by the record/replay sweep): `SnapshotValue` corrupted non-UTF-8 strings (JSON replaced invalid bytes with U+FFFD), silently breaking `Checkpoint` of binary data held in a String. Such strings are now `enc: "base64"`; valid strings serialize byte-identically.
- [Session45] PRE-EXISTING: `ObjectVal`/`EnumVal.Inspect` printed fields in Go map order, so the same value printed differently between runs. Fields now print sorted.
- [Session45] sweep: 75 examples recorded and replayed — 69 identical, 0 divergences, 6 differing only in concurrent print interleaving or Go-measured timings (documented limits).

## Deferred Tests

## Session 39 — Cred effect (AGENT-SUBSTRATE §4)

[Session39] language.effects: `Cred` effect added; the anti-EXEC rule from
AGENT-SUBSTRATE §4.1 is recorded as a standing constraint — NO EXEC/PROC
effect may be introduced, under any name, because a holder can produce the
observable behavior of any effect it did not declare, reducing the signed
manifest to a claim it cannot back. EXISTING TENSION (accepted, not resolved
here): `stdlib/subprocess.go` already registers a "Subprocess" effect that
functionally IS that EXEC effect (arbitrary PATH-resolved execve with
inherited environment). Two independent external reviews (deepseek-v4.1-flash,
mimo-v2.5-pro via crush) confirmed the contradiction, and deepseek additionally
found MaxOutputBytes bounds memory only AFTER the child exits (bytes.Buffer
grows unbounded during Run) and os/exec's copy-goroutine can block Run past
the deadline when a grandchild holds the pipe. Subprocess's long-term shape
(allowlist, env scrubbing, removal from defaultKnownEffects) is deferred —
recorded so whoever hits this next does not re-litigate why the easy path was
refused.

[Session39] stdlib.CredProvider (Q4 of §4.3): a tool declaring
`effect: [Cred]` does NOT also declare FS or ENV. The provider's own IO
(ADC file reads, OAuth2 token endpoint, GCE metadata server, Secret Manager)
is infra-side, not tool-side — same precedent as DBProvider reading DB_URL
and opening sockets. Requiring FS alongside Cred would leak the bound exactly
as §4.1 prohibits: the manifest would record [Cred, FS] while the tool cannot
perform arbitrary filesystem access. Enforcement of the narrowness: Cred
methods take only audience/scope/secret-name strings, never paths or env
names; which cloud/account/impersonation is deployment config (CredResolver /
GoogleCredResolverFromEnv), not program-visible.

[Session39] interpreter.TokenVal/SecretVal (Q3 of §4.3): credentials are
opaque in BOTH layers. Runtime: Inspect renders `Token(<redacted>)`, so
valueToGo's Inspect fallthrough makes JSON redaction BY CONSTRUCTION, and
SnapshotValue's default branch refuses them at the checkpoint boundary
(fail-loud, not silently dropped). Typechecker-level rejection of
serialization attempts is deferred (a compile error on
`"Bearer " + tok` string concat would need expression-kind tracking); the
runtime redaction covers the transcript-leak threat §7 names. The one
sanctioned consumer is HTTP header attachment: parseHeadersArg accepts
*TokenVal as a header value; *SecretVal is rejected there (a secret is never
a header).

[Session39] stdlib.cred_google.go: zero cloud SDKs. The Google resolver
speaks raw net/http against oauth2.googleapis.com, the GCE metadata server,
and Secret Manager (endpoints configurable for tests after the hardcoded
Secret Manager URL caused a test to hit the REAL endpoint with a fake token —
typed here as the reason SecretsURL exists). InstallAll installs Cred
ALWAYS: with no credential source every call fails TYPED
(cred_resolver_unconfigured / cred_resolver_failed), never silent — mirrors
the DB_URL loud-failure policy. Tokens cache in the provider instance
(50-minute TTL); secrets NEVER cache (no known expiry clock; extra plaintext
copies widen the surface opacity narrows).

[Session39] naming: the effect is `Cred` (TitleCase, matching
Subprocess/Checkpoint convention), not §4.2's all-caps `CRED` — the runtime
requires namespace and effect string to be identical, and Cred.* matches the
doc's own call-sites.

## Session 39b — Cred post-review hardening (crush/deepseek-v4.1-flash)

External review verdict was request-changes with 2 blockers + 6 should-fixes.
All resolved, test-first:

[Session39b] interpreter.evalInfix (BLOCKER): `"Bearer " + token` fell
through the infix fall-through to a silent Nil — the exact silent-no-op
class this repo prohibits (GAPS Tier 3), and my own §4.2-shaped tests had
blessed the idiom. Opaque credentials are now LOUD on every non-equality
operator: Token → `token_concat_invalid`, Secret → `secret_use_invalid`,
messages name the sanctioned path (Cred.fetch_authed / header map) and
never carry the payload. Equality/inequality stays sanctioned via Equals
(§4.2 "compared, nothing else").

[Session39b] stdlib.Cred.fetch_authed (BLOCKER): the token had NO working
consumer — parseHeadersArg still required String, so DECISIONS.md claimed an
acceptance that did not exist. The sanctioned consumer is now a PROVIDER
METHOD: `Cred.fetch_authed(url, audience?)` mints + sends the GET with
`Authorization: Bearer <tok>` in one call; the raw token never exists as a
Yoru String value. End-to-end test through an httptest server pins the
exact header. Header-map attachment of TokenVal remains future work (needs
parseHeadersArg widening + typechecker awareness); fetch_authed covers the
§4.2 use case without it.

[Session39b] stdlib.cred_google.go: deployment-configured ALLOWLIST
(AllowedAudiences/AllowedScopes/AllowedSecrets prefixes; nil = unbounded
back-compat, empty = deny all) checked BEFORE any network call, failing
closed with the typed kinds — §4.2's "whole value": narrow in surface AND
in reach. Broken GOOGLE_APPLICATION_CREDENTIALS now yields a POISONED
resolver carrying the construction cause (unreadable / not-JSON / missing
refresh_token) — the failedDBDriver precedent; "no resolver configured"
for a configured-but-broken path misled operators. YORU_TEST_TOKEN_URL /
YORU_TEST_METADATA_BASE / YORU_TEST_SECRETS_URL make the suite hermetic
(InstallAll tests were POSTing fake secrets to the real token endpoint).
Secret Manager's cloud-platform access token is cached resolver-side
(50min) — secrets stay uncached, the FETCHING TOKEN is infra. Secret-name
URL-path-escaped. mint() single-flights (mintFn outside the cache lock;
concurrent same-key mints collapse to one resolver call; failed mints are
not cached and waiters self-retry).

[Session39b] spec divergence recorded (review nit): §4.2's optional
`impersonate` and secret `version` parameters are NOT implemented —
impersonation is deployment config by design (a program-visible
impersonation chain would let a tool redirect itself at another account),
and secrets pin versions/latest. If version pinning is ever needed it
belongs in the capability grant, not the call.

## Session 39c — Cred impersonation (the §2 shape, verified against REAL Google)

The post-review state was still unusable for the doc's own scenario: §2's
session began every operation with `gcloud auth print-identity-token
--impersonate-service-account=$SA --audiences=$AUD`, which is the IAM
Credentials API — absent from the resolver. Verified live BEFORE building:
`gcloud auth print-identity-token --audiences=...` itself fails with an
authorized_user ADC ("Invalid account type") — NEITHER gcloud nor Yoru can
bind an audience to a user ADC; the audience-carrying token only exists via
iamcredentials:generateIdToken impersonating a service account. This is the
reviewer's exact claim, proven.

[Session39c] stdlib.cred_google.go: third identity path. GoogleCredConfig
gains Impersonate (target SA, from GOOGLE_IMPERSONATE_SERVICE_ACCOUNT — the
variable gcloud's own chain honors) and IAMURL (test override; default
iamcredentials.googleapis.com/v1). IdentityToken order: poison → allowlist
→ impersonate (when configured) → refresh mint → metadata. The delegating
access token uses scope cloud-platform — auth/iam alone is rejected
invalid_scope for authorized_user refresh (verified live, 2026-09-28).
generateIdToken body is {audience, includeEmail:true}; GCP 403s (missing
roles/iam.serviceAccountTokenCreator) surface their message typed. Allowlist
applies BEFORE any network call, unchanged. Metadata+Impersonate fails typed:
there is nothing to delegate FROM.

VERIFIED LIVE against real Google endpoints (2026-09-28): a Yoru `yoru run`
program minted an identity token for SA
sa@example-project via the user's own ADC — the same
operation as the gcloud command, through the governed effect (typed Result,
opaque Token, manifest, audit). The live test is committed env-gated
(YORU_LIVE_GOOGLE=1) and passes in 0.5s. `Cred` is now usable for the doc's
actual workload, not only its plumbing.

- Unicode identifiers (deferred to Phase 1)
- Multiline string literals (deferred to Phase 1)
- Numeric separators like 1_000_000 (deferred to Phase 1)
- Hex/octal/binary literals (deferred to Phase 1)

[Session35] cmd/yoru.run + interpreter.BuildManifest (multi-file governance):
`yoru run` previously skipped BOTH the typecheck and `BindManifest` for
imported (multi-file) programs, leaving multi-file governed code ungoverned at
runtime — the exact surface the manifest exists for. New
`interp.BuildManifest()` constructs the manifest from the interpreter's FULL
merged declaration maps (entry + imported), and run.go binds it after
ProcessImports+EvalProgram for the multi-file case (single-file still binds
earlier via `FromProgram` so top-level tool calls stay enforced). Now a
multi-file governed tool whose body exceeds its declared effects hard-faults at
runtime (`TestCLI_Run_MultiFile_ManifestEnforced`); a within-manifest tool runs
clean. REMAINING: multi-file STATIC typechecking — the checker is not
import-aware (the original reason the check was skipped), so multi-file relies
on the runtime backstop rather than compile-time detection; making the checker
merge imported ASTs is a separate item.

[Session35] docs close-out + construct body frames (governance):
DOCS: new `docs/book/src/governance.md` — the canonical governance reference
(the seven layers, the perm-cap vs ref-cap disambiguation table, manifest +
audit-trail formats, and a precise "Threat model and honest boundaries"
section stating what is NOT guaranteed: sandbox-not-isolated, tool-granularity
enforcement, multi-file-static). Added to the book SUMMARY. Rewrote
`capability-scoping.md` for the current model (declared grants, fail-closed
`with_capability` — the old "capability names are arbitrary strings" was false
post-Item-2). Added a ref-cap vs perm-cap naming note to `docs/SPECS.md §2.2`.
Removed the DICOMweb vapor: the `DicomIngestion` pipeline + the §10 healthcare
worked examples were generalized (no dicom/fhir/hl7/patient/clinical terms
remain in SPECS). Reconciled GAPS.md (Int+= closed; mTLS/Log/partition carry a
governance cross-reference; GAPS stays the SoT). mdbook builds clean.
BODY FRAMES: closed the verify-pass residual where only tools invoked from a
body were enforced, not the body's own direct effects. New
`enterConstructFrame(kind, name, declared)` + `CallGovernedHandler` — the
service layer (`server.go`) now runs handlers through it, so a handler's DIRECT
effect exceeding the service's manifest hard-faults
(`service 'S' performed effect 'X' not in its manifest`). `evalPipeline` pushes
a pipeline frame so source/sink direct effects are bound too. Agents need no
frame (no direct-effect body). Remaining: pipeline transform stages (child
interpreters; static-checked, low value).

[Session35] service.GoRequestToYoru (mTLS client identity — GAPS Tier 3 / 2d):
under mTLS the verified client certificate's identity is now exposed to Yoru
handlers via `req.context` — `client_cert_cn` (Subject CommonName) and
`client_cert_san` (comma-joined DNSNames) — read from
`r.TLS.PeerCertificates[0]` ONLY when the server verified the chain
(ClientAuth = RequireAndVerifyClientCert), so a handler can trust the values
without re-checking. This enables cert-based authz — e.g. a route that gates
on `req.context.get("client_cert_cn") == "billing-service"`. Test:
`TestService_HTTPS_MTLS_ClientCertIdentityInContext` (end-to-end with a client
cert CN). Closes the last substantive open checkbox in the governance change.

[Session35] interpreter.enforceEffectAllowed — TRANSITIVE CONTAINMENT (verify
pass #2, senior code review found the P0). SUPERSEDES the earlier
innermost-frame-only design ("a governed caller doesn't capture the callee's
effects"): that let a governed construct escape its effect ceiling by
delegating the effect to a tool (a service declaring only [DB] could perform
HTTP by calling an HTTP tool — the tool's inner frame allowed it and the outer
service ceiling was never consulted; confirmed by execution). Fixed:
`enforceEffectAllowed` now iterates EVERY governed frame on the stack — the
effect must be permitted by all of them (a nil/unrestricted frame imposes no
ceiling but does not lift a governed caller's). So a construct's declared
authority must cover the union of what it does directly plus what the tools it
invokes do — which IS the "declared authority matches runtime behavior"
guarantee. Regression: `TestInterp_Manifest_ToolDelegationBypass_Closed`
(fault) + `..._WithinCeiling_OK` (legitimate delegation runs). Full suite +
examples green under the stricter rule — no construct in the corpus
transitively exceeded its ceiling. Also hardened `cloneForChild` to CLONE the
`capabilityStack` slice (was aliasing the parent's backing array — latent
concurrency fragility the reviewer flagged). Residual (MEDIUM, documented): a
top-level tool call in a MULTI-FILE program runs before the post-import
manifest bind (`run.go`); no shipped example uses that shape, and main/service
tool calls (the common shape) run after the bind.

## Session 46 — governed-mcp-client

- [Session46] `mcp_import` is a contextual declaration (like `eval`). The author declares effects, `returns:` labels and `sink:`; nothing the server says about itself is trusted except what was pinned. Tools the server advertises but the declaration omits are never registered.
- [Session46] imported tools live in `toolDecls` under the qualified name `Import.tool` (with `ImportedFrom`/`RemoteName`), so the capability gate, manifest constructs, agent containment, trifecta check and approval `on_tools` all treat them as ordinary tools. The LLM sees `Import__tool` because provider tool names cannot contain dots; approval requests are mapped back to the qualified name.
- [Session46] connect is lazy (first spawn of an agent using the import, or first schema request) and memoized per interpreter tree; a failure is memoized too, so a refused server stays refused for the run. Spawn returns the failure as `Result.Err`, before any LLM request.
- [Session46] the pin is sha256 over canonical JSON of {name, description, inputSchema}; Go's map-key ordering makes property order irrelevant. The lock stores the reviewed description beside the hash so `yoru mcp lock --update` can show a text diff; a plain `yoru mcp lock` refuses to re-pin a changed tool.
- [Session46] a bound manifest carrying `mcp_pins` wins over `yoru.mcp.lock`: a built binary trusts its signed pins, so re-pinning the lock after the build cannot launder a rug pull. `yoru run` binds a type-derived manifest without pins and reads the lock.
- [Session46] an imported call is an egress by default (refuses `untrusted` and `private` arguments); `sink: .write` refuses only `untrusted`. The result is always `untrusted`, plus `private` when declared. The call is journaled under the import name, so replay never contacts the server.
- [Session46] HTTP `auth:` must be a `Cred` call evaluated by the interpreter at connect, so the secret stays an opaque value, is governed like any effect, and is resolved once per connection; it never reaches the trail.
- [Session46] the stdio server gets `sandboxEnv` (allow-listed variables + empty temp HOME). This is environment isolation, not an OS sandbox; documented in the chapter's limits.

## FS governed outside main() (2026-10-17, from the F6 brain work)

[FS-governed] Session 22 kept FS out of the typechecker's known effects so a
script could read files at top level without `effect [FS]`. Side effect found
in use: a governed `tool` (or a helper fn it calls) could read and write files
without declaring FS, so `used ⊆ declared` and capability authorization did not
cover the filesystem — the gap a capability-gated agent most needs closed.
FS is now a known effect. It stays ambient in `main()` and at top level
(Session 22's intent is kept); everywhere else it is governed like HTTP: an
undeclared FS in a fn or governed construct is a compile error, and a tool's
capabilities must authorize it. The only book example affected was the sandbox
helper `safe_read`, which now declares `effect [FS]`.

- [Session47] Parser: a statement ends at a newline, `;` or the closing `}` — two statements on one line were accepted, so a forgotten operator (`return a + ": " to_string(b)`) silently became a `return` plus dead code. Enforced by comparing token line numbers in the three statement loops (`expectStatementBoundary`); `NEWLINE` stays discarded so multi-line expressions are unaffected. Applies to declarations too (`fn a() {} fn b() {}` on one line is an error).
- [Session47] Checker: assigning (`=`, `+=`, `-=`) to a non-`mut` binding is `cannot assign to immutable binding '<name>'` — `Binding.Mutable` was written and never read, so `let` was reassignable despite the book. Immutable: `let`, fn/lambda params, destructured names, match-arm bindings; mutable: `mut`, `for` variables. Top-level `let` was predeclared as `val` only to approximate this; it now takes its declared capability like any `let`, and an explicit `val` keeps its own error. Runtime enforcement (paths the checker does not see) is T8.
- [Session47] Checker: `x = v` requires `v`'s type to match `x`'s binding type (`type mismatch: expected <T>, got <U>`, the same wording as an annotated `let`). Unknown on either side passes (runtime-checked); Void on either side passes because the checker still uses Void for some unresolved expressions. A `mut` initialised with `nil` and no annotation is `<unknown>`, so it can take any later value; `mut x: Int = 1` then `x = nil` is an error. Top-level `let`/`mut` with an annotation are predeclared with that type; unannotated ones stay unknown until top-level statements are checked (T5). `+=`/`-=` operand types are T3.
- [Session47] Checker: binary operators require both known operand types to be the same and to support the operator — `+` Int/Float/String/Bytes; `- * / %` Int/Float; `< > <= >=` Int/Float/String; `== !=` any type, plus `nil` on either side. Error `operator '<op>' cannot be applied to <T> and <U>` (also for `+=`/`-=`, against the binding's type). No implicit Int↔Float coercion: `float(n)`, `int(x)`, `round(x)` are the explicit conversions. Unknown/Void operands pass and are left to the runtime (T6). Lists compare structurally, so `[<unknown>]` matches any list. Runtime gained the cases the checker now accepts: Float `%` (`math.Mod`, `% 0.0` → `div_by_zero`), Float `<=`/`>=`, String `< > <= >=` (byte-wise).
- [Session47] Numbers: `FloatVal.Inspect` prints plain decimal for 1e-4 ≤ |x| < 1e21 (JavaScript's range) and always shows a decimal point on whole values (`5.0`, `1500000.0`); exponent form outside the range. `%g` printed `5` for `5.0` and `1.5e+06` for `1500000.0`. `int()` / `float()` parse the exact string with `strconv` — no whitespace trimming, no prefix reads (`int("12abc")` was 12, `int("1.9")` was 1). Int `+ - * /` and `+=`/`-=` are checked: overflow is `runtime error: integer overflow in '<op>'` instead of wrapping (money is kept in Int cents). Division by zero keeps returning `Result.Err{div_by_zero}` (Session 19).
- [Session47] Calls: a direct call to a declared function is checked for arity (`function '<f>' expects <n> arguments, got <m>`, `<lo> to <hi>` with defaults), argument types (`argument <i|'name'> of '<f>': expected <T>, got <U>`), unknown names (`function '<f>' has no parameter '<p>'`) and missing required names (`function '<f>' is missing argument '<p>'`). A local binding shadows a global function and is not checked. A lowercase call that is neither a binding, a declared function nor a builtin is `undefined function '<f>'`; uppercase callees stay runtime-resolved. The checker's builtin table (`typechecker/builtins.go`) cannot import the interpreter (dependency direction), so a two-way parity test in cmd/yoru keeps it equal to the runtime's lowercase `BuiltinVal`s. Runtime: calling an undefined name or a non-callable value panics instead of returning nil.
- [Session47] Checker: top-level `let`/`mut`/expression/destructuring statements are checked in source order before declaration bodies; each top-level binding takes its inferred (or annotated) type, so functions see it. Exported top-level `let`s are unwrapped. Duplicate top-level names are `'<x>' already declared in this scope`. Top-level code is NOT subject to main()'s no-unhandled-effects rule: main() must be effect-free, so the top level is the only place a script can perform effects (10 examples do: Time.sleep, HTTP, Kafka, ...); applying the rule would leave effectful scripts nowhere to live. `CheckSourceWithHostGlobals` lets an embedder's injected names (`Env().Set(...)`) count as known; `EvalSourceInto` passes the interpreter's global names. Runtime-behaviour tests that need ill-typed source use `EvalSourceRaw` (no checker).
- [Session48] Runtime: `evalBinary` panics `runtime error: cannot apply '<op>' to <T> and <U>` for any operand pair it does not implement; only `==`/`!=` compare across types (always `false`/`true`). The checker passes unknown operand types (provider results, `ask`/`chat` replies) to the runtime, so the runtime check is the one that catches them.
- [Session48] Runtime: one binder (`bindArguments`) serves direct calls, calls through a binding, methods and callbacks from builtins. Positional arguments fill parameters in order, named ones by name; `self` is not counted. Too few/many, an unknown name or a missing required parameter panic with the checker's wording prefixed by `runtime error:`. An explicit `nil` argument is kept (it used to be swapped for the default). Defaults are evaluated in the callee scope, so `fn f(a: Int, b: Int = a)` works.
- [Session48] Runtime: the environment records immutability per binding. `let`, parameters, destructured names and match-arm bindings are immutable; `mut` and `for` variables are not. Redeclaring a name with `mut` in the same scope makes it mutable (`Set` clears the flag). Assigning an undefined name panics instead of doing nothing.
- [Session48] Runtime: reading an undefined identifier panics `undefined variable '<x>'` (calls keep `undefined function '<f>'`). Hidden import names and non-exported names now fail loudly where they used to read as `nil`.
- [Session48] Runtime: each block statement records its position; a call restores the caller's position on normal return only, so a panic reports the innermost failing statement and a panic after a call returns reports the caller. Statement positions use a type switch on the four common statement types before the reflection fallback.
- [Session48] Checker: postfix `?` yields the first type argument of `Result[...]`/`Option[...]`, and `a ?? b` yields it too (or `b`'s type when `a` is a known non-wrapper). Generic types are still stored as `BuiltinType` with the full name, so the unwrap parses the name with bracket depth.
- [Session48] Strings: `len`, `char_at`, `index_of`, `slice` count Unicode code points (the book says String is UTF-8; byte indexing returned half a code point for `ñ`). Byte length is `Bytes.from(s).len()`. Cost: O(n) per call on non-ASCII strings; accepted for correctness.
- [Session48] Parsing: `int()`/`float()` stay strict and loud (runtime error); `parse_int`/`parse_float` return `Result` with kind `parse_failed` for untrusted input. Two names rather than changing `int()`'s return type, which would break every caller.
- [Session48] Slicing clamps out-of-range bounds (`slice("abc", 0, 99)` is `"abc"`) for strings, lists and bytes, as before; documented instead of made loud, because clamping is the expected contract for slices (Python, Go's strings helpers) and changing it would break callers. `char_at` and list indexing are point accesses and stay loud.
- [Session48] Checker: pure core builtins have signatures (`typechecker/builtins.go` `builtinSigs`); the rest stay name-only in `knownBuiltins`. `min`/`max` require both arguments of the same type; `abs`/`min`/`max` return their argument's type.
- [Session48] Lexer: exponent floats (`1e3`, `2.5E-3`) and hex ints (`0xff`). An `e` not followed by digits is not consumed, so `1e` is `1` then identifier `e`.
- [Session48] Collections: `xs[i] = v` / `m[k] = v` on a `mut` binding is value semantics — the binding gets a copy with the element replaced (Swift-style); other bindings keep the old value, matching "maps and lists are values". `m.get`/`m[k]` keep returning `nil` for a missing key (the language's absence value; `??` and `m.has` are the documented tools) rather than `Option`, because examples rely on `m.get(k) ?? default`. `find` returns `Option` (it had no users). Mixed-type list literals are allowed with an unknown element type: SQL parameter lists are mixed by nature, and rejecting them broke the DB conformance suite.
- [Session48] Objects: a typed literal must give every field without a default, no undeclared field, and primitive fields of the declared type — checked statically and again at runtime (runtime checks only Int/Float/String/Bool, the checker checks resolved types; an `Option[T]` field accepts `nil`, no Int→Float widening). Reading an undeclared field of a declared type, or a missing module export, is an error; bare records/decoded JSON/`Error` keep `nil` for a missing key like maps, because agent code reads optional JSON fields that way.
- [Session48] Objects: field assignment follows the collection rule — rejected through `let`, and through `mut` it rebinds the variable to an updated copy (aliases keep the old value). `self` in impl methods is immutable; actor `self.state` keeps in-place mutation because actor state is the one mutable cell by design.
- [Session48] Impl methods close over the global scope, not the caller's environment — the old dynamic scoping let a method read the caller's locals (the book example `u.display()` inside an impl only worked because of it). The checker now checks impl bodies with `self` typed as the target, requires every protocol method, rejects unknown protocols/targets, and types method calls (arity, return type) through delegates.
- [Session48] Actors: an unsupervised actor's crash reason is kept on its ref and appended to the `actor_stopped` message a pending `ask` receives, so a crash inside a receive is visible instead of an opaque "stopped before replying".
- [Session48] Enums: constructions are validated like object literals (variant exists, named fields declared, required fields present, primitive types match; positional args fill fields in order; a bare `Status.Active` for a variant with fields is a missing-field error) — statically and at runtime.
- [Session48] Match: exhaustiveness is checked when the subject's type is a declared enum, `Result[..]` or `Option[..]`; guarded arms cover nothing; unknown variant names in patterns are errors. Bindings take the variant field / type-argument / subject type. Patterns may bind fewer fields than the variant (prefix binding, kept for existing code) but never more. Arm types must agree; `nil` arms, unknown and void arms do not trigger the check (void wins, unknown/mixed-nil yields unknown) to avoid false positives on statement matches and Option-returning arms. A non-Bool guard is a runtime panic instead of "false".
- [Session48] Checker: an operator error makes the expression's type Unknown so one mistake reports once instead of cascading into return/arm mismatches.
- [Session48] Control flow: no truthiness — `if`/`while` conditions and `&&`/`||`/`!` operands must be Bool, statically and at runtime (the old rules disagreed: `if 3` was true while `while 3` was false). Unary `-` requires Int/Float and panics on MinInt64 overflow.
- [Session48] Control flow: an `if` with `else` unifies its branch types like match arms; an `if` without `else` is Void; branches/arms ending in `return`/`break`/`continue` diverge and are excluded from unification. `break`/`continue`/`return` are accepted as match arm bodies (parsed into a one-statement block). The checker tracks loop depth, reset at fn and lambda boundaries, and rejects `break`/`continue` outside a loop.
- [Session48] Result/Option: `Ok`, `Err`, `Some` are builtin constructors and `None` a builtin value (user definitions shadow them), matching the pattern names. `?` unwraps Some and propagates None like Ok/Err.
- [Session48] `?` rule: propagation is allowed only out of a function declared to return Result/Option, or out of a lambda without a declared return type. The checker rejects violations when the operand is statically Result/Option (and at top level); the runtime panics when an Err/None reaches the end of a named function that returns something else (including `main` and functions with no declared return type) or the top level, naming the function and the error. This keeps `(a / b)?` ergonomic while closing the hole where an `Int` function returned an `Err`.
- [Session48] Checker: an undefined uppercase call is an error unless it is a declared actor message name (`c <- Add(n: 1)`); field access on Int/Float/String/Bool/Nil/lists and on enum fields no variant declares is an error; non-tail `return` values are checked against the declared return type (the lambda's own type inside a lambda).
- [Session48] Lambdas: a lambda (and a named fn used as a value) has type `Function` carrying its signature (`FnType`, whose TypeName is now "Function"); calls through `let`-bound function values are arity/type checked, and the inferred result is the declared or body type. `Function` is also a writable annotation for parameters, returns and fields; it records no signature, so calls through it are runtime-checked only.
- [Session48] Closures: per the book, a lambda cannot reassign a binding captured from an enclosing scope — checked statically (closure scope boundary) and at runtime (call environments of `<lambda>` values are marked, `Assign` refuses to cross them). Reads stay by-reference. Named functions are not closures for this rule, so top-level `fn`s updating top-level `mut` state keep working.
- [Session48] Protocols: an `impl P for T` must match P's methods exactly — same non-self parameter count and types, same return type with `Self` read as T, effects a subset of the protocol method's, no extra methods. A method defined twice for a type is an error. A protocol name is a type (`ProtocolType`): arguments must implement it (nominally via `impl P for T`, or through a delegate), calls are typed by the protocol signature; `typesMatch` treats protocol types leniently elsewhere.
- [Session48] Methods: calling a method records its declared effects in the caller; `Type.method(args)` calls a self-less impl method (runtime + checker). Unknown type names in function parameters/returns are errors; `Request`, `Response`, `Result`, `Option`, `List`, `Map`, `Object`, `Actor`, `Error` are known umbrella names that stay unchecked (TypeUnknown), because existing code uses them loosely (Actor state defaulting to nil, `Object` returns of specific objects).
- [Session48] Custom effects: calls `E.op(...)` on a declared `effect E { ... }` are checked like function calls against the operation signature (unknown operation, arity, argument types, return type). An inline record handler in `handle(E) { using: {...} }` must supply exactly E's operations; non-literal handlers stay runtime-checked, and a missing operation at run time panics naming the effect and operation.
- [Session48] Actor messages: a message is validated against the target actor's receive blocks at send/ask time (unknown receive, arity, missing/unknown argument, primitive argument types), by the checker when the target's actor type is known and always at run time; positional arguments bind in parameter order. With an untyped target the checker only requires that some actor declares the message. `.ask(M)` is typed `Result[T, Error]` from the receive's `-> T` (a receive returning Result passes through), and asking a receive without a reply type yields `Ok(nil)` instead of the body's last value.
- [Session48] Pipelines: stage expressions are always type-checked; the checker follows the element type from the source (`List.of(xs)` reads as `xs`) through each transform's parameter and declared return type (Result/Option and undeclared returns become unchecked), and reports non-function transforms, non-list sources and `partition` < 1. The runtime mirrors these checks, calls a function sink with the whole list, and applies one per-stage rule (`applyStage`: nil/None dropped, Some unwrapped, with `on_error:` Ok unwrapped and Err dropped) in serial and partitioned runs; partitioned results keep source order instead of being sorted by their printed text.
- [Session48] Parser: an unknown `name:` inside a pipeline is one error naming the stage and listing the valid ones, and its expression is skipped so parsing recovers; any other stray token is an error instead of being skipped silently.
- [Session48] Checker: `X.run()` on an uppercase name that is no pipeline, tool, mesh, agent, type, effect or callable is an error, deferred to the end of the file and suppressed when the file calls `define_tool` (tools minted at run time are legitimately unknown statically).
- [Session48] Tool calls: `T.run(...)` validates its arguments against `input { ... }` — unknown inputs, too many positional arguments, missing required (non-Option, no default) inputs and wrong primitive types return `Result.Err{kind: "tool_input_invalid"}` at run time (tool failures are Results, never panics) and are reported by the checker. The checker does not give `T.run(...)` a static type, because the value is the success value or a `Result.Err` (denial, invalid input/output). Literal input defaults are emitted as the JSON Schema `default` through an optional `FieldDefaulter` interface so existing `FieldLike` implementations need no change.
- [Session48] Evals: a chat that returns `Result.Err` fails the eval (`chat failed: <kind>: <message>`, reported once) unless the eval declares the new `error: "<kind>"` expectation; other expectations are still checked. Script `call(Tool, ...)` arguments are checked against the tool's inputs like `T.run(...)`.
- [Session48] Agents: every `tools:` entry must be a declared tool; an agent name is a type; `.chat(...)` is typed `Result[String, Error]` unless the agent has an `output { ... }` block or a circuit/budget fallback (then the success value can be `<Agent>.Output` or `Degraded`, so it stays unchecked).
- [Session48] MCP server: tools/list serializes the full tool.PropertySchema (enum, anyOf, nested properties, items, default) instead of a type-only projection. A call to an unknown tool is a JSON-RPC error -32602 (MCP 2024-11-05 lists unknown tools as protocol errors; recalled from the spec, not re-read this session), while argument and execution problems stay `isError` tool results the model can read.
- [Session48] MCP HTTP transport: `transport: .http(port: N)` serves JSON-RPC over POST (any path), 202 for notifications, an `Mcp-Session-Id` on initialize, requests serialized by a mutex (Server state is single-session); `auth: .api_key` requires a bearer key from `YORU_MCP_API_KEY` and the binary refuses to start without it. Unknown transports, `.http` without a port, auth schemes other than `.api_key`, and `.api_key` over stdio are checker errors.
- [Session48] CLI: `yoru build` accepts `-o` for `--output` and rejects unknown flags instead of skipping them. Eval scripts and `calls:` accept qualified imported tool names (`Calc.Add`), mapped to the LLM wire name `Calc__Add`.
- [Session48] Interpreter: parameters declared Int, Float, String or Bool are type-checked when a call binds them (every call path goes through bindArguments), with `argument 'x' of 'f': expected T, got U` — calls the checker cannot see (lambdas in bindings, provider handlers, callbacks) otherwise let a wrong value travel until an unrelated operator failed. Compound and user types are not checked at run time yet; an untyped parameter accepts anything.
- [Session48] Label: a reason that is missing, empty or only whitespace is refused — by `yoru check` for literals, by the runtime (`label_reason_required`) otherwise — because the reason is the only record of why a flow was permitted.
- [Session48] Service runtime: `yoru run` starts every declared service (sorted by name, all constructed before any listens, a shared host:port is an error, the first listener failure ends the run); `yoru build --target http` keeps its one-service rule. Middleware is resolved once in NewServer and any unknown name, form or argument is a startup error — new `RegisterCheckedMiddleware` lets Go factories return their own error, `RegisterMiddleware` stays source-compatible and treats a nil middleware as an error.
- [Session48] Service requests: a known path with the wrong verb is 405 with `Allow`; when the handler declares `body`, an empty body is 400 `request body is required` and invalid JSON is 400 `invalid JSON body`, both before the handler runs. Handlers bind by name (req, path segments, body on POST/PUT/PATCH) and `yoru check` rejects any other parameter and undefined handlers.
- [Session48] Response helpers: `ok`/`created` unwrap `Result.Ok` and turn `Result.Err` into 500 `{"error": kind}` without the message, because `ok(DB.query(...))` is the documented pattern and a failed query must not be a 200, nor leak driver text.
- [Session48] Stdlib failures are values with specific kinds, never nil/""/0 placeholders or Go panics: json_decode_failed (invalid JSON), json_encode_failed (functions), crypto_bad_input (bad base64, random_hex outside 0..1 MiB), time_parse_failed, fs_bad_args (unknown/non-Bool write options, negative offset/limit/depth), fs_not_empty, db_param_mismatch (args not a List). Log messages that are not Strings are a runtime error rather than a crash.
- [Session48] JSON.decode(s, "T") validates against the declaration: primitives exact (Int widens to Float), Option[...] or defaulted fields may be absent/null, declared object fields recurse, List[T]/[T] check elements; the error names the path (`addr.city`, `tags[1]`). Extra keys are kept.
- [Session48] Typechecker: a static signature table (typechecker/builtin_ops.go) for Crypto, JSON, Time, Log, FS, Path, DB, HTTP, Fuzzy, Diff and Checkpoint checks operation names, arity and String/Int arguments; other parameters are Any and return types stay unknown, so no new inference cascades. A stdlib test fails if the table and the providers' Methods() diverge. Optional providers (Redis, Kafka, ...) are not in the table.
- [Session48] DB: `args` is optional (no placeholders) and must be a List when given. The memory test driver projects `SELECT col, col` and returns db_query_failed for any select list it does not understand instead of returning whole rows.
- [Session48] Arithmetic: `/` and `%` by zero (Int or Float) stop the program with `runtime error: integer division by zero` (`integer modulo by zero`, `float division by zero`, `float modulo by zero`), replacing the Session 19 `Result.Err{div_by_zero}`. The checker types `a / b` as the operand type, so the Result made every division a value of the wrong type (`let x: Int = 1 / 0` held a Result); typing `/` as Result instead would force `?` into all arithmetic. Integer overflow already panics, so this is the same rule. `yoru check` reports `division by zero` / `modulo by zero` for a literal zero divisor. Code that expects a zero divisor checks it and returns its own Err.
- [Session48] Built-in returns: the contract belongs to the effect namespace. One table (`typechecker/builtin_ops.go`, `op(ret, params...)`) drives call checking, return inference, handler checking, the book's return table (`doctest/return_table_test.go`) and a conformance test against the real providers (`stdlib/builtin_contracts_test.go`). Operations that return the value directly or `Result.Err` are typed with an internal `FallibleType` printed `T | Err` / `T | nil | Err`; the runtime values are unchanged and success is never wrapped in `Ok` (wrapping would break every caller; a migration to `Result[T, Error]` stays open). `match` narrows (`Err(e)` removes Err, `nil` removes nil, the binding arm gets the rest), `?` removes Err and needs a Result/Option function, `??` removes both. Field access, method calls, indexing and assignment to the plain type are rejected until the Err is handled — static rejection, not a warning, because every repo example could be migrated (12 .yr files, 2 of them with real bugs: an `Ok(rows)` arm on `DB.query` that never matched, and a JWT verify that fed an unchecked decode into field access). An `Ok`/`Some` pattern on a concrete unwrapped value is an error; on `Any` (`DB.transaction` returns its callback's Result) it is allowed.
- [Session48] Handlers for built-in effects must keep the namespace contract (mocks, alternative providers alike): each supplied operation takes the operation's parameters (required ≤ n ≤ total, declared String/Int must match) and returns a subtype of the contract (a value, nil if allowed, or an untyped Err). Partial handlers stay legal because a missing operation already fails at run time instead of reaching the real provider. Checked: record literals, named or not, and `let` bindings of them; not inspected: handlers from calls, Ok vs Err inside lambdas, Go providers — documented as the trust boundary. A different shape needs a custom effect.
- [Session48] `HttpResponse`, `FileSlice`, `WriteResult` are built-in object types declared from `builtinObjectSource` in every checker and reserved (`type 'HttpResponse' already declared`). The HTTP client value is named `HttpResponse` statically so it cannot be confused with the service `Response`; the runtime keeps tagging it `Response` and the checker compares fields.
- [Session48] Match: `nil =>` matches only nil (it bound every value as a variable named `nil`); field access on an untyped object (anonymous literal, `Object`) is untyped instead of `Void`.
- [Session48] `let b: User = JSON.decode(s)` keeps decoding at run time but no longer passes `check` (`expected User, got Any | Err`): an invalid JSON would bind an Err under a `User` annotation. The book documents `JSON.decode(s, "User")` with the Err handled.
- [Session48] `?` propagates the value unchanged, so its operand and the function's return must be the same kind: `T | Err` and `Result[T, E]` need a `Result` return (error type equal when both are named; `T | Err` carries `Error`), `Option[T]` needs an `Option` return. No implicit Err→None or None→Err conversion — `match` or `??` say it explicitly. The checker rejects the mismatch; `checkTryPropagation` stops the program on it when the checker could not see the operand's type. The old message for a non-Result/Option function is kept.
- [Session48] Minting templates in example system prompts handle the `Err` of fallible operations instead of returning it from a `run` declared `String`: the checker does not compare a tool's run result with its declared type, and the model would receive the printed `Result.Err(...)`. A test type-checks each template's run body as a function and fails on operations that do not exist (both templates named `Crypto.sha256_hex`).
