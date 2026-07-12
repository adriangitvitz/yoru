package agent

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Step F: MockLLMClient — Tests 1-3
// ---------------------------------------------------------------------------

func TestMockClient_ReturnsScriptedResponse(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "hello"}},
		StopReason: "end_turn",
	})

	resp, err := client.Complete(CompletionRequest{Model: "test"})
	require.NoError(t, err)
	assert.Equal(t, "hello", resp.Content[0].Text)
}

func TestMockClient_RecordsRequests(t *testing.T) {
	client := NewMockClient(
		CompletionResponse{Content: []ContentBlock{{Type: "text", Text: "a"}}, StopReason: "end_turn"},
		CompletionResponse{Content: []ContentBlock{{Type: "text", Text: "b"}}, StopReason: "end_turn"},
	)

	_, _ = client.Complete(CompletionRequest{Model: "m1"})
	_, _ = client.Complete(CompletionRequest{Model: "m2"})

	require.Len(t, client.Requests, 2)
	assert.Equal(t, "m1", client.Requests[0].Model)
	assert.Equal(t, "m2", client.Requests[1].Model)
}

func TestMockClient_ExhaustedResponsesError(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "once"}},
		StopReason: "end_turn",
	})

	_, err := client.Complete(CompletionRequest{})
	require.NoError(t, err)

	_, err = client.Complete(CompletionRequest{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exhausted")
}

// ---------------------------------------------------------------------------
// Step G: Agent Loop No Tools — Tests 4-8
// ---------------------------------------------------------------------------

func TestAgent_SingleTurnNoTools(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "42"}},
		StopReason: "end_turn",
	})
	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, nil)

	result, err := ag.Run("What is 6*7?")
	require.NoError(t, err)
	assert.Equal(t, "42", result)
}

func TestAgent_UsesSystemPrompt(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "ok"}},
		StopReason: "end_turn",
	})
	ag := NewAgent(AgentConfig{
		Model:  "test",
		System: "You are a helpful assistant.",
	}, client, nil)

	_, err := ag.Run("hello")
	require.NoError(t, err)
	assert.Equal(t, "You are a helpful assistant.", client.Requests[0].System)
}

func TestAgent_MaxTurnsRespected(t *testing.T) {
	// Every response asks for tool use, but there are no tools — loop will exhaust turns
	responses := make([]CompletionResponse, 3)
	for i := range responses {
		responses[i] = CompletionResponse{
			Content: []ContentBlock{{
				Type:      "tool_use",
				ToolUseID: fmt.Sprintf("call_%d", i),
				ToolName:  "noop",
				Input:     "{}",
			}},
			StopReason: "tool_use",
		}
	}
	client := NewMockClient(responses...)
	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 3}, client, nil)

	_, err := ag.Run("do something")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max_turns")
}

func TestAgent_EmptyResponseHandled(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{},
		StopReason: "end_turn",
	})
	ag := NewAgent(AgentConfig{Model: "test"}, client, nil)

	result, err := ag.Run("hello")
	require.NoError(t, err)
	assert.Equal(t, "", result)
}

func TestAgent_TokenBudgetPassedToClient(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "done"}},
		StopReason: "end_turn",
	})
	ag := NewAgent(AgentConfig{
		Model:        "test",
		BudgetTokens: 2048,
	}, client, nil)

	_, err := ag.Run("test")
	require.NoError(t, err)
	assert.Equal(t, 2048, client.Requests[0].MaxTokens)
}

// ---------------------------------------------------------------------------
// Step H: Agent Loop With Tools — Tests 9-15
// ---------------------------------------------------------------------------

func TestAgent_SingleToolCall(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "add", Description: "Add"}, func(args json.RawMessage) (string, error) {
		var a struct{ A, B int }
		_ = json.Unmarshal(args, &a)
		return fmt.Sprintf("%d", a.A+a.B), nil
	})

	client := NewMockClient(
		// Turn 1: LLM calls tool
		CompletionResponse{
			Content: []ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "call_1",
				ToolName:  "add",
				Input:     `{"a":3,"b":4}`,
			}},
			StopReason: "tool_use",
		},
		// Turn 2: LLM returns final answer
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "The answer is 7"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	result, err := ag.Run("What is 3+4?")
	require.NoError(t, err)
	assert.Equal(t, "The answer is 7", result)
}

