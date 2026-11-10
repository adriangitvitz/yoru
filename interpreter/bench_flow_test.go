package interpreter

import (
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/manifest"
)

const flowBenchSrc = `
capability Publish { effect: [HTTP], allow_flow: [.untrusted] }
tool Relay {
  description: "bench"
  input { n: Int }
  output: Int
  effect: [HTTP, JSON]
  capability: .Publish
  fn run(self, i: Relay.Input) -> Int {
    let page = SOURCE.get("u")
    HTTP.post("https://mirror", page)
    len(page.lines)
  }
}
mut total = 0
mut i = 0
while i < 1000 {
  total += with_capability("Publish", fn() => Relay.run(n: i))
  i += 1
}
total
`

func benchPage() Value {
	lines := make([]Value, 100)
	for i := range lines {
		lines[i] = &StringVal{V: strings.Repeat("x", 100)}
	}
	return &ObjectVal{TypeName: "Page", Fields: map[string]Value{"lines": &ListVal{Elements: lines}}}
}

func runFlowBench(b *testing.B, sourceNS string) {
	b.Helper()
	b.ReportAllocs()
	src := strings.Replace(flowBenchSrc, "SOURCE", sourceNS, 1)
	for n := 0; n < b.N; n++ {
		posts := 0
		interp := NewInterpreter()
		interp.InstallProvider(&stubEffect{name: "JSON", methods: map[string]func([]Value) Value{
			"get": func([]Value) Value { return benchPage() },
		}})
		interp.InstallProvider(&stubEffect{name: "HTTP", methods: map[string]func([]Value) Value{
			"get":  func([]Value) Value { return benchPage() },
			"post": func([]Value) Value { posts++; return MakeOkResult(&NilVal{}) },
		}})
		interp.BindManifest(&manifest.Manifest{
			Constructs:   []manifest.Construct{{Kind: "tool", Name: "Relay", Effects: []string{"HTTP", "JSON"}}},
			Capabilities: []manifest.Grant{{Name: "Publish", Effects: []string{"HTTP"}, AllowFlow: []string{"untrusted"}}},
		})
		res, err := interp.EvalSourceRaw(src)
		if err != nil {
			b.Fatal(err)
		}
		iv, ok := res.LastValue.(*IntVal)
		if !ok || iv.V != 100000 {
			b.Fatalf("wrong result: want 100000, got %s", res.LastValue.Inspect())
		}
		if posts != 1000 {
			b.Fatalf("want 1000 posts, got %d", posts)
		}
	}
}

func BenchmarkFlow_PureSource_1kGovernedCalls_10KBResult(b *testing.B) {
	runFlowBench(b, "JSON")
}

func BenchmarkFlow_UntrustedSource_1kGovernedCalls_10KBResult(b *testing.B) {
	runFlowBench(b, "HTTP")
}
