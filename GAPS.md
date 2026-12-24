# Yoru Implementation Gaps

Tracked from the 2026-05-24 documentation-vs-implementation audit. Each
entry is a real divergence between what `docs/book/` describes and what
the binary actually accepts or does. Items are grouped by intervention
cost; check off as they land.

**Tier 1 cleared on 2026-05-24** — all six parser/runtime ergonomic gaps
landed in a single session, every fix written test-first.

**Tier 2 cleared on 2026-05-24** — all five items fixed: immutable
maps, agent-spawn dead refs, MCP-shape schema, typed JSON.decode, and
symmetric `.ask` returning `Result`. The `.ask` change is the only
breaking one — ~17 call sites in examples/tests were updated to use
`?` / `??` / `match Ok(v) Err(e)`. The future direction (structured
Result types, return-type inference) made the consistency win worth
the migration.

---

## Tier 1 — small parser/runtime fixes (target: each under one session)

These are the highest-leverage items: every one is currently papered
over in the docs as "not supported today", and each fix removes a
warning paragraph from the book.

- [x] **`range(lo, hi)` two-arg form.** Builtin only accepts a single
      `n`. Extend to `(lo, hi)` so `range(0, 5) == [0,1,2,3,4]` (and
      keep `range(n) == [0..n-1]` working).
      Test: `interpreter/interpreter_test.go::TestBuiltin_Range_TwoArg`.
      Touches: `interpreter/interpreter.go:359` (range builtin).
- [x] **`else if` chains.** Parser rejects `} else if x ... {` with
      `expected next token to be LBRACE, got IF`. Allow `IF` directly
      after `ELSE`, desugaring to a nested `else { if ... }`.
      Test: `parser/parser_test.go::TestParser_IfElseIf_Chain`.
      Touches: `parser/parser.go` (`parseIfExpression`).
- [x] **Plain `impl Type { ... }` blocks.** Parser only accepts
      `impl Protocol for Type`. Allow the `for` clause to be optional,
      attaching methods directly to the named type.
      Test: `parser/parser_test.go::TestParser_ImplBlock_NoProtocol`.
      Touches: `parser/parser.go::parseImplDecl` (line 1757);
      `interpreter/interpreter.go` impl resolution.
- [x] **Object-style destructure patterns in `match`.** Currently
      `Point { x, y } =>` errors with `expected FAT_ARROW, got LBRACE`.
      Support `Type { field }` (binds field as variable) and
      `Type { field: pattern }`.
      Test: `parser/parser_test.go::TestParser_MatchPattern_ObjectDestructure`.
      Touches: `parser/parser.go::parseMatchPattern` (line 626).
- [x] **Bare `{ key: value, ... }` object literals as expressions.**
      Currently only `TypeName { ... }` parses. Allow the bare form to
      produce a generic `ObjectVal` (typed as `Object`), which already
      exists as the runtime type for JSON-decoded values.
      Test: `parser/parser_test.go::TestParser_BareObjectLiteral_Expression`
      and `interpreter/interpreter_test.go::TestInterp_BareObjectLiteral_IsObjectVal`.
      Touches: `parser/parser.go` prefix parser table; LBRACE handling.
- [x] **`Map.of({...})` from a bare object literal.** Drops out for
      free once bare object literals work — `Map.of(obj)` becomes a
      one-arg form that copies the object's fields into a `MapVal`.
      Test: `interpreter/interpreter_test.go::TestBuiltin_MapOf_ObjectArg`.
      Touches: `interpreter/interpreter.go:1137` (`Map.of` builtin).

---

## Tier 2 — semantic asymmetries (design pass needed)

Each of these violates the language's own framing and needs a decision
on which side to converge.

- [x] **`Map.set` / `Map.delete` mutate + return `nil`.**
      Done — both now return a new `MapVal`. Examples (brainfuck,
      pubsub_bus) updated to capture the result. Eliminates cross-actor
      map corruption.
- [x] **`.ask` asymmetric return shape.**
      Done — `.ask` now always returns `Result[T, Error]`. Success is
      `Ok(reply)`, timeout is `Err{kind: "ask_timeout"}`. If the
      receive body itself returns a `Result`, it's passed through
      without double-wrapping. Updated ~17 call sites across examples
      and tests to use `?` / `??` / `match Ok(v) Err(e)` patterns.
      Originally marked won't-fix; reversed after weighing the future
      direction (structured Result types) and the consistency win with
      the rest of the language.
- [x] **`agent` `spawn` returns `Result.Err` not an ActorRef.**
      Done — `spawn AgentName()` always returns an ActorRef. When no
      LLM client is installed, the ref is a dead-config ref whose
      `.chat()` returns `Result.Err{llm_not_configured}`. Single match
      at the chat call site.
- [x] **`JSON.decode` does not validate against the annotated type.**
      Done — both the explicit two-arg form (`JSON.decode(body, "T")`)
      and the let-annotation form (`let x: T = JSON.decode(body)`) now
      validate required fields and re-tag the ObjectVal. Coercion
      happens at the let-binding point; missing fields surface as
      Result.Err{json_decode_failed} bound to the let name. Annotation
      is passive — it doesn't overwrite an already-typed RHS.
- [x] **`Tool.schema()` field casing differs from MCP wire.**
      Done — `Tool.schema()` now emits `inputSchema` (camelCase, MCP
      wire). Anthropic API path still uses `input_schema` internally via
      `tool.ToolSchema.ToJSON()`; the user-visible Yoru form is MCP-
      compatible so it can be passed through directly.

---

## Tier 3 — missing features (multi-session each)

These are documented in `docs/SPECS.md` or in earlier doc drafts but
have no runtime support.

