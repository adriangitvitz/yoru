package typechecker

import "testing"

const metricsDecl = "effect Metrics {\n  count(name: String, n: Int) -> Void\n  total() -> Int\n}\n"

func TestChecker_CustomEffect_UnknownOperation(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> Int effect [Metrics] {\n  Metrics.bogus()\n  1\n}",
		"effect 'Metrics' has no operation 'bogus'")
}

func TestChecker_CustomEffect_OperationArity(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> Int effect [Metrics] {\n  Metrics.count(\"x\")\n  1\n}",
		"function 'count' expects 2 arguments, got 1")
}

func TestChecker_CustomEffect_OperationArgType(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> Int effect [Metrics] {\n  Metrics.count(1, 2)\n  1\n}",
		"argument 1 of 'count': expected String, got Int")
}

func TestChecker_CustomEffect_OperationReturnType(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> String effect [Metrics] {\n  Metrics.total()\n}",
		"return type mismatch: expected String, got Int")
}

func TestChecker_Handler_MissingOperation(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> Int {\n  handle(Metrics) {\n    using: { count: fn(name: String, n: Int) => println(name) }\n  } in {\n    1\n  }\n}",
		"handler for 'Metrics' is missing operation 'total'")
}

func TestChecker_Handler_ExtraOperation(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn f() -> Int {\n  handle(Metrics) {\n    using: { count: fn(name: String, n: Int) => println(name), total: fn() => 0, reset: fn() => 0 }\n  } in {\n    1\n  }\n}",
		"handler for 'Metrics' has no operation 'reset'")
}

func TestChecker_Handler_CompleteLiteralIsAccepted(t *testing.T) {
	checkOK(t, metricsDecl+"fn g() -> Int effect [Metrics] {\n  Metrics.count(\"a\", 1)\n  Metrics.total()\n}\nfn f() -> Int {\n  handle(Metrics) {\n    using: { count: fn(name: String, n: Int) => println(name), total: fn() => 7 }\n  } in {\n    g()\n  }\n}")
}
