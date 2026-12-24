package interpreter

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func evalPanicExactly(t *testing.T, src string, want string) {
	t.Helper()
	defer func() {
		r := recover()
		require.NotNil(t, r, "expected runtime panic %q", want)
		assert.Equal(t, want, fmt.Sprintf("%v", r))
	}()
	_, _ = NewInterpreter().EvalSourceRaw(src)
}

func TestInterp_ToString_WholeFloatKeepsDecimalPoint(t *testing.T) {
	assert.Equal(t, "5.0", evalString(t, `to_string(5.0)`))
	assert.Equal(t, "-3.0", evalString(t, `to_string(-3.0)`))
	assert.Equal(t, "0.0", evalString(t, `to_string(0.0)`))
}

func TestInterp_ToString_FractionalFloatUnchanged(t *testing.T) {
	assert.Equal(t, "2.5", evalString(t, `to_string(2.50)`))
	assert.Equal(t, "0.30000000000000004", evalString(t, `to_string(0.1 + 0.2)`))
}

func TestInterp_ToString_FloatUnderOneE21_IsPlainDecimal(t *testing.T) {
	assert.Equal(t, "1500000.0", evalString(t, `to_string(1500000.0)`))
	assert.Equal(t, "123456789.5", evalString(t, `to_string(123456789.5)`))
	assert.Equal(t, "100000000000000000000.0", evalString(t, `to_string(100000000000000000000.0)`))
	assert.Equal(t, "0.0001", evalString(t, `to_string(0.0001)`))
}

func TestInterp_ToString_FloatOutsidePlainRange_UsesExponent(t *testing.T) {
	assert.Equal(t, "1e+21", evalString(t, `to_string(1000000000000000000000.0)`))
	assert.Equal(t, "1e-05", evalString(t, `to_string(0.00001)`))
}

func TestInterp_ToString_IntHasNoDecimalPoint(t *testing.T) {
	assert.Equal(t, "5", evalString(t, `to_string(5)`))
}

func TestInterp_Int_ParsesExactDecimalString(t *testing.T) {
	assert.Equal(t, int64(12), evalInt(t, `int("12")`))
	assert.Equal(t, int64(-7), evalInt(t, `int("-7")`))
}

func TestInterp_Int_TrailingGarbage_IsError(t *testing.T) {
	evalPanicExactly(t, `int("12abc")`, `runtime error: cannot convert "12abc" to Int`)
}

func TestInterp_Int_DecimalString_IsError(t *testing.T) {
	evalPanicExactly(t, `int("1.9")`, `runtime error: cannot convert "1.9" to Int`)
}

func TestInterp_Int_SurroundingWhitespace_IsError(t *testing.T) {
	evalPanicExactly(t, `int(" 7")`, `runtime error: cannot convert " 7" to Int`)
}

func TestInterp_Int_OutOfRange_IsError(t *testing.T) {
	evalPanicExactly(t, `int("99999999999999999999")`, `runtime error: cannot convert "99999999999999999999" to Int`)
}

func TestInterp_Float_ParsesExactString(t *testing.T) {
	assert.Equal(t, 1.5, evalFloat(t, `float("1.5")`))
	assert.Equal(t, 3.0, evalFloat(t, `float("3")`))
}

func TestInterp_Float_TrailingGarbage_IsError(t *testing.T) {
	evalPanicExactly(t, `float("1.5kg")`, `runtime error: cannot convert "1.5kg" to Float`)
}

func TestInterp_IntAdditionOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `9223372036854775807 + 1`, `runtime error: integer overflow in '+'`)
}

func TestInterp_IntSubtractionOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `let low = 0 - 9223372036854775807
low - 2`, `runtime error: integer overflow in '-'`)
}

func TestInterp_IntMultiplicationOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `4611686018427387904 * 2`, `runtime error: integer overflow in '*'`)
}

func TestInterp_IntDivisionOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `let low = 0 - 9223372036854775807 - 1
low / (0 - 1)`, `runtime error: integer overflow in '/'`)
}

func TestInterp_IntPlusAssignOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `mut n = 9223372036854775807
n += 1`, `runtime error: integer overflow in '+='`)
}

func TestInterp_IntMinusAssignOverflow_IsError(t *testing.T) {
	evalPanicExactly(t, `mut n = 0 - 9223372036854775807
n -= 2`, `runtime error: integer overflow in '-='`)
}

func TestInterp_IntArithmeticAtTheLimits_DoesNotOverflow(t *testing.T) {
	assert.Equal(t, int64(9223372036854775807), evalInt(t, `9223372036854775806 + 1`))
	assert.Equal(t, int64(-9223372036854775807), evalInt(t, `0 - 9223372036854775807`))
	assert.Equal(t, int64(-9223372036854775807-1), evalInt(t, `(0 - 4611686018427387904) * 2`))
	assert.Equal(t, int64(-3), evalInt(t, `0 - 7 / 2`))
}

func TestInterp_ExponentLiteral_IsFloat(t *testing.T) {
	assert.Equal(t, &FloatVal{V: 1e6}, evalRawLast(t, `1.0e6`))
	assert.Equal(t, &FloatVal{V: 0.0025}, evalRawLast(t, `2.5E-3`))
}

func TestInterp_HexLiteral_IsInt(t *testing.T) {
	assert.Equal(t, &IntVal{V: 255}, evalRawLast(t, `0xff`))
	assert.Equal(t, &IntVal{V: 4096}, evalRawLast(t, `0x1000`))
}
