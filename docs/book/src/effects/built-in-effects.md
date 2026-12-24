# Built-in effects

These effect names are reserved and recognised by the type-checker
(`typechecker/checker.go`'s `defaultKnownEffects`). Provider
installation is separate — some are wired up automatically by
`stdlib.InstallAll`, others are allow-listed as effect labels you may
declare but have no runtime provider yet.

| Effect       | Provider installed by `stdlib.InstallAll`? | Operations / how surfaced                                                                 |
|--------------|---------------------------------------------|--------------------------------------------------------------------------------------------|
| `IO`         | No (built-in toplevel functions)            | `println`, `print`, `env`, `assert`. Annotate as `[IO]` when documenting side-effecting fns. |
| `Log`        | Yes                                          | `Log.debug`, `Log.info`, `Log.warn`, `Log.error`, `Log.info_fields`, `Log.error_fields`, `Log.with` |
| `JSON`       | Yes                                          | `JSON.encode`, `JSON.decode`, `JSON.get`, `JSON.pretty`, `JSON.merge`                       |
| `HTTP`       | Yes                                          | `HTTP.get`, `HTTP.post`, `HTTP.client({ca, cert, key})` for custom-CA / mTLS calls          |
| `DB`         | Yes (driver from `DB_URL`: SQLite, Postgres; in-memory test driver when unset) | `DB.query`, `DB.query_one`, `DB.exec`, `DB.transaction(fn(tx) => ...)` — see [DB](../stdlib/db.md) |
| `Crypto`     | Yes                                          | `Crypto.sha256`, `Crypto.hmac_sha256`, `Crypto.random_hex`, `Crypto.base64url_encode/decode`, `Crypto.constant_time_eq` |
| `Time`       | Yes                                          | `Time.now_unix`, `Time.now_ms`, `Time.now_iso`, `Time.sleep`, `Time.add`, `Time.format`, `Time.parse` |
| `Subprocess` | Yes                                          | Subprocess invocation; see `stdlib/subprocess.go`.                                          |
| `Label`      | No (core, installed by every interpreter)   | `Label.endorse(v, reason)` removes `untrusted`, `Label.declassify(v, reason)` removes `private` — see [Information flow](../governance/information-flow.md) |
| `LLM`        | No (surfaced via `agent` declarations)       | An `agent`'s `.chat(...)` triggers the LLM call. No direct `LLM.complete(...)` builtin exists. |
| `Metric`     | Yes                                          | `Metric.inc(name, labels?)`, `Metric.gauge_set(name, v, labels?)`, `Metric.observe(name, v, labels?)`, `Metric.expose()` — Prometheus text format; services auto-serve it at `GET /metrics`. |
| `Checkpoint` | Yes                                          | `Checkpoint.save(path, value) -> Result[Nil]`, `Checkpoint.load(path) -> Result[Option[value]]` — durable execution; persists the serializable data subset (live handles fail loudly). See [Durable execution](#durable-execution). |
| `Agent`, `Spawn`, `Stream`, `Clock` | No                   | Allow-listed effect labels. Use them to annotate functions even though no provider ships today. |

Opt-in providers — auto-installed when their env var is present:

| Effect   | Env var          | Operations                                                                                                |
|----------|------------------|-----------------------------------------------------------------------------------------------------------|
| `Redis`  | `REDIS_URL`      | `lpush`, `rpush`, `lpop`, `brpop`, `llen`, `get`, `set`, `del`, `publish`, `xadd`, `xread_next`, `ping`   |
| `Rabbit` | `RABBITMQ_URL`   | `publish`, `consume` (returns `Delivery{body, ack_id}`), `ack`, `queue_size`, `ping`                      |
| `SQS`    | `AWS_REGION` + creds (`SQS_ENDPOINT_URL` optional) | `create_queue`, `send_message`, `receive_message`, `delete_message`, `queue_size`, `ping` |
| `Kafka`  | `KAFKA_BROKERS`  | `write_message`, `read_message`, `commit`, `create_topic`, `ping`                                         |

The optional bus providers all return `Delivery{body, ack_id}` on read,
so manual ACK gives you at-least-once delivery without leaking the
underlying client semantics into application code.

## Calls are checked

`yoru check` knows the operations of `Crypto`, `JSON`, `Time`, `Log`,
`FS`, `Path`, `DB`, `HTTP`, `Fuzzy`, `Diff` and `Checkpoint`: a call to an
operation that does not exist, with the wrong number of arguments, or
with an `Int` where a `String` is expected (or the reverse) is a type
error, and the call's result has the type in the table below. The optional providers above are not checked statically.

```text
DB has no operation 'execute' — use exec, query, query_one, transaction
argument 1 of 'Crypto.sha256': expected String, got Int
operation 'Time.format' expects 2 arguments, got 1
```

## What each operation returns

The return contract belongs to the effect namespace, and `yoru check`
types every call with it. Many operations return the value **directly**
on success and `Result.Err` on failure; they are typed `T | Err` (and
`DB.query_one` is `Object | nil | Err`, because a missing row is `nil`).
The success value is never wrapped in `Ok`.

A `T | Err` value has to be handled before it is used as a `T`:

```yoru
fn status_of(url: String) -> Int effect [HTTP] {
  match HTTP.get(url) {
    Err(e) => 0,
    resp => resp.status
  }
}

fn body_or_empty(url: String) -> String effect [HTTP] {
  let resp = HTTP.get(url) ?? HttpResponse { status: 0, headers: Map.new(), body: "" }
  resp.body
}

fn first_name() -> Result[String, Error] effect [DB] {
  let row = DB.query_one("SELECT * FROM users WHERE id = $1", ["1"])?
  match row {
    nil => Ok("nobody"),
    r => Ok(to_string(r.name))
  }
}
```

- `match` narrows: after an `Err(e)` arm (and a `nil` arm), the binding
  arm has the plain value type. An `Ok(v)` arm on an operation that
  returns its value unwrapped is a type error (`pattern 'Ok' never
  matches String | Err — the success value is not wrapped in Ok`),
  because it would never match.
- `?` removes `Err` and propagates it, so the enclosing function must
  return `Result` (with error type `Error`, or none named); an `Option`
  function is rejected, because the `Err` would leave it unchanged. It
  leaves `nil` in place.
- `??` removes both `Err` and `nil`; the fallback must have the value
  type.
- Using the value before handling it is rejected: `cannot access field
  'body' on HttpResponse | Err — handle the Err first (match, ? or ??)`,
  `cannot index [Object] | Err — …`, `type mismatch: expected String,
  got String | Err`.

A function signature cannot name `T | Err` yet, so a function that
returns the raw result of such an operation leaves its return type out
or handles the `Err` first.

`HttpResponse { status: Int, headers: Map[String, String], body: String }`,
`FileSlice` and `WriteResult` are built-in object types, reserved names
that a program cannot redeclare. `HttpResponse` is what the HTTP
*client* returns; it is unrelated to the `Response` a service handler
returns. At run time the real provider's value is still tagged
`Response`; the checker compares the fields, not the tag.

| Operation | Returns |
|-----------|---------|
| `Checkpoint.load` | `Result[Option[Any], Error]` |
| `Checkpoint.save` | `Result[Nil, Error]` |
| `Crypto.base64url_decode` | `String \| Err` |
| `Crypto.base64url_encode` | `String` |
| `Crypto.constant_time_eq` | `Bool` |
| `Crypto.hmac_sha256` | `String` |
| `Crypto.random_hex` | `String \| Err` |
| `Crypto.sha256` | `String` |
| `DB.exec` | `Int \| Err` |
| `DB.query` | `[Object] \| Err` |
| `DB.query_one` | `Object \| nil \| Err` |
| `DB.transaction` | `Any \| Err` |
| `Diff.unified` | `String \| Err` |
| `Diff.unified_named` | `String \| Err` |
| `FS.copy` | `Int \| Err` |
| `FS.delete` | `Nil \| Err` |
| `FS.exists` | `Bool` |
| `FS.is_binary` | `Bool \| Err` |
| `FS.list` | `[Object] \| Err` |
| `FS.list_recursive` | `[Object] \| Err` |
| `FS.mkdir` | `Nil \| Err` |
| `FS.read` | `String \| Err` |
| `FS.read_bytes` | `Bytes \| Err` |
| `FS.read_lines` | `FileSlice \| Err` |
| `FS.stat` | `Object \| Err` |
| `FS.with_session` | `Any` |
| `FS.write` | `Int \| Err` |
| `FS.write_bytes` | `Int \| Err` |
| `FS.write_tracked` | `Int \| Err` |
| `FS.write_tracked_with` | `WriteResult \| Err` |
| `FS.write_with` | `WriteResult \| Err` |
| `Fuzzy.find_replace` | `Object \| Err` |
| `HTTP.client` | `Object \| Err` |
| `HTTP.get` | `HttpResponse \| Err` |
| `HTTP.post` | `HttpResponse \| Err` |
| `JSON.decode` | `Any \| Err` |
| `JSON.encode` | `String \| Err` |
| `JSON.get` | `Any` |
| `JSON.merge` | `Object` |
| `JSON.pretty` | `String \| Err` |
| `Log.debug` | `Nil` |
| `Log.error` | `Nil` |
| `Log.error_fields` | `Nil` |
| `Log.info` | `Nil` |
| `Log.info_fields` | `Nil` |
| `Log.warn` | `Nil` |
| `Log.with` | `Nil` |
| `Path.basename` | `String` |
| `Path.dirname` | `String` |
| `Path.extname` | `String` |
| `Path.is_within` | `Bool` |
| `Path.join` | `String` |
| `Path.resolve` | `String \| Err` |
| `Time.add` | `Int` |
| `Time.format` | `String` |
| `Time.now_iso` | `String` |
| `Time.now_ms` | `Int` |
| `Time.now_unix` | `Int` |
| `Time.parse` | `Int \| Err` |
| `Time.sleep` | `Nil` |

`Any` means the checker does not know the shape (`JSON.decode` without a
type name, `JSON.get`, `FS.with_session` and `DB.transaction`, which
return what their callback returns). `JSON.decode(s, "User")` with a
literal name of a declared object is typed `User | Err`.

Two limits apply. An argument that does not have the declared parameter
type makes most operations return `Result.Err{kind: "*_bad_args"}` even
where the table shows no `Err`; when the checker knows the argument
types, that cannot happen. And a Go provider installed with
`InstallProvider` is trusted to keep these contracts; nothing checks its
return values at run time.

## Declaring vs. handling

You **declare** an effect on a function by adding it to the function's
`effect [...]` list. The compiler refuses to compile a call into a
context that does not cover all declared effects.

You **handle** an effect by either:

1. Calling the function from inside a `handle(EffectName) { ... } in
   ...` block (substitutes a provider scoped to the body), or
2. Propagating the effect up to a context that has a provider (for the
   stdlib-installed effects, that is the top-level `yoru run`).

## Durable execution

`Checkpoint` is a governed effect that persists progress so a workflow can
resume after a crash or restart:

```yoru
tool Resumable {
  description: "Do step 1, checkpoint, then step 2."
  input { path: String }
  output: String
  effect: [Checkpoint]
  fn run(self, i: Resumable.Input) -> String {
    match Checkpoint.load(i.path) {
      Ok(state) => match state {
        Some(s) => "resumed: " + to_string(s),
        None => {
          let _ = Checkpoint.save(i.path, "step-1-done")
          "started"
        }
      },
      Err(e) => "checkpoint error: " + e.kind
    }
  }
}
```

Only the serializable **data** subset round-trips (primitives + list / map /
object / enum / bytes); closures, channels, and actor references **fail
loudly** rather than silently drop — a resumed workflow recovers its
*behavior* from the unchanged source and its *data* from the checkpoint.
Because it is an effect, checkpointing is effect-checked, capability-gated,
and audited like any other. See
[Governance runtime](../governance.md#durable-execution-layer-6).

## Custom providers from Go

If you need a custom backing implementation (a mock for tests, a
proprietary provider in production), construct the interpreter
manually:

```go
interp := interpreter.NewInterpreter()
interp.InstallProvider(&MyCustomProvider{})
stdlib.InstallAll(interp, os.Stderr)
interp.EvalSourceInto(source)
```

Providers are scoped per-interpreter — concurrent HTTP request handlers
each get isolated state.
