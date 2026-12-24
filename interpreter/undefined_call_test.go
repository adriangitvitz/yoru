package interpreter

import "testing"

func TestInterp_CallUndefinedFunction_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `nope(1)`, `runtime error: undefined function 'nope'`)
}

func TestInterp_CallNonFunctionValue_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `let n = 3
n(1)`, `runtime error: 'n' is not a function (Int)`)
}

func TestInterp_EvalSourceInto_KnowsHostInjectedBuiltins(t *testing.T) {
	interp := NewInterpreter()
	interp.Env().Set("host_answer", &BuiltinVal{Name: "host_answer", Fn: func([]Value) (Value, error) {
		return &IntVal{V: 42}, nil
	}})
	res, err := interp.EvalSourceInto("host_answer()")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.LastValue.(*IntVal).V != 42 {
		t.Fatalf("got %v", res.LastValue)
	}
}

func TestInterp_ReadUndefinedVariable_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `println(nope)`, `runtime error: undefined variable 'nope'`)
}

func TestInterp_UnboundLambdaFreeVariable_IsRuntimeError(t *testing.T) {
	evalPanicExactly(t, `let f = fn(x: Int) => x + missing
f(1)`, `runtime error: undefined variable 'missing'`)
}
