# Building a pipeline

A **pipeline** is a typed chain of source → transforms → sink. Pipelines
are declarative: you describe the stages, the runtime takes care of
threading data through them.

## A minimal pipeline

```yoru
pipeline Squares {
  source: List.of([1, 2, 3, 4, 5, 6])
  |> transform: fn(x: Int) -> Int { x * x }
  |> sink: Collector.collect()
}

fn main() {
  let results = Squares.run()
  println(to_string(results))   // [1, 4, 9, 16, 25, 36]
}
```

The pieces:

| Stage       | Purpose                                                     |
|-------------|-------------------------------------------------------------|
| `source:`   | Where data comes from. Any expression producing a list or stream. |
| `transform:` | Apply a function to each element. |
| `sink:`     | Where the result lands. `Collector.collect()` returns a list; a function receives the whole list and its result is what `run()` returns. Without a sink, `run()` returns the list. |

`|>` is the **pipe-forward** operator. It composes stages left to right.

### Filtering

A transform that returns `Bool` does **not** act as a filter — its
output (a list of booleans) just flows downstream. To filter, drop
items by returning `nil` from a transform (the runtime skips nil
results before the next stage):

```yoru
pipeline EvenSquares {
  source: List.of([1, 2, 3, 4, 5, 6])
  |> transform: fn(x: Int) -> Int { x * x }
  |> transform: fn(x: Int) { if x % 2 == 0 { x } else { nil } }
  |> sink: Collector.collect()
}
```

For richer filter logic, run the pipeline to completion and post-filter
with the top-level `filter(xs, pred)` builtin.

## Naming things

Each stage can be a `fn` literal or a reference to a named function or
tool's `.run` method:

```yoru,ignore
fn parse_record(raw: String) -> Record { ... }
fn enrich(rec: Record) -> EnrichedRecord effect [DB] { ... }

pipeline Ingest {
  source: File.lines("input.csv")
  |> transform: parse_record
  |> transform: enrich
  |> sink: Collector.collect()
}
```

This makes each stage independently testable.

`yoru check` follows the element type through the stages: the source's
element type must be what the first transform takes, and each
transform's return type must be what the next one takes.

| Mistake | Error |
| --- | --- |
| a stage takes a different type than the previous one produces | `pipeline 'Bad': transform 2 takes Int, but transform 1 produces String` |
| the first transform does not take the source's elements | `pipeline 'Bad': transform 1 takes Int, but the source produces String` |
| a transform that is not a function | `pipeline 'Bad': transform 1 is not a function (got Int)` |
| a source that is not a list | `pipeline 'Bad': source must be a List, got Int` |
| `Nope.run()` with no such pipeline | `undefined pipeline, tool or mesh 'Nope'` |

A transform without a declared return type (like the `nil` filter above)
produces an unchecked element type. The run-time checks mirror these:
a non-function transform or sink and a non-list source fail the run.

## Running a pipeline

```yoru,ignore
let out = Ingest.run()
```

Pipelines run **eagerly** today — the entire source materialises before
transforms apply. Use bounded sources for large datasets, or chunk your
input manually.

## Errors inside a stage

If a transform returns `Result.Err(...)`, the value flows downstream like
any other unless the pipeline has an `on_error:` clause, which drops
`Err` items and unwraps `Ok` ones (see
[Partitioning and back-pressure](./partitioning.md)). A transform that
fails at run time (a runtime error) stops the run with that error.