> **Governance cross-reference (Session 35).** Three Tier-3 items below are
> now tracked as remaining tails of the `complete-governance-runtime`
> OpenSpec change (`openspec/changes/complete-governance-runtime/tasks.md`),
> which folds them into the relevant governance items rather than
> duplicating them: **mTLS client identity** supports cert-based perm-cap
> authz (Item 2d); **per-request Log scoping** relates to the audit trail's
> correlation id (Item 4 — the trail carries its own id; the Log-provider
> scoping is what remains here); **partition overhead** is a durable-
> execution concern (Item 6). This file remains the single source of truth
> for the divergences; the change references it. (The Session-34 "silent
> `Int += non-numeric`" item was closed this session — see Tier 3 below.)

- [x] **mTLS client identity exposure (Sprint 34 follow-up).** Servers
      enforce `client_ca:` (RequireAndVerifyClientCert) but handlers
      cannot read the verified client cert's CN/SAN — no
      `req.context["client_cert"]`. Needed before cert-based authz
      (route-level "only billing-service may call this") is possible.
      Done (Session 35): under mTLS the verified client cert's CN/SAN are
      exposed via `req.context` (`client_cert_cn`/`client_cert_san`) in
      `GoRequestToYoru`, read only when the chain was verified
      (RequireAndVerifyClientCert). Test:
      `TestService_HTTPS_MTLS_ClientCertIdentityInContext`.

- [ ] **Pipeline partition slower than serial (Sprint 34 benchmark
      finding).** `partition: 4` on a 10k-item pipeline with a cheap
      transform runs ~8× SLOWER than `partition: 1` (21ms vs 2.5ms,
      benchmarks/README.md baseline) — per-worker child-interpreter
      setup swamps the parallelism. Either amortize child interpreters
      across items, document a minimum-work threshold, or warn when
      partitioning tiny workloads.

- [x] **Silent arithmetic with non-numeric values (Sprint 34 benchmark
      finding).** `total += e.ask(Ping)` where ask returns Result.Ok
      compiled and ran, leaving total at 0 instead of erroring — the
      mistake only surfaced because the benchmark asserted its result.
      Done (Session 35): `addValues`/`subValues` (the `+=`/`-=` path) now
      `panic("runtime error: cannot apply '+=' to X and Y")` on any
      unsupported operand pair instead of returning the LHS unchanged.
      Tests: `TestInterp_CompoundAssign_Int{Plus,Minus}NonNumeric_Panics`.

- [ ] **Per-request Log scoping (Sprint 34 follow-up).** request_id is
      available to handlers via `req.context.get("request_id")`, but
      Log.info lines emitted inside a handler do not automatically carry
      it — that requires per-request interpreter/provider scoping (the
      Log provider is process-global). Until then, handlers pass the id
      into Log fields explicitly.

- [x] **`DB.transaction(fn)` accepting Yoru closures.**
      Done — `DBProvider` now optionally holds an `*Interpreter`
      (`WithInterp(interp)`); `stdlib.InstallAll` wires it. Transaction
      handler accepts both `*BuiltinVal` (legacy) and `*FunctionVal`
      (Yoru closures) via the exported `Interpreter.ApplyCallback`
      helper. Symmetric Result shape: non-Result returns wrap as
      `Result.Ok(v)`, `Result.Err(...)` propagates verbatim and rolls
      back, Go-side panics roll back and surface as
      `Result.Err{kind: "db_transaction_panic"}`.
- [x] **Pipeline `on_error: .dead_letter_queue(...)`.**
      Done — added a `LeadingDotExpression` AST node and prefix parser
      for DOT. Evaluates to a tagged `Policy` ObjectVal
      (`{tag, args, named}`) so runtimes can introspect without
      type-directed enum dispatch. Composable: nested calls like
      `backoff: .exponential(base: 1s, max: 60s)` parse cleanly.
- [x] **Pipeline time-unit literals (`1s`, `60s`).**
      Done — new `DURATION_LIT` lexer token with units `ns`/`us`/`ms`/`s`/`m`/`h`,
      supporting both integer and float prefixes. Parser desugars to
      `IntegerLiteral` carrying the canonical millisecond count, so
      downstream code treats durations as plain `Int` ms — no new value
      type, full arithmetic compatibility. `1seconds` still lexes safely
      as `1` + `IDENT(seconds)`.
- [x] **Pipeline `back_pressure: .bounded(capacity: N)`.**
      Done — parser now recognises `back_pressure` as a contextual
      pipeline stage and stores the policy via `LeadingDotExpression`.
      Runtime captures the declaration but does not yet *enforce* the
      capacity bound; the eager pipeline engine still materializes the
      source up front.
- [ ] **Pipeline `Bool`-as-filter convention.** Today a `Bool`-returning
      transform passes the booleans downstream verbatim. Pick one of:
      add a first-class `filter:` stage (cleanest), or special-case
      `Bool` return in `applyTransform` (less type-honest).

## Tier 4 — landed since the original audit

- [x] **`.chat` returns `Result.Ok(text)`.** Symmetric with `.ask`. ~16 example/test sites updated.
- [x] **`docs/USAGE.md` deprecated.** Now a 35-line pointer to the book. Single source of truth.
- [x] **First-class `Tool` values.** Bare tool name resolves to `*ToolVal`. Method dispatch:
      `.run(args)`, `.schema()`, `.name()`, `.description()`, `.input_schema()`, `.output_schema()`.
      Tools can be passed as fn args, stored in lists/maps, looked up dynamically. Capability gating
      still enforced through value references. Back-compat: `Foo.run(...)` syntax unchanged.
- [x] **`output { ... }` block + structured validation + LLM-side schemas.**
      Tools declare structured outputs alongside inputs. Runtime validates the `fn run` return
      shape and re-tags as `<ToolName>.Output`. MCP `tools/list` emits `outputSchema` so the
      LLM sees the full contract. Back-compat: `output: Type` continues working unchanged.
      Distinct `InputSchema` / `OutputSchema` types in the schema layer (not a shared
      `ObjectSchema`) so the two can evolve independently — inputs may grow `Examples`,
      outputs may grow `Streaming`, without polluting each other.
- [x] **Agent `output { ... }` + auto-retry.**
      Agents accept the same `output { ... }` block as tools. The reasoning loop augments
      the system prompt with a JSON-schema instruction, validates each terminal reply, and
      retries with the validator's complaint as a corrective user message (defaults to 2
      retries; `config { retry_invalid_output: N }` overrides). On success, `.chat` returns
      `Result.Ok(<AgentName>.Output)` — a typed `ObjectVal` callers can field-access
      directly. On exhausted retries, returns `Result.Err{kind: "agent_output_invalid"}`,
      distinct from `agent_error`. Enables safe agent-to-agent handoffs where Agent B
      declares the contract Agent A must satisfy.
- [x] **Service middleware: parameterised + user-defined.**
      Done — parser now captures `Name.method(args...)` into a new
      `MiddlewareRef{Name, Method, Args}` AST node. Server dispatches
      via a registry: built-ins (`Logger`, `CORS`, `CORS.allow_origin(s)`,
      `Recover`, `RequestID`) plus anything registered via
      `service.RegisterMiddleware(name, factory)`. User registrations
      override built-ins. Args are evaluated against the interpreter
      at server construction.
- [x] **`req.context.get("...")`.**
      Done — `Request` now carries a `context` `MapVal` field that
      handlers read via `req.context.get("key")`. Middleware writes via
      `service.SetRequestContext(r, key, value)` from Go (copy-on-write
      so chained middleware don't see each other's mutations through
      aliasing).
