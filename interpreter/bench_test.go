package interpreter

// Runtime subsystem benchmarks (Sprint 34, T8). Each benchmark runs a
// self-contained Yoru program with a large inner-op count (so parse +
// typecheck cost is amortized) and VERIFIES the program's result every
// iteration — a performance win that breaks semantics must fail here,
// not land silently. Baselines are recorded in benchmarks/README.md.
//
// Run: go test ./interpreter/ -bench BenchmarkRuntime -benchtime 5x -run ^$

import (
	"testing"
)

// runBenchProgram evaluates src b.N times, checks the final Int value,
// and reports inner-ops/sec.
func runBenchProgram(b *testing.B, src string, want int64, innerOps float64) {
	b.Helper()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		interp := NewInterpreter()
		res, err := interp.EvalSourceInto(src)
		if err != nil {
			b.Fatal(err)
		}
		iv, ok := res.LastValue.(*IntVal)
		if !ok {
			b.Fatalf("expected IntVal result, got %T", res.LastValue)
		}
		if iv.V != want {
			b.Fatalf("wrong result: want %d, got %d — benchmark broke semantics", want, iv.V)
		}
	}
	b.ReportMetric(float64(b.N)*innerOps/b.Elapsed().Seconds(), "innerops/sec")
}

func BenchmarkRuntime_ActorTell_10k(b *testing.B) {
	runBenchProgram(b, `
actor Counter {
  state count: Int = 0
  receive Add { self.count += 1 }
  receive Get -> Int { self.count }
}
let c = spawn Counter()
mut i = 0
while i < 10000 {
  c <- Add
  i += 1
}
c.ask(Get) ?? -1
`, 10000, 10000)
}

func BenchmarkRuntime_ActorAskRoundTrip_1k(b *testing.B) {
	runBenchProgram(b, `
actor Echo {
  receive Ping -> Int { 1 }
}
let e = spawn Echo()
mut total = 0
mut i = 0
while i < 1000 {
  total += (e.ask(Ping) ?? 0)
  i += 1
}
total
`, 1000, 1000)
}

func BenchmarkRuntime_ActorSpawn_1k(b *testing.B) {
	runBenchProgram(b, `
actor Worker {
  receive Probe -> Int { 1 }
}
mut alive = 0
mut i = 0
while i < 1000 {
  let w = spawn Worker()
  alive += (w.ask(Probe) ?? 0)
  i += 1
}
alive
`, 1000, 1000)
}

func BenchmarkRuntime_Pipeline_10k_Partition1(b *testing.B) {
	runBenchProgram(b, `
pipeline Double {
  source: range(10000)
  |> transform: fn(x: Int) -> Int { x * 2 }
  |> sink: Collector.collect()
}
len(Double.run())
`, 10000, 10000)
}

func BenchmarkRuntime_Pipeline_10k_Partition4(b *testing.B) {
	runBenchProgram(b, `
pipeline Double {
  source: range(10000)
  |> transform: fn(x: Int) -> Int { x * 2 }
  |> partition: 4
  |> sink: Collector.collect()
}
len(Double.run())
`, 10000, 10000)
}

func BenchmarkRuntime_MatchAndQuestionOp_10k(b *testing.B) {
	runBenchProgram(b, `
fn classify(x: Int) -> Int {
  match x {
    n if n % 3 == 0 => 0,
    n if n % 3 == 1 => 1,
    _ => 2
  }
}
fn safe_div(a: Int, b: Int) -> Result[Int, Error] {
  Result.Ok(a / b)
}
fn step(x: Int) -> Result[Int, Error] {
  let d = safe_div(x, 7)?
  Result.Ok(classify(d))
}
mut total = 0
mut i = 1
while i <= 10000 {
  total += step(i) ?? 0
  i += 1
}
total
`, 9996, 10000)
}
