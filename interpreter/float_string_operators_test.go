package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInterp_FloatModulo(t *testing.T) {
	assert.Equal(t, 1.5, evalFloat(t, `7.5 % 2.0`))
}

func TestInterp_FloatModuloByZero_IsARuntimeError(t *testing.T) {
	evalPanicExactly(t, "let b = 0.0\n7.5 % b", "runtime error: float modulo by zero")
}

func TestInterp_FloatLessOrEqual(t *testing.T) {
	assert.True(t, evalBool(t, `2.5 <= 2.5`))
	assert.False(t, evalBool(t, `2.6 <= 2.5`))
}

func TestInterp_FloatGreaterOrEqual(t *testing.T) {
	assert.True(t, evalBool(t, `2.5 >= 2.5`))
	assert.False(t, evalBool(t, `2.4 >= 2.5`))
}

func TestInterp_StringOrdering_IsLexicographic(t *testing.T) {
	assert.True(t, evalBool(t, `"apple" < "banana"`))
	assert.True(t, evalBool(t, `"b" > "a"`))
	assert.True(t, evalBool(t, `"a" <= "a"`))
	assert.False(t, evalBool(t, `"a" >= "b"`))
}
