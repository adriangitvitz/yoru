package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInterp_Binary_StringPlusInt_Panics(t *testing.T) {
	evalPanicExactly(t, `"v" + 1`, "runtime error: cannot apply '+' to String and Int")
}

func TestInterp_Binary_IntPlusString_Panics(t *testing.T) {
	evalPanicExactly(t, `1 + "v"`, "runtime error: cannot apply '+' to Int and String")
}

func TestInterp_Binary_IntPlusFloat_Panics(t *testing.T) {
	evalPanicExactly(t, `1 + 2.5`, "runtime error: cannot apply '+' to Int and Float")
}

func TestInterp_Binary_StringMinusInt_Panics(t *testing.T) {
	evalPanicExactly(t, `"v" - 1`, "runtime error: cannot apply '-' to String and Int")
}

func TestInterp_Binary_StringMinusString_Panics(t *testing.T) {
	evalPanicExactly(t, `"a" - "b"`, "runtime error: cannot apply '-' to String and String")
}

func TestInterp_Binary_BoolPlusBool_Panics(t *testing.T) {
	evalPanicExactly(t, `true + false`, "runtime error: cannot apply '+' to Bool and Bool")
}

func TestInterp_Binary_IntLessThanFloat_Panics(t *testing.T) {
	evalPanicExactly(t, `1 < 2.0`, "runtime error: cannot apply '<' to Int and Float")
}

func TestInterp_Binary_NilPlusInt_Panics(t *testing.T) {
	evalPanicExactly(t, `nil + 1`, "runtime error: cannot apply '+' to Nil and Int")
}

func TestInterp_Binary_ResultMinusResult_Panics(t *testing.T) {
	evalPanicExactly(t, `parse_int("a") - parse_int("b")`, "runtime error: cannot apply '-' to Result and Result")
}

func TestInterp_Binary_IntDivByZeroResult_PlusOne_Panics(t *testing.T) {
	evalPanicExactly(t, `
let x = parse_int("x")
x + 1
`, "runtime error: cannot apply '+' to Result and Int")
}

func TestInterp_Binary_EqualityAcrossTypes_IsFalseNotPanic(t *testing.T) {
	for src, want := range map[string]bool{`1 == "1"`: false, `1 != 1.0`: true, `nil == 0`: false} {
		v, err := NewInterpreter().EvalSourceRaw(src)
		assert.NoError(t, err, src)
		assert.Equal(t, &BoolVal{V: want}, v.LastValue, src)
	}
}

func TestInterp_Binary_SameTypeArithmetic_Unchanged(t *testing.T) {
	assert.Equal(t, int64(3), evalInt(t, `1 + 2`))
	assert.Equal(t, "ab", evalString(t, `"a" + "b"`))
	assert.Equal(t, true, evalBool(t, `"a" < "b"`))
}
