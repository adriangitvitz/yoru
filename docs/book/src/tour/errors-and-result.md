# Errors and `Result`

Yoru has no exceptions. Functions that can fail return `Result[T, E]`:

```yoru,ignore
enum Result[T, E] {
  Ok(value: T)
  Err(error: E)
}
```

`Ok(v)`, `Err(e)`, `Some(v)` and `None` are short forms of
`Result.Ok(v)`, `Result.Err(e)`, `Option.Some(v)` and `Option.None`:

```yoru
fn half(n: Int) -> Result[Int, String] {
  if n % 2 == 0 { Ok(n / 2) } else { Err("odd") }
}

fn first(xs: [Int]) -> Option[Int] {
  if len(xs) == 0 { None } else { Some(xs[0]) }
}
```

The standard error shape used by the runtime is:

```yoru
object Error { kind: String, message: String }
```

Common `kind` values produced by the runtime (not exhaustive — each
provider documents its own family):

| Source | Kind |
|--------|------|
| List / string / bytes index out of range | `index_out_of_bounds` |
| `actor.ask(...)` timed out | `ask_timeout` |
| Sending to a stopped actor (mailbox closed) | `actor_stopped` |
| `agent.chat(...)` timed out | `chat_timeout` |
| Agent reasoning loop failed | `agent_error` |
| LLM client not configured | `llm_not_configured` |
| HTTP request failed (timeout, bad URL, refused) | `http_request_failed` |
| TLS peer verification failed (unknown CA, expired, wrong host) | `http_tls_verify_failed` |
| `JSON.decode(body, "T")` missing field or unknown type | `json_decode_failed` |
| Tool called outside its capability scope | `capability_denied` |
| Database failures (bad SQL, params, connection, contention) | `db_query_failed`, `db_exec_failed`, `db_param_mismatch`, `db_open_failed`, `db_busy`, `db_conn_lost`, `db_auth_failed`, ... (see [DB](../stdlib/db.md)) |
| `DB.transaction` body panicked / handle reused / write conflict | `db_transaction_panic`, `db_tx_done`, `db_tx_conflict` (retryable) |
| Metric misuse (bad name, negative observation, label/cardinality) | `metric_invalid_name`, `metric_negative_observation`, `metric_label_mismatch`, `metric_kind_mismatch`, `metric_cardinality_exceeded` |
| Supervisor input validation (bad strategy, unknown child name) | `supervisor_bad_args` |
| Supervisor failed to spawn a child | `supervisor_start_failed` |

## The `?` operator

`?` is **postfix**. On `Ok(v)` or `Some(v)` it unwraps to `v`. On
`Err(e)` or `None` it returns early from the enclosing function with that
value — so the enclosing function must itself return `Result` or
`Option`:

```yoru
fn first_plus_one(xs: List[Int]) -> Result[Int, Error] {
  let v = xs[0]?       // index_out_of_bounds propagates out as Err
  Ok(v + 1)
}
```

`yoru check` rejects `?` on a `Result` or `Option` inside a function that
returns something else (`'?' needs 'bad' to return Result or Option, but
it returns Int`) and at the top level (`'?' used outside a function`).
`?` never converts one into the other, so the kinds must match: `?` on a
`Result` (or on an operation typed `T | Err`) needs a function that
returns `Result` with the same error type, and `?` on an `Option` needs
one that returns `Option`:

```text
'?' on String | Err propagates an Err, so 'read' must return Result, but it returns Option[String]
'?' on Option[Int] propagates None, so 'outer' must return Option, but it returns Result[Int, Error]
'?' on Result[Int, DbError] propagates a DbError, but 'outer' returns Result[Int, AppError]
```

To turn one into the other, say so: `match` the `Err` and return
`None`, or use `??` with a fallback. Where the checker cannot see the
type, the runtime enforces the same rule: an `Err` reaching the end of a
function that does not return `Result` (or a `None` one that does not
return `Option`) stops the program with `'?' cannot propagate Err out of 'first'
(it returns Int): index_out_of_bounds: list index 0 out of range (len 0)`
instead of handing an `Err` to a caller that expects an `Int`. A lambda without a declared return type
propagates freely.

The `?` operator passes plain (non-`Result`) values through unchanged.

Division is not one of the operations that return a `Result`: `a / b`
is an `Int`, and a zero divisor stops the program (`integer division by
zero`), the same way integer overflow does. When a zero divisor is an
expected input, check it and return the error yourself:

```yoru
fn safe_div(a: Int, b: Int) -> Result[Int, Error] {
  if b == 0 {
    return Err(Error { kind: "div_by_zero", message: "divisor is zero" })
  }
  Ok(a / b)
}
```

## The `??` operator

`??` is **infix**. It supplies a fallback when the left side is `Err`,
`None`, or `nil`.

```yoru,ignore
let q = (10 / divisor) ?? 0
let m = Map.of("name", "Ada")
let name = m.get("missing") ?? "anonymous"
```

The fallback is evaluated lazily — if the left side is `Ok`/some, the
right side is not touched.

## Pattern matching for richer recovery

When you want to inspect the error before deciding, use `match`.

```yoru,ignore
match HTTP.get(url) {
  Err(e) if e.kind == "http_request_failed" => {
    Log.warn("retrying " + url)
    HTTP.get(url)
  }
  Err(e) => {
    Log.error("giving up: " + e.kind)
    internal_error("upstream failed")
  }
  r => r
}
```

## Don't catch what shouldn't be caught

If a function returns `Result`, it is saying *"this can fail in a way the
caller might recover from."* Internal invariants (impossible-by-construction
states) should remain ordinary code paths, not wrapped in `Result`. The
type checker is already enforcing them; do not water down the signal.
