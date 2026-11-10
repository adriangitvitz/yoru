package agent

import (
	"testing"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func scriptTools(names ...string) []*tool.ToolSchema {
	out := make([]*tool.ToolSchema, len(names))
	for i, n := range names {
		out[i] = &tool.ToolSchema{Name: n}
	}
	return out
}

func TestScriptedClient_CallThenReply(t *testing.T) {
	c := NewScriptedClient("Researcher", []ScriptStep{
		{Call: "Fetch", Args: `{"url":"u"}`},
		{Reply: "done"},
	})

	first, err := c.Complete(CompletionRequest{Tools: scriptTools("Fetch")})
	require.NoError(t, err)
	assert.Equal(t, "tool_use", first.StopReason)
	require.Len(t, first.Content, 1)
	assert.Equal(t, "Fetch", first.Content[0].ToolName)
	assert.Equal(t, `{"url":"u"}`, first.Content[0].Input)
	assert.Equal(t, "script-1", first.Content[0].ToolUseID)

	second, err := c.Complete(CompletionRequest{Tools: scriptTools("Fetch")})
	require.NoError(t, err)
	assert.Equal(t, "end_turn", second.StopReason)
	assert.Equal(t, "done", second.Content[0].Text)
}

func TestScriptedClient_Exhausted(t *testing.T) {
	c := NewScriptedClient("Researcher", []ScriptStep{{Call: "Fetch", Args: `{}`}, {Call: "Fetch", Args: `{}`}})
	_, _ = c.Complete(CompletionRequest{Tools: scriptTools("Fetch")})
	_, _ = c.Complete(CompletionRequest{Tools: scriptTools("Fetch")})

	_, err := c.Complete(CompletionRequest{Tools: scriptTools("Fetch")})

	require.Error(t, err)
	assert.Equal(t, "script exhausted after 2 steps", err.Error())
}

func TestScriptedClient_UnknownTool(t *testing.T) {
	c := NewScriptedClient("Researcher", []ScriptStep{{Call: "Delete", Args: `{}`}})

	_, err := c.Complete(CompletionRequest{Tools: scriptTools("Fetch", "Send")})

	require.Error(t, err)
	assert.Equal(t, "script step 1: agent 'Researcher' has no tool 'Delete'", err.Error())
}

func TestScriptedClient_DrivesTheAgentLoop(t *testing.T) {
	calls := 0
	c := NewScriptedClient("A", []ScriptStep{{Call: "Ping", Args: `{"n":1}`}, {Reply: "pong received"}})
	ag := NewAgent(AgentConfig{Model: "m", Tools: scriptTools("Ping")}, c, pingRegistry(&calls))

	reply, err := ag.Run("go")

	require.NoError(t, err)
	assert.Equal(t, "pong received", reply)
	assert.Equal(t, 1, calls)
}