- [x] **`Supervisor.new(...)`.**
      Done — new `SupervisorVal` wraps `*Supervisor`. Constructor accepts
      both actor and agent declaration names (lookup tries actors first,
      then agents). Method dispatch for `.start()` / `.stop()` /
      `.children()` / `.add_child(name)`. `supervise_agents` kept for
      back-compat. Bonus: `.ask` on a stopped actor now returns
      `Result.Err{kind: "actor_stopped"}` instead of panicking
      (`safeMailboxSend` + `Done` arm in the ask select).
- [x] **`auth: .jwt(secret: ...)` with parameters on `mcp` blocks.**
      Done — parser now accepts `auth: .name(args...)` with both
      positional and named args. Bare-label form (`auth: .api_key`)
      keeps `MCPDecl.AuthArgs` nil for back-compat. The build target
      consumes `AuthArgs` to wire the actual JWT verification.
- [x] **`transport: .http(port:, host:)`.**
      Done — transport parser now consumes named args in any order;
      `port:` and `host:` are both recognised. `Server.ListenAndServe`
      uses `host:port` (empty host = all interfaces, the historical
      default). Tested with `host: "127.0.0.1"`.
- [x] **JWT / RateLimit as middleware.**
      Done — `JWT.verify(secret)` registers via `service.init()` and
      stamps claims as a `MapVal` on `req.context["jwt_claims"]`.
      `RateLimit.rps(n)` and `RateLimit.per_ip(n)` ship as pure-Go
      token-bucket middleware. The legacy actor-bridge code in
      `service/middleware.go` was removed (it had no users; the
      resolver never dispatched to it). End-to-end smoke verified:
      no token → 401, valid token → 200 with claims, per-IP burst
      cap exact at the requested rps.

---

## Documentation that should be revisited once a tier is cleared

- `docs/book/src/tour/control-flow.md` — drop the "else if not
  supported" callout once Tier 1 is done.
- `docs/book/src/tour/objects.md` / `protocols.md` — restore the plain
  `impl Type { ... }` examples.
- `docs/book/src/tour/enums-and-matching.md` — restore object-pattern
  examples.
- `docs/book/src/tour/collections.md` — `range(lo, hi)`, `Map.of({...})`
  examples; revisit `Map.set` framing.
- `docs/book/src/stdlib/db.md` — restore `DB.transaction` example
  once Tier 3 fix lands.
- `docs/book/src/pipelines/partitioning.md` — restore the
  `dead_letter_queue` and `back_pressure` examples after Tier 3.
- `docs/book/src/services/middleware.md` and
  `docs/book/src/services/auth-and-rate-limits.md` — fold JWT/RateLimit
  back into the middleware slot once Tier 3 lands.
- `docs/book/src/agents/agents.md` — simplify the spawn-then-match
  example once Tier 2 (`spawn` returns ActorRef) lands.

## Agent observability — closed by the `agent-observability` change

The 2026-08 gap review identified agent-debugging shortfalls; the
following are CLOSED (see `openspec/changes/agent-observability/`):

- [x] **No LLM wire visibility.** `YORU_LLM_DEBUG=<file|stderr>` dumps
  every request/response body as JSONL from both LLM clients
  (`agent/wire.go`).
- [x] **Runtime errors carry no position.** Panics render
  `file:line:col` plus a source snippet (`interpreter.LastPosition`,
  `cmd/yoru/reportRuntimePanic`).
- [x] **Audit trail exit-only and unverifiable.** Entries stream to
  `YORU_AUDIT_FILE` as fsynced JSONL (crash-safe), carry RFC 3339 `ts`,
  and `yoru audit verify|show` inspects persisted trails (`audit/file.go`).
- [x] **Circuit breaker is a black box.** Transitions emit
  `[breaker] <agent> from→to` on stderr and
  `yoru_agent_breaker_trips_total` on the Metric provider
  (`interpreter/circuit_breaker.go` `onTransition`).
- [x] **No agent metrics.** `yoru_agent_tool_calls_total{tool}`,
  `yoru_agent_tool_denials_total{reason}`, `yoru_agent_tool_errors_total{tool}`,
  `yoru_agent_breaker_trips_total{agent}` surface on `/metrics`.
- [x] **Error payloads are two strings.** Agent-loop errors carry a
  `turns` field; the error-kind taxonomy is a code-level registry
  (`interpreter/errorkinds.go`) mirrored in the book's debugging chapter.
- [x] **No debugging docs.** `docs/book/src/agents/debugging.md` documents
  the full env-var surface, `yoru audit`, counters, and the taxonomy.

Still open (agent-adjacent, tracked above or in DECISIONS.md):
pending-approval registry; REPL introspection (`:env`/`:type`); mesh
telemetry machine-readability; MCP inbound-frame logging; built binaries
emitting audit trails; SDK error-kind fidelity across the subprocess
boundary.

## Governance bypasses — CLOSED by the `close-governance-bypasses` change

The two must-have bypasses from the 2026-08 gap review are closed:

- [x] **Multi-file programs skipped static typechecking, and their manifest
  bound only after evaluation** (top-level tool calls in imports ran
  ungoverned). Now: a parse-only import walk (`CollectImportASTs`) feeds
  `typechecker.CheckMultiFile` (per-file checking against a shared prelude,
  duplicate-tolerant for diamond imports) BEFORE any statement executes;
  the manifest binds pre-eval via `manifest.FromPrograms`; and a
  post-eval divergence check (`interpreter.CheckManifestDivergence`)
  panics if the runtime declaration set disagrees with the statically-
  bound one. Documented limitation: alias-qualified cross-file calls
  (`B.foo`) are runtime-checked, not statically caught.
- [x] **Built binaries emitted no audit trail.** All three targets
  (mcp/http/cli) now honor YORU_AUDIT/YORU_AUDIT_FILE identically to
  `yoru run` via one shared template snippet; parity test asserts
  equivalent trails.

Three pre-existing typechecker false positives were surfaced by running
the real multi-file check over examples/app and fixed: unresolvable
callee return types and Enum.Variant field access on unmodeled enums
were treated as void (breaking tail returns), and for-in tails never
propagated their body's return type.

Remaining (nice-to-have): per-request Log scoping (global field map
still interleaves concurrent requests); pending-approval registry;
yoru test runner; LSP.

## Tier 5 — tool output shape vs `match` (RESOLVED — see status at end)

**Symptom (found in Session 36, deliberately NOT fixed to avoid breaking
current behavior):**

```yoru
tool T {
  output: Int                       // bare-type form
  fn run(self, i: T.Input) -> Int { i.n + 1 }
}
let r = T.run(n: 5)
match r {
  Result.Ok(v) => ...,   // NEVER matches — r is the raw Int, not Result
  Result.Err(e) => ...,  // never matches either
}
```