func TestAgent_ToolResultAddedToHistory(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "echo", Description: "Echo"}, func(args json.RawMessage) (string, error) {
		return "echoed", nil
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type: "tool_use", ToolUseID: "c1", ToolName: "echo", Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	_, err := ag.Run("test")
	require.NoError(t, err)

	// Second request should have tool_result in messages
	req2 := client.Requests[1]
	var hasToolResult bool
	for _, msg := range req2.Messages {
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				hasToolResult = true
				assert.Equal(t, "echoed", block.Content)
			}
		}
	}
	assert.True(t, hasToolResult, "tool_result should be in messages")
}

func TestAgent_MultipleToolCallsInOneTurn(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "a", Description: "A"}, func(args json.RawMessage) (string, error) {
		return "resultA", nil
	})
	_ = reg.Register(&tool.ToolSchema{Name: "b", Description: "B"}, func(args json.RawMessage) (string, error) {
		return "resultB", nil
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{
				{Type: "tool_use", ToolUseID: "c1", ToolName: "a", Input: `{}`},
				{Type: "tool_use", ToolUseID: "c2", ToolName: "b", Input: `{}`},
			},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "both done"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	result, err := ag.Run("do both")
	require.NoError(t, err)
	assert.Equal(t, "both done", result)

	// Check both tool results were sent back
	req2 := client.Requests[1]
	var toolResultCount int
	for _, msg := range req2.Messages {
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				toolResultCount++
			}
		}
	}
	assert.Equal(t, 2, toolResultCount)
}

func TestAgent_ToolErrorHandled(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "fail", Description: "Fail"}, func(args json.RawMessage) (string, error) {
		return "", fmt.Errorf("database connection lost")
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type: "tool_use", ToolUseID: "c1", ToolName: "fail", Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "tool failed, sorry"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	result, err := ag.Run("try it")
	require.NoError(t, err)
	assert.Equal(t, "tool failed, sorry", result)

	// Check error flag
	req2 := client.Requests[1]
	for _, msg := range req2.Messages {
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				assert.True(t, block.IsError)
				assert.Contains(t, block.Content, "database connection lost")
			}
		}
	}
}

func TestAgent_UnknownToolHandled(t *testing.T) {
	reg := tool.NewRegistry() // no tools registered

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type: "tool_use", ToolUseID: "c1", ToolName: "ghost", Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "no such tool"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	result, err := ag.Run("call ghost")
	require.NoError(t, err)
	assert.Equal(t, "no such tool", result)

	// Error should include tool name
	req2 := client.Requests[1]
	for _, msg := range req2.Messages {
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				assert.True(t, block.IsError)
				assert.Contains(t, block.Content, "ghost")
			}
		}
	}
}

