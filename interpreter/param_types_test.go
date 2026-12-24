package interpreter

import "testing"

func TestCall_LambdaPrimitiveParamType_CheckedAtRunTime(t *testing.T) {
	evalPanicExactly(t, "let g = fn(s: String) -> String { s }\ng(5)", "runtime error: argument 's' of '<lambda>': expected String, got Int")
}

func TestCall_FnPrimitiveParamType_CheckedOnRawPath(t *testing.T) {
	evalPanicExactly(t, "fn twice(n: Int) -> Int { n * 2 }\ntwice(\"a\")", "runtime error: argument 'n' of 'twice': expected Int, got String")
}

func TestCall_HandlerParamType_CheckedWhenProviderCalls(t *testing.T) {
	src := "effect Sink {\n  put(v: String) -> Void\n}\nhandle(Sink) {\n  using: { put: fn(v: String) => v }\n} in {\n  Sink.put(Err(Error { kind: \"k\", message: \"m\" }))\n}"
	evalPanicExactly(t, src, "runtime error: argument 'v' of '<lambda>': expected String, got Result")
}
