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
error. The optional providers above are not checked statically.

```text
DB has no operation 'execute' — use exec, query, query_one, transaction
argument 1 of 'Crypto.sha256': expected String, got Int
operation 'Time.format' expects 2 arguments, got 1
```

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
