package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func armBodyStatement(t *testing.T, src string) Statement {
	t.Helper()
	prog := parseProgramNoErrors(t, src)
	es, ok := prog.Statements[0].(*ExpressionStatement)
	require.True(t, ok)
	m, ok := es.Expression.(*MatchExpression)
	require.True(t, ok)
	block, ok := m.Arms[0].Body.(*BlockExpression)
	require.True(t, ok, "arm body should be a block, got %T", m.Arms[0].Body)
	require.Len(t, block.Statements, 1)
	return block.Statements[0]
}

func TestParser_MatchArmBody_Break(t *testing.T) {
	_, ok := armBodyStatement(t, "match n {\n  1 => break\n  _ => 0\n}").(*BreakStatement)
	assert.True(t, ok)
}

func TestParser_MatchArmBody_Continue(t *testing.T) {
	_, ok := armBodyStatement(t, "match n {\n  1 => continue\n  _ => 0\n}").(*ContinueStatement)
	assert.True(t, ok)
}

func TestParser_MatchArmBody_Return(t *testing.T) {
	ret, ok := armBodyStatement(t, "match n {\n  1 => return 5\n  _ => 0\n}").(*ReturnStatement)
	require.True(t, ok)
	assert.Equal(t, "5", ret.Value.TokenLiteral())
}
