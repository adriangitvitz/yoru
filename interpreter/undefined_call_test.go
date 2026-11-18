package interpreter

import "testing"

func TestInterp_CallUndefinedFunction_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `nope(1)`, `runtime error: undefined function 'nope'`)
}

func TestInterp_CallNonFunctionValue_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `let n = 3
n(1)`, `runtime error: 'n' is not a function (Int)`)
}