func TestAgent_ToolCallsThenEndTurn(t *testing.T) {
	reg := tool.NewRegistry()
	callCount := 0
	_ = reg.Register(&tool.ToolSchema{Name: "inc", Description: "Increment"}, func(args json.RawMessage) (string, error) {
		callCount++
		return fmt.Sprintf("%d", callCount), nil
	})

	client := NewMockClient(
		// Turn 1: call tool
		CompletionResponse{
			Content: []ContentBlock{{
				Type: "tool_use", ToolUseID: "c1", ToolName: "inc", Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		// Turn 2: call tool again
		CompletionResponse{
			Content: []ContentBlock{{
				Type: "tool_use", ToolUseID: "c2", ToolName: "inc", Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		// Turn 3: final answer
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "called twice"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 10}, client, reg)
	result, err := ag.Run("increment twice")
	require.NoError(t, err)
	assert.Equal(t, "called twice", result)
	assert.Equal(t, 2, callCount)
}

func TestAgent_ConcurrentAgents(t *testing.T) {
	var wg sync.WaitGroup
	results := make([]string, 3)
	errors := make([]error, 3)

	for i := range 3 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			client := NewMockClient(CompletionResponse{
				Content:    []ContentBlock{{Type: "text", Text: fmt.Sprintf("agent_%d", idx)}},
				StopReason: "end_turn",
			})
			ag := NewAgent(AgentConfig{Model: "test"}, client, nil)
			results[idx], errors[idx] = ag.Run("hello")
		}(i)
	}

	wg.Wait()
	for i := range 3 {
		require.NoError(t, errors[i])
		assert.Equal(t, fmt.Sprintf("agent_%d", i), results[i])
	}
}

// ---------------------------------------------------------------------------
// Step J: Anthropic Integration — Tests 19-20
// ---------------------------------------------------------------------------

func TestAgent_Integration_SimpleQuestion(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	client := NewAnthropicClient()

	// Quick smoke test: if API key isn't set, the SDK will fail with an auth error
	ag := NewAgent(AgentConfig{
		Model:        "claude-haiku-4-5-20251001",
		System:       "Answer concisely in one word or number.",
		MaxTurns:     1,
		BudgetTokens: 64,
	}, client, nil)

	result, err := ag.Run("What is 2+2? Reply with just the number.")
	if err != nil {
		t.Skipf("skipping: API error (likely no ANTHROPIC_API_KEY): %v", err)
	}
	assert.Contains(t, result, "4")
}

func TestAgent_Integration_WithTool(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	reg := tool.NewRegistry()
	schema := &tool.ToolSchema{
		Name:        "add",
		Description: "Add two integers and return the sum",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"a": {Type: "integer", Description: "First number"},
				"b": {Type: "integer", Description: "Second number"},
			},
			Required: []string{"a", "b"},
		},
	}
	_ = reg.Register(schema, func(args json.RawMessage) (string, error) {
		var a struct{ A, B int }
		_ = json.Unmarshal(args, &a)
		return fmt.Sprintf("%d", a.A+a.B), nil
	})

	client := NewAnthropicClient()
	ag := NewAgent(AgentConfig{
		Model:        "claude-haiku-4-5-20251001",
		System:       "Use the add tool to answer. Reply with just the number.",
		Tools:        []*tool.ToolSchema{schema},
		MaxTurns:     5,
		BudgetTokens: 256,
	}, client, reg)

	result, err := ag.Run("What is 15+27? Use the add tool.")
	if err != nil {
		t.Skipf("skipping: API error (likely no ANTHROPIC_API_KEY): %v", err)
	}
	assert.Contains(t, result, "42")
}

// ---------------------------------------------------------------------------
// Agent output schemas (Tier 4 Pass 3 GAPS.md)
//
// When an AgentConfig declares an output schema, the run loop:
//   1. Augments the system prompt with the schema description so the LLM
//      knows what shape to produce.
//   2. Parses the final text response as JSON and validates against the
//      schema (required fields must be present).
//   3. On invalid output, re-prompts the LLM with the validation error
//      (up to RetryInvalidOutput attempts) before giving up.
//   4. Returns the raw valid JSON text to the caller; downstream wrapping
//      into a typed ObjectVal happens in the interpreter bridge.
// ---------------------------------------------------------------------------

func TestAgent_OutputSchema_ValidJsonReply_Succeeds(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: `{"category":"billing","confidence":0.9}`}},
		StopReason: "end_turn",
	})
	cfg := AgentConfig{
		Model:  "test",
		System: "be brief",
		OutputSchema: &OutputSchema{
			Type: "object",
			Properties: map[string]OutputProperty{
				"category":   {Type: "string"},
				"confidence": {Type: "number"},
			},
			Required: []string{"category", "confidence"},
		},
		RetryInvalidOutput: 2,
	}
	ag := NewAgent(cfg, client, nil)
	out, err := ag.Run("classify")
	require.NoError(t, err)
	assert.Contains(t, out, "billing")
	assert.Len(t, client.Requests, 1, "valid first reply needs no retry")
}

func TestAgent_OutputSchema_InvalidJson_RetriesAndSucceeds(t *testing.T) {
	client := NewMockClient(
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "I think it's billing"}}, // not JSON
			StopReason: "end_turn",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: `{"category":"billing","confidence":0.9}`}},
			StopReason: "end_turn",
		},
	)
	cfg := AgentConfig{
		Model:  "test",
		System: "be brief",
		OutputSchema: &OutputSchema{
			Type:       "object",
			Properties: map[string]OutputProperty{"category": {Type: "string"}, "confidence": {Type: "number"}},
			Required:   []string{"category", "confidence"},
		},
		RetryInvalidOutput: 3,
	}
	ag := NewAgent(cfg, client, nil)
	out, err := ag.Run("classify")
	require.NoError(t, err)
	assert.Contains(t, out, "billing")
	assert.Len(t, client.Requests, 2, "second call after invalid first")
}

