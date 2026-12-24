package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuiltin_ParseInt_ValidReturnsOk(t *testing.T) {
	assert.Equal(t, "Result.Ok(value: 42)", evalRawLast(t, `parse_int("42")`).Inspect())
}

func TestBuiltin_ParseInt_InvalidReturnsErrParseFailed(t *testing.T) {
	assert.Equal(t,
		`Result.Err(error: Error { kind: parse_failed, message: cannot convert "3.14" to Int })`,
		evalRawLast(t, `parse_int("3.14")`).Inspect())
}

func TestBuiltin_ParseFloat_ValidAndInvalid(t *testing.T) {
	assert.Equal(t, "Result.Ok(value: 3.14)", evalRawLast(t, `parse_float("3.14")`).Inspect())
	assert.Equal(t,
		`Result.Err(error: Error { kind: parse_failed, message: cannot convert " 7" to Float })`,
		evalRawLast(t, `parse_float(" 7")`).Inspect())
}

func TestBuiltin_ParseInt_NonString_Panics(t *testing.T) {
	evalPanicExactly(t, `parse_int(4)`, "runtime error: parse_int() argument must be String, got Int")
}

func TestBuiltin_Abs_Float(t *testing.T) {
	assert.Equal(t, &FloatVal{V: 3.5}, evalRawLast(t, `abs(-3.5)`))
}

func TestBuiltin_Abs_MinInt_Overflows(t *testing.T) {
	evalPanicExactly(t, `abs(-9223372036854775807 - 1)`, "runtime error: integer overflow in 'abs'")
}

func TestBuiltin_MinMax_Floats(t *testing.T) {
	assert.Equal(t, &FloatVal{V: 1.5}, evalRawLast(t, `max(1.5, 0.5)`))
	assert.Equal(t, &FloatVal{V: 0.5}, evalRawLast(t, `min(1.5, 0.5)`))
}

func TestBuiltin_MinMax_MixedTypes_Panics(t *testing.T) {
	evalPanicExactly(t, `max(1, 2.5)`, "runtime error: max() requires two Int or two Float arguments, got Int and Float")
	evalPanicExactly(t, `min("a", 1)`, "runtime error: min() requires two Int or two Float arguments, got String and Int")
}

func TestBuiltin_Len_StringCountsCodePoints(t *testing.T) {
	assert.Equal(t, &IntVal{V: 5}, evalRawLast(t, `len("ñandú")`))
}

func TestBuiltin_CharAt_ReturnsCodePoint(t *testing.T) {
	assert.Equal(t, &StringVal{V: "a"}, evalRawLast(t, `char_at("ñandú", 1)`))
	assert.Equal(t, &StringVal{V: "ú"}, evalRawLast(t, `char_at("ñandú", 4)`))
}

func TestBuiltin_CharAt_OutOfRange_Panics(t *testing.T) {
	evalPanicExactly(t, `char_at("ñandú", 5)`, "runtime error: char_at() index 5 out of range for length 5")
	evalPanicExactly(t, `char_at("abc", -1)`, "runtime error: char_at() index -1 out of range for length 3")
}

func TestBuiltin_IndexOf_StringReturnsCodePointIndex(t *testing.T) {
	assert.Equal(t, &IntVal{V: 3}, evalRawLast(t, `index_of("ñandú", "d")`))
	assert.Equal(t, &IntVal{V: -1}, evalRawLast(t, `index_of("ñandú", "z")`))
}

func TestBuiltin_Slice_StringByCodePoints(t *testing.T) {
	assert.Equal(t, &StringVal{V: "an"}, evalRawLast(t, `slice("ñandú", 1, 3)`))
	assert.Equal(t, &StringVal{V: "dú"}, evalRawLast(t, `slice("ñandú", 3)`))
}

func TestBuiltin_Slice_ClampsOutOfRangeBounds(t *testing.T) {
	assert.Equal(t, &StringVal{V: "abc"}, evalRawLast(t, `slice("abc", 0, 9)`))
	assert.Equal(t, "[2, 3]", evalRawLast(t, `slice([1, 2, 3], 1, 9)`).Inspect())
	assert.Equal(t, "[]", evalRawLast(t, `slice([1, 2, 3], 2, 1)`).Inspect())
}

func TestBuiltin_BytesNew_NegativeSize_Panics(t *testing.T) {
	evalPanicExactly(t, `Bytes.new(-1)`, "runtime error: Bytes.new() size must be >= 0, got -1")
}

func TestBuiltin_MinMax_Ints(t *testing.T) {
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, `min(2, 9)`))
	assert.Equal(t, &IntVal{V: 9}, evalRawLast(t, `max(2, 9)`))
	assert.Equal(t, &IntVal{V: -9223372036854775807}, evalRawLast(t, `max(-9223372036854775807, -9223372036854775807 - 1)`))
}

func TestBuiltin_BytesFromHex_Invalid_NamesInputAndPosition(t *testing.T) {
	evalPanicExactly(t, `Bytes.from_hex("0g")`, `runtime error: Bytes.from_hex(): invalid hex string "0g": bad character 'g' at index 1`)
	evalPanicExactly(t, `Bytes.from_hex("abc")`, `runtime error: Bytes.from_hex(): invalid hex string "abc": odd length`)
}
