package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/audit"
)

const auditBenchSrc = `
capability bench_cap {}
tool BenchTool {
  description: "bench"
  input { n: Int }
  output: Int
  capability: [.bench_cap]
  fn run(self, i: BenchTool.Input) -> Int { i.n + 1 }
}
mut total = 0
mut i = 0
while i < 1000 {
  let r = with_capability("bench_cap", fn() => BenchTool.run(n: i))
  // output: Int tools return the raw value (pass-through), so no Result
  // match here — the denial path is covered by the audit entry assertions.
  total += r
  i += 1
}
total
`

func runAuditBench(b *testing.B, trail *audit.Trail) {
	b.Helper()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		interp := NewInterpreter()
		if trail != nil {
			interp.SetAuditTrail(trail)
		}
		res, err := interp.EvalSourceInto(auditBenchSrc)
		if err != nil {
			b.Fatal(err)
		}
		iv, ok := res.LastValue.(*IntVal)
		if !ok {
			b.Fatalf("expected IntVal result, got %T", res.LastValue)
		}
		if iv.V != 500500 {
			b.Fatalf("wrong result: want 500500, got %d", iv.V)
		}
	}
}

func BenchmarkAudit_NoTrail_1kGovernedCalls(b *testing.B) {
	runAuditBench(b, nil)
}

func BenchmarkAudit_InMemoryTrail_1kGovernedCalls(b *testing.B) {
	runAuditBench(b, audit.New("bench"))
}

func BenchmarkAudit_FlushTrail_1kGovernedCalls(b *testing.B) {
	runAuditBench(b, audit.New("bench").WithSink(discardSyncWriter{}))
}

type discardSyncWriter struct{}

func (discardSyncWriter) Write(p []byte) (int, error) { return len(p), nil }
func (discardSyncWriter) Sync() error                 { return nil }
