package typechecker

import "testing"

func TestChecker_DivisionByLiteralZero(t *testing.T) {
	checkErrorsExactly(t, "fn f(x: Int) -> Int { x / 0 }", "division by zero")
}

func TestChecker_ModuloByLiteralZero(t *testing.T) {
	checkErrorsExactly(t, "fn f(x: Float) -> Float { x % 0.0 }", "modulo by zero")
}

func TestChecker_DivisionByVariable_IsInt(t *testing.T) {
	checkOK(t, "fn f(a: Int, b: Int) -> Int { a / b + 1 }")
}

func TestChecker_DivisionResultBindsAsInt(t *testing.T) {
	checkErrorsExactly(t, "fn f(a: Int, b: Int) -> String { let q: String = a / b\nq }", "type mismatch: expected String, got Int")
}
