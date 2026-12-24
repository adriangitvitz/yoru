package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func evalRawLast(t *testing.T, src string) Value {
	t.Helper()
	res, err := NewInterpreter().EvalSourceRaw(src)
	assert.NoError(t, err, src)
	return res.LastValue
}

func TestInterp_Let_Reassign_Panics(t *testing.T) {
	evalPanicExactly(t, "let x = 1\nx = 2", "runtime error: cannot assign to immutable binding 'x'")
}

func TestInterp_Let_CompoundAssign_Panics(t *testing.T) {
	evalPanicExactly(t, "let x = 1\nx += 2", "runtime error: cannot assign to immutable binding 'x'")
	evalPanicExactly(t, "let x = 1\nx -= 2", "runtime error: cannot assign to immutable binding 'x'")
}

func TestInterp_Let_ReassignFromInnerFunction_Panics(t *testing.T) {
	evalPanicExactly(t, "let total = 0\nfn bump() { total = total + 1 }\nbump()", "runtime error: cannot assign to immutable binding 'total'")
}

func TestInterp_Param_Reassign_Panics(t *testing.T) {
	evalPanicExactly(t, "fn f(n: Int) { n = 3 }\nf(1)", "runtime error: cannot assign to immutable binding 'n'")
}

func TestInterp_LambdaParam_Reassign_Panics(t *testing.T) {
	evalPanicExactly(t, "map([1], fn(n: Int) => { n = 3 })", "runtime error: cannot assign to immutable binding 'n'")
}

func TestInterp_Mut_Reassign_Allowed(t *testing.T) {
	assert.Equal(t, &IntVal{V: 3}, evalRawLast(t, "mut x = 1\nx = 2\nx += 1\nx"))
}

func TestInterp_MutShadowingLetInInnerScope_IsMutable(t *testing.T) {
	assert.Equal(t, &IntVal{V: 9}, evalRawLast(t, "let x = 1\nfn f() -> Int { mut x = 5\nx = 9\nx }\nf()"))
}

func TestInterp_LetRedeclaredAsMutInSameScope_IsMutable(t *testing.T) {
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, "let x = 1\nmut x = 1\nx = 2\nx"))
}

func TestInterp_ForVariable_IsMutable(t *testing.T) {
	assert.Equal(t, &IntVal{V: 20}, evalRawLast(t, "mut s = 0\nfor i in [1, 2] { i = i * 10\ns = s + i }\nfor j in [] { }\ns - 10"))
}

func TestInterp_AssignUndefined_Panics(t *testing.T) {
	evalPanicExactly(t, "y = 5", "runtime error: undefined variable 'y'")
}

func TestInterp_DestructuredName_Reassign_Panics(t *testing.T) {
	evalPanicExactly(t, "let [a, b] = [1, 2]\na = 5", "runtime error: cannot assign to immutable binding 'a'")
}

func TestInterp_MatchArmBinding_Reassign_Panics(t *testing.T) {
	evalPanicExactly(t, "match Option.Some(1) {\n  Some(v) => { v = 2 }\n  _ => 0\n}", "runtime error: cannot assign to immutable binding 'v'")
}
