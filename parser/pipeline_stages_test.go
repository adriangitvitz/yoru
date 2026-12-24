package parser

import (
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/stretchr/testify/assert"
)

func TestParser_Pipeline_UnknownStage_IsSingleError(t *testing.T) {
	errs := parseErrors(t, "pipeline P {\n  source: [1]\n  |> transfrom: fn(x: Int) -> Int { x }\n  |> sink: Collector.collect()\n}")
	assert.Equal(t, []string{"pipeline 'P': unknown stage 'transfrom' (line 3, col 6) — use source, transform, partition, sink, on_error, back_pressure, checkpoint or effect"}, errs)
}

func TestParser_Pipeline_UnexpectedToken_IsError(t *testing.T) {
	errs := parseErrors(t, "pipeline P {\n  source: [1]\n  42\n}")
	assert.Equal(t, []string{"pipeline 'P': unexpected INT_LIT '42' (line 3, col 3)"}, errs)
}

func TestParser_MCP_HTTPTransportPort(t *testing.T) {
	p := New(lexer.New("mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .http(port: 8080)\n}"))
	prog := p.ParseProgram()
	assert.Empty(t, p.Errors())
	decl := prog.Statements[0].(*MCPDecl)
	assert.Equal(t, "http", decl.Transport)
	assert.Equal(t, 8080, decl.Port)
}

func TestParser_MCP_UnknownTransportOption(t *testing.T) {
	errs := parseErrors(t, "mcp S {\n  transport: .http(prot: 8080)\n}")
	assert.Equal(t, []string{"mcp transport: unknown option 'prot' — use port: N"}, errs)
}

func TestParseEvalStep_AcceptsQualifiedImportedTool(t *testing.T) {
	p := New(lexer.New(`call(Calc.Add, a: 2)`))
	prog := p.ParseProgram()
	assert.Empty(t, p.Errors())
	expr := prog.Statements[0].(*ExpressionStatement).Expression
	step, ok := ParseEvalStep(expr)
	assert.True(t, ok)
	assert.Equal(t, "Calc.Add", step.Tool)
	assert.Len(t, step.Args, 1)
}
