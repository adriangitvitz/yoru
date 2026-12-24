package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResult_ShortConstructors(t *testing.T) {
	assert.Equal(t, "Result.Ok(value: 3)", evalRawLast(t, "Ok(3)").Inspect())
	assert.Equal(t, "Result.Err(error: boom)", evalRawLast(t, "Err(\"boom\")").Inspect())
	assert.Equal(t, "Option.Some(value: 1)", evalRawLast(t, "Some(1)").Inspect())
	assert.Equal(t, "Option.None", evalRawLast(t, "None").Inspect())
	assert.Equal(t, &BoolVal{V: true}, evalRawLast(t, "Ok(3) == Result.Ok(3)"))
}

func TestResult_UserDefinedOkShadowsConstructor(t *testing.T) {
	assert.Equal(t, &IntVal{V: 7}, evalRawLast(t, "fn Ok(x: Int) -> Int { x + 6 }\nOk(1)"))
}

func TestTry_OnOptionSome_Unwraps(t *testing.T) {
	src := "fn f() -> Option[Int] {\n  let v = Some(4)?\n  Some(v + 1)\n}\nf()"
	assert.Equal(t, "Option.Some(value: 5)", evalRawLast(t, src).Inspect())
}

func TestTry_OnOptionNone_ReturnsNone(t *testing.T) {
	src := "fn f() -> Option[Int] {\n  let v = None?\n  Some(v + 1)\n}\nf()"
	assert.Equal(t, "Option.None", evalRawLast(t, src).Inspect())
}

func TestTry_ErrOutOfNonResultFunction_Panics(t *testing.T) {
	src := "fn first(xs: List[Int]) -> Int {\n  let v = xs[0]?\n  v + 1\n}\nfirst([])"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate Err out of 'first' (it returns Int): index_out_of_bounds: list index 0 out of range (len 0)")
}

func TestTry_ErrOutOfMain_Panics(t *testing.T) {
	src := "fn main() {\n  let n = parse_int(\"x\")?\n  println(n)\n}\nmain()"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate Err out of 'main' (it returns nothing): parse_failed: cannot convert \"x\" to Int")
}

func TestTry_NoneOutOfNonOptionFunction_Panics(t *testing.T) {
	src := "fn f() -> Int {\n  let v = None?\n  1\n}\nf()"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate None out of 'f' (it returns Int)")
}

func TestTry_ErrAtTopLevel_Panics(t *testing.T) {
	evalPanicExactly(t, "let n = parse_int(\"x\")?\nn", "runtime error: '?' cannot propagate Err out of the top level: parse_failed: cannot convert \"x\" to Int")
}

func TestTry_CustomErrPayload_ShownInMessage(t *testing.T) {
	src := "enum AppError {\n  NotFound(id: String)\n}\nfn f() -> Int {\n  let v = Result.Err(AppError.NotFound(id: \"u2\"))?\n  1\n}\nf()"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate Err out of 'f' (it returns Int): AppError.NotFound(id: u2)")
}

func TestTry_InUntypedLambda_Propagates(t *testing.T) {
	src := "let g = fn(s: String) => { parse_int(s)? + 1 }\ng(\"x\")"
	assert.Equal(t, "Result.Err(error: Error { kind: parse_failed, message: cannot convert \"x\" to Int })", evalRawLast(t, src).Inspect())
}

func TestTry_InResultFunction_StillPropagates(t *testing.T) {
	src := "fn f(s: String) -> Result[Int, Error] {\n  let n = parse_int(s)?\n  Ok(n * 2)\n}\nf(\"x\")"
	assert.Equal(t, "Result.Err(error: Error { kind: parse_failed, message: cannot convert \"x\" to Int })", evalRawLast(t, src).Inspect())
}
