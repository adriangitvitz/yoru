package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgent_NoLLMClient_ErrorNamesOnlyRealRemedies(t *testing.T) {
	res, err := NewInterpreter().EvalSourceRaw(`
agent Helper {
  model: "m"
  system: "s"
}
let h = spawn Helper()
h.chat("hi")
`)
	require.NoError(t, err)
	assertErrResult(t, res.LastValue, "llm_not_configured")
	msg := res.LastValue.(*EnumVal).Fields["error"].(*ObjectVal).Fields["message"].(*StringVal).V
	assert.Equal(t, "no LLM client configured: set OPENROUTER_API_KEY or ANTHROPIC_API_KEY (embedders: Interpreter.SetLLMClient)", msg)
}

func TestErrorKindRegistry_LLMNotConfigured_DoesNotMentionHandleLLM(t *testing.T) {
	k, ok := ErrorKindLookup("llm_not_configured")
	require.True(t, ok)
	assert.NotContains(t, k.Description, "handle(LLM)")
}
