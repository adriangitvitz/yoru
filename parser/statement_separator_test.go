package parser

import (
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseErrors(t *testing.T, input string) []string {
	t.Helper()
	p := New(lexer.New(input))
	p.ParseProgram()
	return p.Errors()
}

func TestParser_ReturnFollowedByExpressionOnSameLine_IsError(t *testing.T) {
	errs := parseErrors(t, "fn receipt(label: String, cents: Int) -> String {\n  return label + \": \" to_string(cents)\n}")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got IDENT instead (line 2, col 23)", errs[0])
}

func TestParser_TwoExpressionsOnOneLine_InFunctionBody_IsError(t *testing.T) {
	errs := parseErrors(t, "fn c() -> Int {\n  1 2\n}")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got INT_LIT instead (line 2, col 5)", errs[0])
}

func TestParser_LetFollowedByExpressionOnSameLine_IsError(t *testing.T) {
	errs := parseErrors(t, "fn c() {\n  let q = 1 2\n}")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got INT_LIT instead (line 2, col 13)", errs[0])
}

func TestParser_TwoStatementsOnOneLine_TopLevel_IsError(t *testing.T) {
	errs := parseErrors(t, "let a = 1 let b = 2")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got LET instead (line 1, col 11)", errs[0])
}

func TestParser_TwoStatementsOnOneLine_InLambdaBody_IsError(t *testing.T) {
	errs := parseErrors(t, "let f = fn(x: Int) -> Int {\n  x x\n}")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got IDENT instead (line 2, col 5)", errs[0])
}

func TestParser_TwoDeclarationsOnOneLine_IsError(t *testing.T) {
	errs := parseErrors(t, "fn a() { 1 } fn b() { 2 }")
	require.Len(t, errs, 1)
	assert.Equal(t, "expected newline or ';' between statements, got FN instead (line 1, col 14)", errs[0])
}

func TestParser_SemicolonSeparatesStatementsOnOneLine(t *testing.T) {
	prog := parseProgramNoErrors(t, "fn c() -> Int {\n  let a = 1; let b = 2; a + b\n}")
	fn := findFnDecl(t, prog, "c")
	assert.Len(t, fn.Body.Statements, 3)
}

func TestParser_ExpressionContinuedOnNextLineAfterOperator_IsOneStatement(t *testing.T) {
	prog := parseProgramNoErrors(t, "fn c() -> Int {\n  1 +\n    2\n}")
	fn := findFnDecl(t, prog, "c")
	assert.Len(t, fn.Body.Statements, 1)
}

func TestParser_StatementFollowedByClosingBraceOnSameLine_IsAllowed(t *testing.T) {
	prog := parseProgramNoErrors(t, "fn c() -> Int { let a = 1; a }")
	fn := findFnDecl(t, prog, "c")
	assert.Len(t, fn.Body.Statements, 2)
}

func TestParser_StatementsOnSeparateLines_NeedNoSemicolon(t *testing.T) {
	prog := parseProgramNoErrors(t, "fn c() -> Int {\n  let a = 1\n  a\n}")
	fn := findFnDecl(t, prog, "c")
	assert.Len(t, fn.Body.Statements, 2)
}