The match falls through silently and evaluates to `NilVal` (exit 0, no
output). Mechanism:

1. `parser.go:~1629` — `output: Type` populates only `decl.OutputType`;
   `decl.Outputs` stays empty (only the `output { ... }` block fills it).
2. `interpreter.go` `validateToolOutput` — `len(Outputs) == 0` → the run
   body's value passes through unwrapped. So bare-type tools return the
   raw value; block-form tools return `Result.Ok/Err`.
3. `evalMatch` → `matchPattern` destructure case requires `*EnumVal`; an
   `IntVal` subject matches no arm and `evalMatch` ends with
   `return &NilVal{}` — no diagnostic.

**Contract split:** bare-type tools are documented pass-through (their
results are used directly as values all over `examples/` — `println(
LogSummary.run(...))`, `total += r`, etc.), while block-form tools and
capability denials always produce `Result`. Both shapes are legitimate;
the trap is assuming one shape and silently matching nothing.

**Planned fix (two steps, in order, test-first):**

1. **Make no-match loud, not silent (safe, do first).** `evalMatch`
   panics with `runtime error: match expression matched no arm for
   <Type>` (exact string asserted in a new test) instead of returning
   `NilVal`. This converts every silent-fall-through bug — this one
   included — into an immediate, located diagnostic (positions from
   Session 36 render it with file:line:col). Risk: programs that today
   rely on fall-through-as-nil will now panic; audit examples/ and
   tests/ first (`grep -rn "match " examples/`) to confirm none do.
   The capability-scoping example's catch-all arm (`ok => ...`) is the
   pattern to keep working.
2. **Unify the tool-result contract (design decision needed).** Two
   options:
   - **A (recommended):** keep bare-type pass-through, and make
     `output { ... }` tools ALSO return the validated object directly
     on success (denials still `Result.Err`) — i.e. success is never
     wrapped, failure always is. Then `match` on `Err(e)` alone is the
     pattern, mirroring `?`/`??`. Requires migrating the few sites that
     match `Ok(v)` on block-form tool results (grep examples/ — the
     agent `.chat()` surface is unaffected; it always returns Result).
   - **B:** wrap bare-type outputs in `Result.Ok` at
     `validateToolOutput`. Symmetric but breaks every direct-value use
     (`total += r` becomes `total += r` → panic on Int += Result), so
     it touches far more call sites. Rejected unless A proves worse.

   Whichever is chosen: update `docs/book/src/agents/tools.md` with the
   contract, add the exact-error tests, run the full example suite under
   the manifest binder.

**RESOLUTION (landed):**

- **Step 1 — no-match is loud:** `evalMatch` now panics
  `runtime error: match expression matched no arm for <Type>` instead of
  silently returning `NilVal` (interpreter.go). Guards that all fail count
  as no-match. Wildcard/catch-all arms (`other =>`, `_ =>`) keep working.
  Full suite + examples pass unchanged — nothing relied on the silent
  fall-through. Tests: `interpreter/match_no_match_test.go`.
- **Step 2 — contract verified, not changed:** the unified contract
  "success is never wrapped, failure always is" ALREADY holds:
  bare-type tools return raw values on success and `Result.Err` on
  denial (checkToolCapability); block-form tools return the validated
  `Tool.Output` object directly on success (validateToolOutput returns
  `ov`, not a Result) and `Result.Err{tool_output_invalid}` on shape
  mismatch. No `Ok(v)` matchers existed on tool results anywhere in
  examples/ or tests/. The Session 36 "bug" was actually the silent
  no-match hiding this correct contract — step 1 fixes the visibility.
  The canonical caller pattern is now match-on-Err-only:
  `match r { Err(e) => ..., v => ... }` (tests:
  `interpreter/tool_contract_test.go`). Note: `yoru run` discards the
  program's final value (pre-existing; `println` is how examples emit).

## Information flow — what the `integrity-labels` change does NOT cover

Labels (`untrusted`, `private`) are enforced at write/egress sinks inside
governed constructs. Known limits, by design or deferred:

- [ ] **Implicit flows.** Control flow is not tracked:
      `if secret == "x" { HTTP.post(url, "yes") }` leaks one bit through a
      trusted literal. CaMeL's strict mode tracks this; Yoru does not.
- [ ] **Side channels.** Timing, error messages and call counts are not
      labelled.
- [ ] **SDK subprocess bodies.** Values crossing the effect broker as JSON
      are not labelled. The guest's environment is allow-listed and its
      `HOME` is an empty temp dir (Session 42), but there is no syscall or
      filesystem isolation: it can still read files by absolute path or open
      sockets directly (namespaces/seccomp/microVM not implemented).
- [ ] **`Log` is not a sink.** Logs often ship to third parties; phase 1
      leaves `Log.*` unchecked.
- [ ] **No per-table DB integrity.** `DB` reads are `private` only; a table
      holding user-submitted content is not `untrusted` unless a future
      table-aware override is added.
- [ ] **Deep-label copy cost.** ~8.4µs per call for a 100-node labelled
      result (benchmarks/README.md). Labelling fresh provider results in
      place would remove the copy, but only if every provider is proven to
      return unshared values (Cred's cache is shared today).

## Tier 6 — type-checker soundness holes (found 2026-11-14, OPEN)

Programs the book says are rejected, or that are plainly ill-typed, pass
`yoru check` with exit 0 and then evaluate to `nil` or silently do the
wrong thing. Verified against HEAD `2558a1e`. Plan: `tasks/todo.md`.

- [x] **`let` is reassignable.** (fixed 2026-11-17: `checkAssignment`
      rejects non-`mut` bindings; tests `typechecker/mutability_test.go`) `let x = 1` then `x = 2` prints `2`.
      The book states `let` is immutable (`getting-started/hello-yoru.md`,
      `tour/bindings-and-functions.md`). `Binding.Mutable` is written by
      `checkMutStatement` and never read; `checkAssignment` rejects only
      the `val` reference capability. The runtime `Environment.Update`
      has no notion of mutability either. (runtime half fixed
      2026-12-23: `let` and parameters are stored immutable;
      `=`/`+=`/`-=` on them panic `runtime error: cannot assign to
      immutable binding '<name>'`, and assigning an undefined name panics
      `runtime error: undefined variable '<name>'` instead of doing
      nothing; tests `interpreter/runtime_mutability_test.go`.)
- [x] **Assignment ignores the binding's type.** (fixed 2026-11-17:
      `=` must match the binding type; tests
      `typechecker/assignment_type_test.go`) `mut n: Int = 1` then
      `n = "s"` is accepted. `checkAssignment` infers the value type and
      discards it.
