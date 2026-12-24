package interpreter

import "testing"

func TestEffect_HandlerMissingOperation_Panics(t *testing.T) {
	src := "effect Metrics {\n  count(name: String, n: Int) -> Void\n}\nhandle(Metrics) {\n  using: { other: fn() => 1 }\n} in {\n  Metrics.count(\"x\", 1)\n}"
	evalPanicExactly(t, src, "runtime error: handler for effect 'Metrics' has no operation 'count'")
}