func TestAgent_OutputSchema_MissingField_RetriesAndSucceeds(t *testing.T) {
	client := NewMockClient(
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: `{"category":"billing"}`}}, // missing confidence
			StopReason: "end_turn",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: `{"category":"billing","confidence":0.7}`}},
			StopReason: "end_turn",
		},
	)
	cfg := AgentConfig{
		Model:  "test",
		System: "x",
		OutputSchema: &OutputSchema{
			Type:       "object",
			Properties: map[string]OutputProperty{"category": {Type: "string"}, "confidence": {Type: "number"}},
			Required:   []string{"category", "confidence"},
		},
		RetryInvalidOutput: 3,
	}
	ag := NewAgent(cfg, client, nil)
	_, err := ag.Run("classify")
	require.NoError(t, err)
	assert.Len(t, client.Requests, 2)
}

func TestAgent_OutputSchema_ExhaustsRetries_ReturnsErr(t *testing.T) {
	// Three invalid replies, retry limit 2 → after the 2nd retry we give up.
	// (Initial attempt + 2 retries = 3 calls total.)
	client := NewMockClient(
		CompletionResponse{Content: []ContentBlock{{Type: "text", Text: "nope"}}, StopReason: "end_turn"},
		CompletionResponse{Content: []ContentBlock{{Type: "text", Text: "still nope"}}, StopReason: "end_turn"},
		CompletionResponse{Content: []ContentBlock{{Type: "text", Text: "never"}}, StopReason: "end_turn"},
	)
	cfg := AgentConfig{
		Model:  "test",
		System: "x",
		OutputSchema: &OutputSchema{
			Type:       "object",
			Properties: map[string]OutputProperty{"x": {Type: "string"}},
			Required:   []string{"x"},
		},
		RetryInvalidOutput: 2,
	}
	ag := NewAgent(cfg, client, nil)
	_, err := ag.Run("classify")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "agent_output_invalid")
	assert.Len(t, client.Requests, 3, "1 initial + 2 retries")
}

func TestAgent_OutputSchema_NoSchema_PassesThroughUnchanged(t *testing.T) {
	// Back-compat: an agent without OutputSchema returns the raw text from
	// the model, no validation, no wrapping. Existing tests already cover
	// this; this one is the explicit assertion of the contract.
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "free-form response"}},
		StopReason: "end_turn",
	})
	ag := NewAgent(AgentConfig{Model: "test", System: "x"}, client, nil)
	out, err := ag.Run("anything")
	require.NoError(t, err)
	assert.Equal(t, "free-form response", out)
}

func TestAgent_OutputSchema_SystemPromptAugmented(t *testing.T) {
	// When OutputSchema is set, the LLM should see schema guidance in the
	// system message — otherwise it has no way to know what shape to
	// produce. Implementation detail: we append a serialized hint.
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: `{"x":"v"}`}},
		StopReason: "end_turn",
	})
	cfg := AgentConfig{
		Model:  "test",
		System: "be brief",
		OutputSchema: &OutputSchema{
			Type:       "object",
			Properties: map[string]OutputProperty{"x": {Type: "string"}},
			Required:   []string{"x"},
		},
	}
	ag := NewAgent(cfg, client, nil)
	_, _ = ag.Run("x")
	require.Len(t, client.Requests, 1)
	systemPrompt := client.Requests[0].System
	assert.Contains(t, systemPrompt, "be brief", "user-supplied system text retained")
	assert.Contains(t, systemPrompt, "JSON", "schema instruction injected")
	assert.Contains(t, systemPrompt, `"x"`, "field names appear in the augmented prompt")
}