- [x] **Arithmetic on mismatched operands evaluates to `nil`.**
      (checker half fixed 2026-11-17: `operator '<op>' cannot be applied
      to <T> and <U>` when both types are known; tests
      `typechecker/operator_types_test.go`. Runtime half fixed
      2026-12-23: `evalBinary` panics `runtime error: cannot apply '<op>'
      to <T> and <U>` for anything but `==`/`!=`; tests
      `interpreter/loud_arithmetic_test.go`. Exposed and fixed the two
      latent bugs in `pipeline_etl/etl.yr` and `showcase/agent_chat.yr`.)
      `"v" + 1`, `1 + "v"`, `"v" - 1` and `1 + 2.5` all pass the checker
      (`inferInfix` returns the left type without comparing) and
      `evalBinary` falls through to `NilVal`. Inconsistent with `+=`,
      which panics on unsupported operands since Session 35.
- [x] **Call arity is unchecked.** (checker half fixed 2026-11-17 for
      direct calls to declared functions: `function '<f>' expects <n>
      arguments, got <m>`; tests `typechecker/calls_test.go`. Runtime
      half fixed 2026-12-23: `bindArguments` panics on too few / too
      many positional arguments, an unknown named argument, or a missing
      required one, for direct calls, calls through a binding, methods
      (`self` not counted) and callbacks passed to builtins; an explicit
      `nil` is no longer replaced by the default, and defaults are
      evaluated in the callee scope; tests
      `interpreter/runtime_arity_test.go`.) With `fn two(a: Int, b: Int)`,
      `two(1)` binds `b` to `nil` and returns `nil`; `two(1, 2, 3)` drops
      the extra argument and returns `3`. `inferCall` never looks at the
      parameter list; `callFunction` binds whatever it is given.
- [x] **Argument types are unchecked.** (fixed 2026-11-17 for direct
      calls to declared functions, positional and named) `one("s")` with `fn one(a: Int)`
      passes. Same root cause as arity.
- [x] **Top-level statements are not type-checked.** (fixed 2026-11-17:
      top-level `let`/`mut`/expression statements are checked in source
      order before function bodies, so a top-level binding's inferred
      type reaches the functions that use it; tests
      `typechecker/toplevel_test.go`. Top-level code stays the effect
      root — effects there are allowed, as before. 27 book blocks that
      are fragments using names from the surrounding prose were marked
      `yoru,ignore`; two book blocks called a nonexistent `log()` and now
      use `println`.) `checkBodies`
      predeclares top-level `let`/`mut` as `TypeUnknown` and has no case
      that checks them, so `let port: Int = "8080"` at file level passes
      (the same line inside any function is a `type mismatch` error), as
      do top-level reassignment of a `let` and top-level `"v" + 1`.
- [x] **Statements need no separator.** (fixed 2026-11-14: a statement
      ends at a newline, `;` or `}`; tests `parser/statement_separator_test.go`) The lexer emits `NEWLINE` but
      `Parser.nextToken` discards it and nothing else marks a statement
      boundary, so two expressions on one line are two statements.
      `return label + ": " to_string(cents)` (a forgotten `+`) parses as
      `return label + ": "` followed by an unreachable `to_string(cents)`;
      the function returns `"total: "` and `check` exits 0. Likewise
      `let q = 1 2` binds `1`, and `fn c() -> Int { 1 2 3 }` returns `3`.
- [x] **Calling an undefined function evaluates to `nil`.** (fixed
      2026-11-17: checker `undefined function '<f>'`; runtime
      `runtime error: undefined function '<f>'` and
      `'<x>' is not a function (<T>)`. The checker gained the table of
      runtime builtins, kept equal to the runtime's by
      `cmd/yoru/builtins_parity_test.go`. It caught three real bugs that
      had been evaluating to `nil`: `examples/production_api.yr` called
      `jwt_make` without importing `service/auth.yr` (login returned
      `{"token": null}`), `examples/kurai_browser_router/router.yr` called
      the nonexistent `to_int`, and the book's `ApplyPatches` example
      called undefined `insert_line` / `delete_lines`.)
- [x] **A function or builtin used as a value was `undefined variable`.**
      (fixed 2026-11-17) `let f = two` and `let say = println` failed
      `check` although the runtime supports them.
      `println(nope(1))` passes `check` and prints `nil`; a bare `nope`
      is correctly `undefined variable 'nope'`. `inferFnCall` returns
      `TypeUnknown` for a name it does not know, and the runtime call
      path returns `NilVal` for a non-callable.

### Numbers (verified 2026-11-14 against HEAD)

- [x] **Int and Float never mix; the result is `nil` and comparisons pick
      the wrong branch.** (closed: `yoru check` reports `operator '+'
      cannot be applied to Int and Float`, and at run time `evalBinary`
      panics `cannot apply '+' to Int and Float` instead of returning
      `nil`; verified 2026-12-23 with `1 + 2.5` and `1 < 2.5`.) `7 / 2.0`, `1 + 2.5`, `2.5 * 2` evaluate to `nil`
      and pass `check`. Comparisons do the same: `1 < 1.5` is `nil`, and
      `isTruthy(nil)` is `false`, so with `let price = 10`,
      `if price > 9.99 { "expensive" } else { "cheap" }` prints `cheap`
      with exit 0. `fn half(n: Int) -> Int { n / 2.0 }` passes `check`
      and returns `nil`. Cause: `evalBinary` only handles Int∘Int and
      Float∘Float and falls through to `NilVal`; `inferInfix` does not
      compare operand types. Only the declared-type path catches it
      (`let n: Int = 2.5` → `type mismatch: expected Int, got Float`).
- [x] **`1 == 1.0` is `false`.** (fixed 2026-11-17 in the checker:
      `==`/`!=` across known, different types is an operator error; `nil`
      on either side is allowed.) `IntVal.Equals` requires the other side
      to be an `IntVal`. Silent rather than wrong once mixing is a type
      error (see Tier 6 plan, T3).
- [x] **Float `%`, `<=`, `>=` and String ordering evaluated to `nil`.**
      (fixed 2026-11-17) `7.5 % 2.0`, `1.5 <= 2.5`, `"a" < "b"` all fell
      through `evalFloatInfix` / `evalBinary`. Float `%` uses `math.Mod`
      and `% 0.0` is `div_by_zero`; String ordering is byte-wise
      lexicographic. Tests `interpreter/float_string_operators_test.go`.
