# Partitioning and back-pressure

## `partition: N`

The `partition` stage fans data out to `N` worker goroutines for the
next transform.

```yoru
object Order { id: String, qty: Int }

fn enrich_order(o: Order) -> String { o.id + " x" + to_string(o.qty) }

fn upsert(rows: List[String]) -> Int { len(rows) }

pipeline EnrichOrders {
  source: [Order { id: "a", qty: 1 }, Order { id: "b", qty: 2 }]
  |> partition: 8
  |> transform: enrich_order
  |> sink: upsert
}
```

Each item runs through every transform on one of the `N` workers. The
results keep the order of the source, so a partitioned run returns the
same list as a serial one; only the order in which side effects happen
differs. The count must be at least 1 (`pipeline 'P': partition must be
at least 1, got 0`).

Use `partition` when:

- A transform is CPU-heavy.
- A transform issues outbound I/O that benefits from concurrency.
- The transforms' side effects can happen in any order.

## `on_error:` policy

Without an `on_error:` clause, a transform's `Result` values flow to the
next stage like any other value: `Result.Err(...)` items reach the sink.
With an `on_error:` clause — whatever policy it names — each stage
unwraps `Result.Ok(v)` to `v` and drops `Result.Err(...)` items, in both
serial and partitioned runs. The policy's arguments (a dead-letter topic,
retries, backoff) are recorded but not acted on yet: nothing is retried
and nothing is sent to a dead-letter queue.

```yoru
fn parse(line: String) -> Result[Int, Error] {
  if line == "" { Err(Error { kind: "empty", message: "blank line" }) } else { Ok(len(line)) }
}

fn store(rows: List[Int]) -> Int { len(rows) }

pipeline Ingest {
  source: ["a", "", "abc"]
  |> transform: parse
  |> sink: store
  on_error: .dead_letter_queue(
    topic: "ingest-dlq",
    max_retries: 3,
    backoff: .exponential(base: 1s, max: 60s)
  )
}
```

The `.tag(args...)` form is **leading-dot enum shorthand**. Each one
evaluates to a `Policy` object with the shape:

```
Policy {
  tag:   "dead_letter_queue",
  args:  [],
  named: { topic: "ingest-dlq", max_retries: 3, backoff: Policy { tag: "exponential", ... } }
}
```

Anything you put in there is fair game — `.retry(3)`, `.skip`,
`.escalate("ops-pager")`, whatever fits the runtime you're aiming at.

## Time-unit literals

Durations like `1s`, `500ms`, `5m`, `2h`, `1.5s` are first-class
literals. They desugar at parse time to the canonical **millisecond
count as an `Int`**:

| Literal | Value (Int ms) |
|---------|----------------|
| `1ms`   | `1`            |
| `1s`    | `1000`         |
| `1m`    | `60_000`       |
| `1h`    | `3_600_000`    |
| `1.5s`  | `1500`         |

Recognized units: `ns`, `us`, `ms`, `s`, `m`, `h`. The suffix must
immediately follow the number — `1seconds` lexes as `1` plus identifier
`seconds`, not as a malformed duration.

## `back_pressure:` policy

Same leading-dot shape as `on_error:`. Parsed today; the runtime
captures the declaration but the eager pipeline engine does not yet
apply the constraint automatically. For bounded sinks today, size your
source manually.

```yoru
fn parse(line: String) -> Int { len(line) }

pipeline Bounded {
  source: ["a", "bb"]
  |> transform: parse
  |> sink: Collector.collect()
  back_pressure: .bounded(capacity: 1024)
}
```

## When to use a pipeline vs. actors

| Need | Reach for |
|------|----------|
| Stateless transform over a stream | Pipeline |
| Stateful long-running worker | Actor |
| Pure fan-out for parallelism | Pipeline (`partition`) |
| Coordinating actors with replies | `.ask` on actor refs |

The two compose: a pipeline's sink can be `actor_ref <- Emit(item)` to
push results into an actor for further reduction.