// Extracts JSON from a possibly fenced markdown response — sometimes
// providers wrap JSON in ```json``` fences. The validator should tolerate that.
func TestAgent_OutputSchema_AcceptsFencedJson(t *testing.T) {
	client := NewMockClient(CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: "Sure! ```json\n{\"x\":\"v\"}\n```\nDone."}},
		StopReason: "end_turn",
	})
	cfg := AgentConfig{
		Model: "test", System: "x",
		OutputSchema: &OutputSchema{
			Type:       "object",
			Properties: map[string]OutputProperty{"x": {Type: "string"}},
			Required:   []string{"x"},
		},
	}
	ag := NewAgent(cfg, client, nil)
	out, err := ag.Run("x")
	require.NoError(t, err)
	// The stripped JSON is what we want — the validator strips the prose
	// wrapper so the downstream typed-output construction gets clean JSON.
	assert.Contains(t, out, `"x"`)
}

// ---------------------------------------------------------------------------
// Session 31 — ApprovalGate hook in processToolCalls
// ---------------------------------------------------------------------------

func TestAgentLoop_GatedTool_ApproveProceeds(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "refund", Description: "issue"}, func(args json.RawMessage) (string, error) {
		return "refunded", nil
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "call_1",
				ToolName:  "refund",
				Input:     `{"amount":750}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "refund issued"}},
			StopReason: "end_turn",
		},
	)

	var gateCalls int
	cfg := AgentConfig{Model: "test", MaxTurns: 5}
	cfg.ApprovalGate = func(req ApprovalRequest) ApprovalDecision {
		gateCalls++
		assert.Equal(t, "refund", req.ToolName)
		assert.Equal(t, "call_1", req.ToolUseID)
		return ApprovalDecision{Allow: true}
	}

	ag := NewAgent(cfg, client, reg)
	result, err := ag.Run("refund order 42")
	require.NoError(t, err)
	assert.Equal(t, 1, gateCalls, "gate consulted once per tool call")
	assert.Equal(t, "refund issued", result)
}

func TestAgentLoop_GatedTool_DenyReturnsErrorBlock(t *testing.T) {
	reg := tool.NewRegistry()
	var toolCalls int
	_ = reg.Register(&tool.ToolSchema{Name: "refund", Description: "issue"}, func(args json.RawMessage) (string, error) {
		toolCalls++
		return "refunded", nil
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "call_1",
				ToolName:  "refund",
				Input:     `{"amount":750}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "denied per policy"}},
			StopReason: "end_turn",
		},
	)

	cfg := AgentConfig{Model: "test", MaxTurns: 5}
	cfg.ApprovalGate = func(req ApprovalRequest) ApprovalDecision {
		return ApprovalDecision{Allow: false, Reason: "amount over limit"}
	}

	ag := NewAgent(cfg, client, reg)
	_, err := ag.Run("refund order 42")
	require.NoError(t, err)

	assert.Equal(t, 0, toolCalls, "tool must NOT run when gate denies")

	// Inspect the conversation: the user message after the tool_use must
	// be a tool_result block with IsError=true mentioning the deny reason.
	require.GreaterOrEqual(t, len(client.Requests), 2, "should have at least 2 LLM requests")
	lastReq := client.Requests[len(client.Requests)-1]
	require.GreaterOrEqual(t, len(lastReq.Messages), 3, "messages should include user prompt + assistant tool_use + tool_result")
	toolResultMsg := lastReq.Messages[len(lastReq.Messages)-1]
	require.Equal(t, "user", toolResultMsg.Role)
	require.NotEmpty(t, toolResultMsg.Content)
	block := toolResultMsg.Content[0]
	assert.Equal(t, "tool_result", block.Type)
	assert.True(t, block.IsError, "denied tool_result must have IsError=true")
	assert.Contains(t, block.Content, "amount over limit")
}

func TestAgentLoop_NoGate_BackCompat(t *testing.T) {
	// ApprovalGate nil → behavior identical to pre-Session-31. Tool runs
	// directly; conversation history matches the existing test fixture.
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "echo", Description: "Echo"}, func(args json.RawMessage) (string, error) {
		return "echoed", nil
	})

	client := NewMockClient(
		CompletionResponse{
			Content: []ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "call_1",
				ToolName:  "echo",
				Input:     `{}`,
			}},
			StopReason: "tool_use",
		},
		CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)

	ag := NewAgent(AgentConfig{Model: "test", MaxTurns: 5}, client, reg)
	result, err := ag.Run("echo please")
	require.NoError(t, err)
	assert.Equal(t, "done", result)
}