- [x] **`to_string` drops the `.0` of a whole Float.** (fixed 2026-11-17)
      `to_string(5.0)` printed `5`, indistinguishable from the Int, and
      every Float ≥ 1e6 switched to exponent form (`1500000.0` →
      `1.5e+06`). `FloatVal.Inspect` used `%g`; it now prints plain
      decimal for 1e-4 ≤ |x| < 1e21 with a `.0` on whole values, exponent
      form outside that range. Only visible change in the examples:
      `examples/enums.yr` prints `Area: 24.0`.
- [x] **`int()` / `float()` accept trailing garbage.** (fixed
      2026-11-17: `strconv.ParseInt` / `ParseFloat` on the exact string) `int("12abc")` →
      `12`, `int("1.9")` → `1`, `int(" 7")` → `7`, `float("1.5kg")` →
      `1.5`. Only input with no leading number fails
      (`cannot convert "abc" to Int`, exit 3). Cause: `fmt.Sscanf` reads
      a prefix; `strconv.ParseInt` / `ParseFloat` would reject.
- [x] **Integer overflow wraps silently.** (fixed 2026-11-17:
      `runtime error: integer overflow in '<op>'` for `+ - * /`, `+=`,
      `-=`; tests `interpreter/numbers_test.go`)
      `9223372036854775807 + 1` → `-9223372036854775808`, exit 0.
- [x] **Reading an undefined variable evaluates to `nil`.** (found and
      fixed 2026-12-23) `println(nope)` printed
      `nil`; a lambda whose parameter was never bound read `nil`. The
      checker reports `undefined variable`, but unchecked paths (imports,
      `define_tool`, REPL) did not. `evalIdentifier` now panics `runtime
      error: undefined variable '<name>'`; calls keep `undefined
      function`. Three import tests and `export_demo/main.yr` asserted
      the old `nil` for hidden names and now assert the error. Tests
      `interpreter/undefined_call_test.go`.
- [x] **Runtime errors inside a function report `file:1:1`.** (found
      and fixed 2026-12-23) Position was tracked
      per top-level statement only, so any panic inside `main()` or a
      callee pointed at line 1 with an empty snippet. `evalBlock` now
      records each statement's position and a call restores the caller's
      position on normal return (not on panic, so the innermost statement
      is reported). Tests `cmd/yoru/panic_position_test.go`. Limit: a
      panic inside an imported file still prints the main file's name.
- [x] **`?` and `??` kept the `Result`/`Option` type in the checker.**
      (found and fixed 2026-12-23) After Tier 6 made the checker compare
      operand and argument types, `let d = safe_div(x, 7)?` typed `d` as
      `Result[Int, Error]` and `total += r ?? 0` was rejected, so correct
      programs failed `check` (caught by
      `BenchmarkRuntime_MatchAndQuestionOp_10k`, which `go test` alone
      never runs). `?` now yields the `Ok`/`Some` type and `??` the
      unwrapped type; tests `typechecker/unwrap_types_test.go`. The three
      audit benchmarks were also broken since Session 42 made tool
      effects mandatory; their tool now declares `effect: []`.
- [x] **Primitive builtins: no fallible parse, Int-only math, byte-indexed
      strings, silent `nil`.** (found and fixed 2026-12-23) `int("abc")` could only abort the program, so untrusted
      input had no graceful path → new `parse_int(s)` / `parse_float(s)`
      return `Result` (`Err{kind: parse_failed}`). `abs`/`min`/`max`
      rejected `Float` → accept two Ints or two Floats (mixed is an
      error); `abs` of the minimum Int overflowed silently → `integer
      overflow in 'abs'`. `len`, `char_at`, `index_of` and `slice` counted
      bytes, so `char_at("ñandú", 1)` returned half a code point → they
      count Unicode code points. `char_at` out of range returned `nil` →
      runtime error. `Bytes.new(-1)` leaked Go's `makeslice` message →
      `Bytes.new() size must be >= 0`. Slices clamp out-of-range bounds
      (kept, documented). Tests `interpreter/primitives_test.go`.
- [x] **The checker did not type builtin calls.** (found and fixed
      2026-12-23) Builtins were a name set, so `let n: String =
      len(xs)`, `len(a, b)`, `uppercase(1)` and `to_string(1) + 1` passed
      `check`. `typechecker/builtins.go` now has signatures (arity,
      parameter types, return type) for the pure core builtins; others
      stay name-only. Tests `typechecker/builtin_sigs_test.go`.
- [x] **Collections: silent no-ops and `nil`s.** (found and fixed
      2026-12-23) `zs[0] = 5` was accepted and did
      nothing → on a `mut` binding it rebinds to a copy with the element
      replaced (nested and `+=` too; `let` is an error; out of range is a
      runtime error); `m[k] = v` likewise. `m["k"]` read `nil` even for a
      present key → reads like `m.get`. `m.size()` (as the book shows)
      crashed because `size` was a field → method; an unknown map method
      returned `nil` → runtime error. `sort` silently left Floats unsorted
      and mixed lists in place → sorts Int/Float/String, errors otherwise.
      `find` returned `nil` on no match → `Option`. `filter` treated a
      non-Bool predicate result as false → runtime error. `let [x, y, z]
      = [1]` bound `nil`s and extra elements were dropped → exact arity
      (at least, with `...rest`). String indexing `s[i]` was byte-based →
      code points. `Map.of(1, …)` printed a Go type name. Checker: `xs[i]`
      and `for x in xs` now carry the element type, index assignment
      checks mutability and element type, `find` is `Option[T]`, and a
      `??` fallback must match the unwrapped type. Mixed-type list
      literals stay legal (SQL parameters) with an unknown element type.
      Tests `interpreter/collections_test.go`,
      `typechecker/collections_test.go`.
- [x] **Objects: unchecked literals, `nil` fields, shared mutation, dynamic
      method scope.** (found and fixed 2026-12-23)
      Typed literals accepted missing, extra and wrongly typed fields;
      `u.nope` and `u.missing()` read `nil`; `u.f = v` mutated the shared
      object even through `let`, so every alias changed; impl methods ran
      in the caller's environment; the checker never looked at impl
      bodies, protocol completeness or method calls; module namespaces
      returned `nil` for unexported names; an actor crash surfaced as a
      bare "stopped before replying". All loud now, field assignment is
      value semantics on `mut`. Tests `interpreter/objects_test.go`,
      `typechecker/objects_test.go`.
- [x] **Enums and match: promised exhaustiveness never checked.** (found
      and fixed 2026-12-23) The book said a
      forgotten variant is a compile error; nothing checked it, so the
      program panicked at run time. Constructions accepted unknown
      variants, unknown/missing/wrongly typed fields; a typo'd variant
      pattern silently never matched; pattern bindings were untyped; a
      non-Bool guard counted as false; arm types were never compared.
      Tests `interpreter/enums_test.go`, `typechecker/enums_test.go`.
