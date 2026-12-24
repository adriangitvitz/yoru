# Declaring and handling effects

## Declaring on a function

Add `effect [...]` after the return type. The list may be empty (which
documents that the function is pure with respect to tracked effects):

```yoru,ignore
fn pure_double(x: Int) -> Int effect [] { x * 2 }

fn read_user(id: String) -> User effect [DB] {
  DB.find(User, id)
}

fn forward(id: String) -> String effect [DB, HTTP] {
  let u = read_user(id)
  let r = HTTP.get(u.callback_url)
  r.body
}
```

The compiler computes the effect set of every call site and either:

- **succeeds** if the caller's declared effects cover the callee's, or
- **errors** with the missing effect names
  (`effect 'Log' used but not declared`).

Declaring an effect the body never uses is also an error
(`effect 'DB' declared but never used`), so the list stays exact. The
effects of a lambda count toward the function that contains it, and so
do the declared effects of every method the function calls.

Where effects may run:

- A function must declare every effect its body (and its lambdas and
  callees) uses, unless a `handle` block around the use handles it.
- `main()` follows the same rule: `fn main() { Log.info("x") }` fails
  with `unhandled effect 'Log': main() must have no unhandled effects`;
  write `fn main() effect [Log] { ... }`.
- Top-level statements of a script run with the installed providers
  (`yoru run` installs the stdlib ones), so a top-level `Log.info(...)`
  needs no declaration.

## Declaring a custom effect

```yoru
effect Metrics {
  count(name: String, n: Int) -> Void
  observe(name: String, v: Float) -> Void
}
```

Calls to a declared effect are checked against its operations: an
operation it does not declare (`effect 'Metrics' has no operation
'bogus'`), a wrong number of arguments or a wrong argument type is a
type error, and the call has the operation's declared return type.

Business code uses it without knowing where metrics actually go:

```yoru,ignore
fn handle_order(o: Order) -> Void effect [Metrics, DB] {
  Metrics.count("orders.received", 1)
  DB.insert("orders", o)
}
```

## Handlers

A `handle` block intercepts an effect and runs the body with the provided
implementation in scope:

```yoru,ignore
let result = handle(Metrics) {
  using: PrometheusSink.new(endpoint: "http://prom:9090")
} in {
  handle_order(my_order)
}
```

In tests, swap the handler for an in-memory recorder:

```yoru,ignore
let collected = handle(Metrics) {
  using: TestSink.new()
} in {
  handle_order(my_order)
}
assert(collected.count("orders.received") == 1)
```

The body runs with the alternative implementation, and the value of the
`handle` expression is the value of its body. Outside the `handle`
block, the original (or no) implementation applies; calling a custom
effect with no handler installed fails with
`effect 'Metrics' used but no handler installed`.

A handler can be any object whose fields are the operations. When it is
written inline as a record literal, `yoru check` verifies it supplies
exactly the effect's operations (`handler for 'Metrics' is missing
operation 'observe'`, `handler for 'Metrics' has no operation 'reset'`);
at run time, calling an operation the handler lacks fails with
`handler for effect 'Metrics' has no operation 'count'`.

```yoru
effect Metrics {
  count(name: String, n: Int) -> Void
}

fn handle_order() -> Int effect [Metrics] {
  Metrics.count("orders.received", 1)
  42
}

fn run_with_sink() -> Int {
  handle(Metrics) {
    using: { count: fn(name: String, n: Int) => println(name + " " + to_string(n)) }
  } in {
    handle_order()
  }
}

println(run_with_sink())   // prints "orders.received 1", then 42
```

`run_with_sink` declares no effects: the `handle` block handles
`Metrics` for everything inside it.

### Handlers for built-in effects

A handler can also replace a built-in effect such as `HTTP`, `DB` or
`Log`, for a test or for another backend. The contract still belongs to
the namespace: every operation the handler supplies must take the
operation's parameters and return a value its return contract allows
(see [What each operation returns](built-in-effects.md#what-each-operation-returns)).
The handler may return a narrower value: an `HTTP.get` mock that always
returns an `HttpResponse`, or always an `Err`, is valid; one that returns
a `String` is not.

```yoru
fn fetch_user(id: String) -> String effect [HTTP] {
  match HTTP.get("/users/" + id) {
    Err(e) => "error: " + e.message,
    resp => resp.body
  }
}

