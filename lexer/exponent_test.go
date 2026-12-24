package lexer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLexer_ExponentLiteral_ProducesFLOATLIT(t *testing.T) {
	for _, src := range []string{"1.0e6", "1e3", "2.5E-3", "7e+2"} {
		tokens := CollectAll(New(src))
		require.Len(t, tokens, 2, src)
		assert.Equal(t, FLOAT_LIT, tokens[0].Type, src)
		assert.Equal(t, src, tokens[0].Literal)
	}
}

func TestLexer_ExponentWithoutDigits_IsNotConsumed(t *testing.T) {
	tokens := CollectAll(New("1e"))
	require.Len(t, tokens, 3)
	assert.Equal(t, INT_LIT, tokens[0].Type)
	assert.Equal(t, IDENT, tokens[1].Type)
	assert.Equal(t, "e", tokens[1].Literal)
}

func TestLexer_IntFollowedByIdentStartingWithE_Unchanged(t *testing.T) {
	tokens := CollectAll(New("3 else"))
	assert.Equal(t, INT_LIT, tokens[0].Type)
	assert.Equal(t, ELSE, tokens[1].Type)
}

func TestLexer_HexLiteral_ProducesINTLIT(t *testing.T) {
	tokens := CollectAll(New("0xFF"))
	require.Len(t, tokens, 2)
	assert.Equal(t, INT_LIT, tokens[0].Type)
	assert.Equal(t, "0xFF", tokens[0].Literal)
}