- [x] **Control flow: truthiness and unchecked branches.** (found and
      fixed 2026-12-23) `if 1` and `if ""` ran the
      then-branch while `while 3` never ran; `1 && true` was false, `!5`
      and `-"x"` were nil; if-branch types were never compared and an
      if-without-else produced nil as a value; `for x in 5` and `break`
      outside a loop passed the checker; `break`/`continue`/`return`
      could not be a match arm body. Tests
      `interpreter/control_flow_test.go`, `typechecker/control_flow_test.go`,
      `parser/control_flow_test.go`.
- [x] **Result and `?`: errors escaping through non-Result functions.**
      (found and fixed 2026-12-23) The book's own
      `safe_div(..) -> Int` returned an `Err` to callers expecting an
      `Int`; `?` in `main` ended the program silently with exit 0, and at
      top level it was ignored; `?` on `Option` did not unwrap at run time
      although the checker typed it as unwrapped; `Ok(1)`/`Some(2)` passed
      check and failed at run time; enum fields and string methods that
      do not exist passed check; non-tail `return` values were never
      checked. Tests `interpreter/result_test.go`,
      `typechecker/result_test.go`.
- [x] **Lambdas: untyped function values, closures mutating parents.**
      (found and fixed 2026-12-23) A lambda's
      static type was its return type, so `let n: Int = f` passed; calls
      through local lambdas were never checked; a declared lambda return
      type was ignored; closures reassigned parent bindings despite the
      book; `Function` (used by the docs) was an unknown type; a
      `let`-bound lambda could not recurse under the checker. Tests
      `interpreter/closures_test.go`, `typechecker/lambdas_test.go`.
- [x] **Protocols: contracts never enforced.** (found and fixed
      2026-12-23) An `impl` could change a
      protocol method's parameters, return type or effects, or add
      methods; duplicate methods were first-wins; a protocol could not be
      used as a parameter type, so passing a non-implementing value failed
      only at run time; method calls did not add the method's effects to
      the caller; `Type.method()` for a self-less method was unsupported;
      unknown types in signatures were not reported. Tests
      `typechecker/protocols_test.go`, `interpreter/protocols_test.go`.
- [x] **Custom effects: operations unchecked.** (found and fixed
      2026-12-23) `Metrics.bogus()`,
      `Metrics.count("x")` and `Metrics.count(1, 2)` all passed the
      checker; a handler literal missing an operation was accepted and the
      call later failed as `cannot call a value of type Nil`. Tests
      `typechecker/custom_effects_test.go`,
      `interpreter/custom_effects_test.go`.
- [x] **Actor messages: unchecked and silently dropped.** (found and
      fixed 2026-12-23) `c <- Nope` was dropped
      and `c.ask(Nope)` returned `Ok(nil)`; `c <- Add(5)` bound the value
      to an empty name so the receive saw no `n`; wrong argument types
      crashed inside the actor; `.ask` was untyped, so
      `benchmarks/expressiveness/worker_pool/pool.yr` compared a Result
      with 1 forever and printed `Processed Result.Ok(value: 10) jobs`.
      Tests `interpreter/actor_messages_test.go`,
      `typechecker/actor_messages_test.go`.
- [x] **Pipelines: silent failures and unchecked stages.** (found and
      fixed 2026-12-23) Stage lambdas were never
      type-checked; a non-function transform dropped every item; a
      non-list source produced an empty run; function sinks were ignored;
      `partition: 0` was accepted; partitioned runs sorted results by
      printed text, ignored `on_error:` and filtered nil only at the end;
      a misspelled stage keyword produced unrelated parse errors. Tests
      `typechecker/pipelines_test.go`, `interpreter/pipelines_test.go`,
      `parser/pipeline_stages_test.go`.
- [ ] **Pipelines: `on_error:` policy arguments not enforced.** Any
      policy drops Err items; retries, dead-letter queues and backoff are
      recorded only. `back_pressure:` and `checkpoint:` are recorded only.
- [x] **Tools: direct calls not validated.** (found and fixed
      2026-12-23) `Search.run()` ran the body
      with `i.email` nil, unknown inputs were ignored and wrong primitive
      types passed; literal input defaults were missing from the JSON
      Schema. Tests `interpreter/tool_inputs_test.go`,
      `typechecker/tool_calls_test.go`, `tool/defaults_test.go`.
- [x] **Built-in effect operations unchecked statically.** `DB.execute`
      (no such operation) passed `yoru check` and failed at run time.
      (closed 2026-12-23: `typechecker/builtin_ops.go` checks operation
      names, arity and String/Int arguments for 11 namespaces —
      `DB has no operation 'execute' — use exec, query, query_one,
      transaction`.)
- [x] **Agents/evals: failures that passed.** (found and fixed
      2026-12-23) An eval whose chat failed still
      passed when it had no `reply:` expectation; script call arguments,
      undeclared agent tools and `.chat` result types were unchecked — the
      last hid a bug in `examples/realworld/agent_service.yr`, whose
      catch-all match arm stored the whole Result in a String field.
      Tests `interpreter/eval_errors_test.go`, `typechecker/agents_test.go`.
- [x] **MCP servers: lossy schemas and ignored declarations.** (found
      and fixed 2026-12-23) tools/list reduced
      every property to its `type`, so enum inputs reached clients as
      `{"type": ""}`; `.http(port: N)` and `auth: .api_key` were ignored;
      unknown transports and undeclared tools were accepted; `-o` was
      silently ignored. Tests `mcp/schema_fidelity_test.go`,
      `mcp/http_server_test.go`, `typechecker/mcp_decl_test.go`,
      `cmd/yoru/build_mcp_http_test.go`.
- [ ] **MCP HTTP transport limits.** One request at a time; no SSE, so
      server-initiated notifications are stdio-only; bearer API key is the
      only auth.
- [x] **Typed parameters unchecked at run time.** (found and fixed
      2026-12-23) A `Result.Err` passed to a
      handler parameter declared `String` was bound silently and failed
      later in an unrelated operator. Primitive parameter types are now
      checked on every call path. Tests `interpreter/param_types_test.go`.
- [ ] **Compound parameter types unchecked at run time.** `List[Int]`,
      object and enum parameters reached through paths the checker cannot
      see are still bound without a check.
- [x] **Blank `Label` reasons.** (found and fixed 2026-12-23)
      `Label.endorse(v, "")` passed `yoru check` and `" "` was accepted at
      run time. Tests `typechecker/labels_test.go`,
      `interpreter/flow_permit_test.go`.
