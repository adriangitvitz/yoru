# Yoru Benchmark Suite

Compares Yoru against Go and Python on two axes:
**performance** (wall-clock time) and **expressiveness** (lines of code).

## Quick Start

```bash
cd benchmarks
bash run_all.sh
```

## Performance Benchmarks

Each benchmark runs the same algorithm in all 3 languages.

| Benchmark | What it tests | Yoru features |
|-----------|--------------|---------------|
| Fibonacci(30) | Recursive function call overhead | `fn`, `if`, recursion |
| Loop Sum 1M | Tight loop iteration speed | `while`, `mut`, arithmetic |
| List Ops 10k | Higher-order function callbacks | `map`, `filter`, `reduce` |
| String Ops 10k | String builtin throughput | `join`, `split`, `replace`, `uppercase` |

**Expected results:** Go is compiled and will be fastest. Yoru targets
performance parity with Python — both are interpreted.

## Expressiveness Benchmarks

These compare lines of code for equivalent functionality.

| Comparison | Yoru advantage |
|-----------|---------------|
| Worker Pool | `actor` + `receive` eliminates WaitGroup/Mutex/channel close |
| Effect Testing | `handle()` replaces DI frameworks, mock structs, interfaces |
| Pipeline ETL | `pipeline` keyword replaces channel plumbing |
| AI Agent + MCP | `tool`/`agent`/`mcp` are first-class — zero boilerplate schemas |

## Structure

```
benchmarks/
├── run_all.sh              # Master runner
├── perf/                   # Performance: same algorithm, 3 languages
│   ├── fibonacci/
│   ├── loop_sum/
│   ├── list_ops/
│   └── string_ops/
└── expressiveness/         # Expressiveness: same feature, LOC comparison
    ├── worker_pool/
    ├── effect_testing/
    ├── pipeline_etl/
    └── ai_agent/
```

## Runtime Subsystem Benchmarks (Go-level, Sprint 34)

Separate from the cross-language suite above: `testing.B` benchmarks for
the runtime primitives the language sells, living next to the code they
measure. Every benchmark **asserts correctness inside the loop** — a
performance win that breaks semantics fails the benchmark.

```bash
go test ./interpreter/ -bench BenchmarkRuntime -run '^$'
go test ./stdlib/     -bench BenchmarkDB      -run '^$'
```

### Baseline — 2026-06-09, Apple M2 Max, Go 1.25.1, tree-walking interpreter

| Benchmark | ns/op | inner ops/sec | Notes |
|-----------|-------|---------------|-------|
| ActorTell_10k | 80.4ms / 10k sends | ~124k sends/sec | mailbox cap 256, single producer |
| ActorAskRoundTrip_1k | 10.1ms / 1k asks | ~99k asks/sec | synchronous round trip |
| ActorSpawn_1k | 18.1ms / 1k spawns | ~55k spawns/sec | includes one ask per actor |
| Pipeline_10k_Partition1 | 2.5ms | ~3.9M items/sec | serial transform |
| Pipeline_10k_Partition4 | 21.0ms | ~475k items/sec | **8× SLOWER than serial — see GAPS.md** |
| MatchAndQuestionOp_10k | 25.3ms | ~395k iters/sec | match guards + ? + ?? per iteration |
| DB SQLite ExecInsert | 63µs/op | — | file DB, WAL |
| DB SQLite QueryByID | 68µs/op | — | 1k-row table |
| DB SQLite TxInsertCommit | 63µs/op | — | full begin/exec/commit |
| DB Memory ExecInsert | 1.8µs/op | — | regex-matched in-memory driver |

Findings recorded at baseline time (not silently tuned — tracked in
GAPS.md): pipeline `partition: 4` costs ~8× serial throughput at 10k
items because each worker clones a child interpreter per item batch;
parallelism does not pay below (at least) ~100k items for cheap
transforms.

## Information-flow labels (Session 41, `integrity-labels`)

`go test ./interpreter/ -bench BenchmarkFlow_ -benchtime 10x -run '^$' -count=5`

The same governed loop — 1,000 calls of a tool that reads a ~10KB, 100-node
result and posts it through an `allow_flow` grant — with two sources:
a pure namespace (no labels) and an `untrusted` one (deep-labelled at the
source, scanned at the sink). Both assert the result (100,000) and 1,000 posts.

| Benchmark | ns/op (1k calls) | B/op | allocs/op |
| --- | --- | --- | --- |
| Flow_PureSource_1kGovernedCalls_10KBResult | ~11.1ms | 18.3MB | 244k |
| Flow_UntrustedSource_1kGovernedCalls_10KBResult | ~19.5ms | 32.4MB | 363k |

Labelled data costs ~8.4µs per call for a 100-node result (+75% time, +77%
bytes here), almost all of it the copy made by deep labelling: labelling
never mutates an existing value (design D2), so a labelled result is a
fresh tree. The cost is paid only by labelled data and scales with result
size. Labelling fresh provider results in place would remove the copy but
breaks the invariant for providers that return shared values (Cred's cache);
recorded in GAPS.md as a candidate, not done.