fn main() {
  let api = HttpMock {
    get: fn(path: String) -> HttpResponse {
      HttpResponse { status: 200, headers: Map.new(), body: "user-42" }
    }
  }
  let rows = DbMock {
    query_one: fn(sql: String, args: [String]) { nil }
  }
  println(handle(HTTP) { using: api } in { fetch_user("42") })
  println(handle(DB) { using: rows } in { 1 })
}
```

`yoru check` reports a handler that breaks the contract:

```text
handler for HTTP: 'get' returns String, but HTTP.get returns HttpResponse | Err
handler for DB: 'query' returns [String], but DB.query returns [Object] | Err
handler for Log: 'info' returns String, but Log.info returns Nil
handler for DB: 'exec' takes 0 parameters, but DB.exec takes 1 to 2
handler for Crypto: parameter 's' of 'sha256' is Int, but Crypto.sha256 passes String
handler for Crypto: 'sha256' must be a function
HTTP has no operation 'gett' — use client, get, post
```

Unlike a custom effect's handler, a built-in handler may be partial: it
supplies only the operations the code under test calls, and calling one
it lacks fails at run time (`handler for effect 'HTTP' has no operation
'post'`) instead of reaching the real provider.

The check covers handlers written as a record literal, named or not, and
a `let` binding of one. It does not inspect a handler returned by a
function call, nor tell `Ok(x)` from `Err(e)` inside a lambda (both are
untyped `Result` values to the checker), nor a Go provider installed
with `InstallProvider`. When an operation must return a different shape
altogether, declare a custom effect with its own contract instead.

## Effect propagation in practice

The most common case is **not** writing custom effects — it is wiring up
the built-in ones. See [Built-in effects](./built-in-effects.md) for the
full catalogue (`HTTP`, `DB`, `LLM`, `Log`, `JSON`, `Crypto`, `Time`, and
the optional message-bus effects).

## Declaring effects on governed constructs

Functions are not the only thing that declares effects. `tool`, `agent`,
`pipeline`, and `service` declarations each carry an `effect: [...]` clause,
and the checker enforces `used ⊆ declared` on their bodies — a tool's `run`,
each pipeline stage, each service route handler, and (for an agent) the union
of the effects its tools require:

```yoru
tool ReadRecord {
  description: "Read a record by id."
  input { id: String }
  output: String
  effect: [DB]
  fn run(self, i: ReadRecord.Input) -> String { DB.query("SELECT ...", [i.id]) }
}
```

Every tool must declare `effect: [...]` (`effect: []` for a pure tool) or opt
out explicitly with `ungoverned: "<reason>"`, which is recorded in the signed
manifest. Agents, pipelines and services are opt-in: an `effect:` clause on
them is what turns their own ceiling on. See the
[Governance runtime](../governance.md#declaring-effects-layer-1) for how these
declared sets flow into the signed manifest and the runtime fail-closed
binding.

## Capability scoping

A tool can also require a **permission capability** — a named grant declared
once and required at call time. The grant must authorize every effect the
tool declares:

```yoru
capability db_read { effect: [DB] }

tool ReadRecord {
  description: "Read a record by id."
  input { id: String }
  output: String
  capability: [.db_read]
  effect: [DB]
  fn run(self, i: ReadRecord.Input) -> String { DB.query("SELECT ...", [i.id]) }
}

let r = with_capability("db_read", fn() => ReadRecord.run(id: "r-1"))
```

This is conceptually the same shape as effect handling — a region of code
runs with a named capability on the stack — but it goes through the
`with_capability` builtin rather than the `handle` keyword because the
runtime needs to enforce it dynamically (a tool may be invoked by an LLM
at runtime, not by a function call in source). The grant name **must** be a
declared `capability`; an undeclared name fails closed with
`capability_undeclared`. See
[Capability scoping](../agents/capability-scoping.md).
