package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIf_NonBoolCondition_Panics(t *testing.T) {
	evalPanicExactly(t, "if 1 { 2 } else { 3 }", "runtime error: condition of 'if' must be Bool, got Int")
}

func TestIf_NilCondition_Panics(t *testing.T) {
	evalPanicExactly(t, "if nil { 2 } else { 3 }", "runtime error: condition of 'if' must be Bool, got Nil")
}

func TestWhile_NonBoolCondition_Panics(t *testing.T) {
	evalPanicExactly(t, "mut i = 3\nwhile i { i -= 1 }", "runtime error: condition of 'while' must be Bool, got Int")
}

func TestLogical_NonBoolOperand_Panics(t *testing.T) {
	evalPanicExactly(t, "1 && true", "runtime error: operator '&&' requires Bool operands, got Int and Bool")
	evalPanicExactly(t, "false || \"x\"", "runtime error: operator '||' requires Bool operands, got Bool and String")
}

func TestLogical_ShortCircuitSkipsRight(t *testing.T) {
	assert.Equal(t, &BoolVal{V: false}, evalRawLast(t, "false && (1 / 0 == 0)"))
	assert.Equal(t, &BoolVal{V: true}, evalRawLast(t, "true || (1 / 0 == 0)"))
}

func TestNot_NonBool_Panics(t *testing.T) {
	evalPanicExactly(t, "!5", "runtime error: operator '!' requires Bool, got Int")
}

func TestMatchArm_BreakContinueActOnLoop(t *testing.T) {
	src := "mut m = \"\"\nfor n in range(6) {\n  match n {\n    2 => continue\n    4 => break\n    _ => m = m + to_string(n)\n  }\n}\nm"
	assert.Equal(t, &StringVal{V: "013"}, evalRawLast(t, src))
}

func TestMatchArm_ReturnExitsFunction(t *testing.T) {
	src := "fn f(n: Int) -> String {\n  match n {\n    0 => return \"zero\"\n    _ => \"other\"\n  }\n}\nf(0) + \"/\" + f(1)"
	assert.Equal(t, &StringVal{V: "zero/other"}, evalRawLast(t, src))
}