- [x] **Services: silent drops and leaked internals.** (found and fixed
      2026-12-23) Only one of several services
      started; unknown/bad middleware was skipped (a rate limiter could
      vanish); wrong verb was 404; bad JSON bodies surfaced as 500
      `undefined variable 'body'`; undefined handlers and unbound handler
      parameters passed `yoru check`; `ok(Err)` was a 200. Tests
      `service/request_errors_test.go`, `typechecker/service_routes_test.go`,
      `cmd/yoru/run_services_test.go`, `interpreter/response_result_test.go`.
- [ ] **Nested `Result` values in response bodies** still serialize as
      their printed form; only a top-level `Result` passed to `ok`/`created`
      is converted.
- [x] **Stdlib placeholders and crashes.** (found and fixed 2026-12-23) Invalid JSON → nil, bad base64 → "",
      invalid date → 0, random_hex(-1) and Log.info(5) → Go panics,
      typo'd FS option silently ignored, memory DB returned whole rows for
      unsupported selects, built-in operation calls unchecked statically.
      Tests `stdlib/input_errors_test.go`, `typechecker/builtin_ops_test.go`.
- [x] **Built-in operation return types** were unknown to the checker.
      (closed 2026-12-24: every operation of the 11 checked namespaces has
      a return contract in `typechecker/builtin_ops.go` — `String`,
      `T | Err`, `Object | nil | Err`, … — that types the call, narrows
      under `match`/`?`/`??` and rejects use before the `Err` is handled;
      handlers that replace a built-in effect must keep the contract.
      `stdlib/builtin_contracts_test.go` calls every real operation and
      fails if a value falls outside its contract;
      `doctest/return_table_test.go` keeps the book's table in step.
      Tests `typechecker/builtin_returns_test.go`,
      `typechecker/handler_contract_test.go`.)
- [x] **`nil =>` in a match bound every value.** The pattern parsed as a
      binding named `nil`, so `match 1 { nil => "none", v => "some" }`
      returned `"none"`. (fixed 2026-12-24: it matches only `nil`; test
      `interpreter/match_nil_pattern_test.go`.)
- [x] **Field access on an anonymous object was typed `Void`.**
      `fn f() -> String { let o = { a: "x" }\n o.a }` failed with `must
      return String but body may not return a value`. (fixed 2026-12-24:
      the field is untyped; test
      `TestChecker_AnonymousObjectFieldIsUntypedNotVoid`.)
- [x] **`?` mixed Result and Option.** `fn read() -> Option[String] {
      let s = FS.read("x")?; Some(s) }` passed `check` and returned
      `Result.Err{fs_not_found}` from an `Option` function. (fixed
      2026-12-24: the checker requires the same kind and error type, the
      runtime guard stops the program on a mismatch it could not see;
      tests `typechecker/try_kind_test.go`,
      `interpreter/try_kind_runtime_test.go`.)
- [ ] **A tool's `run` result is not compared with its declared type**,
      and `?` inside a tool's `run` is not checked (the tool body has no
      function context). At run time an `Err` from `run` reaches the
      model as the printed `Result.Err(...)`. Needs a rule for tools,
      whose failure channel is `Result.Err`.
- [ ] **`define_tool` does not type-check the minted source**; it parses
      it and applies the minting rules only. Effects are still enforced
      at run time when a manifest is bound (always under `yoru run`).
- [ ] **A signature cannot name `T | Err`.** A function that returns the
      raw result of `HTTP.get` must leave its return type out (and is then
      `Void` to its callers) or handle the `Err` first. Needs union syntax
      in type expressions.
- [ ] **Each `EvalSourceInto` chunk is checked alone.** A later chunk
      does not see objects declared by an earlier one, so
      `JSON.decode(s, "User")` there is `Any | Err` instead of `User | Err`.
- [ ] **Built-in contracts are not enforced at run time.** The checker
      inspects record-literal handlers (and `let` bindings of them); a
      handler returned by a call, `Ok` vs `Err` inside a lambda, and Go
      providers installed with `InstallProvider` are trusted. A
      bad-argument call can still return `Err{*_bad_args}` from an
      operation whose contract has no `Err`. Run-time contract validation
      is follow-up work.
- [ ] **JSON.get** returns nil for a missing key and for a non-object
      first argument alike.
- [x] **Division by zero is typed as `Int` but evaluates to `Result`.**
      (closed 2026-12-23: `/` and `%` by zero are a runtime error —
      `integer division by zero`, `float modulo by zero`, … — like integer
      overflow, so `a / b` really is an `Int`; `yoru check` rejects a
      literal zero divisor. Tests `interpreter/error_handling_test.go`,
      `typechecker/division_test.go`.)
      `1 / 0` → `Result.Err{div_by_zero}` (documented design, Session 19,
      `tour/errors-and-result.md`), but the checker types `Int / Int` as
      `Int`, so `let x: Int = 1 / 0` passes `check`, `x` holds a
      `Result`, and `x + 1` is `nil`. The `nil` disappears once mixed
      arithmetic is loud (T6); the binding still holds a value of the
      wrong type.
- [x] **No exponent literals.** `1e3` is a parse error (`readNumber`
      stops at the `e`). Missing feature, not a soundness hole. (fixed
      2026-12-23: the book's type table lists `1.0e6`; `1e3`,
      `2.5E-3`, `7e+2` lex as `FLOAT_LIT`. Hex `0xff` integer literals
      added too — the editor grammars already highlighted them. Tests
      `lexer/exponent_test.go`, `interpreter/numbers_test.go`.)

Not a gap: `int(2.7)` → `2` and `int(-2.7)` → `-2` truncate toward
zero; `round(2.5)` → `3` rounds half away from zero and already returns
`Int`, so `int(round(x))` is `round(x)`; `-7 / 2` → `-3` and `-7 % 2` →
`-1` follow Go. These go in the book, not in the fix list.

Measured blast radius of the fixes (throwaway prototype, 96 `.yr` files,
full Go suite): the five checker rules break 1 example
(`examples/production_api.yr` reassigns `let found`) and 0 tests; loud
runtime arithmetic + arity breaks 0 tests and exposes 2 latent bugs
(`benchmarks/expressiveness/pipeline_etl/etl.yr` computes
`Result - Result`, `examples/showcase/agent_chat.yr` computes
`String + Result` — both silently `nil` today). Requiring a newline, `;`
or `}` between statements breaks 0 examples and 1 test
(`TestInterp_Builtin_DefineTool_ReturnsRegisteredNames`, whose source is
written on one line). Not measured: the top-level checking rule, the
undefined-function rule, runtime `let` enforcement, and the 153 `yoru`
code blocks in the book.
