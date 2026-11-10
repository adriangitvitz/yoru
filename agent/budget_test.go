package agent

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pingRegistry(calls *int) *tool.Registry {
	reg := tool.NewRegistry()
	_ = reg.Register(&tool.ToolSchema{Name: "Ping", Description: "ping"}, func(json.RawMessage) (string, error) {
		*calls++
		return "pong", nil
	})
	return reg
}

func toolTurn(id, input string, in, out int) CompletionResponse {
	return CompletionResponse{
		Content:    []ContentBlock{{Type: "tool_use", ToolUseID: id, ToolName: "Ping", Input: input}},
		StopReason: "tool_use",
		Usage:      TokenUsage{InputTokens: in, OutputTokens: out},
	}
}

func textTurn(text string, in, out int) CompletionResponse {
	return CompletionResponse{
		Content:    []ContentBlock{{Type: "text", Text: text}},
		StopReason: "end_turn",
		Usage:      TokenUsage{InputTokens: in, OutputTokens: out},
	}
}

func budgetExceeded(t *testing.T, err error) *BudgetExceededError {
	t.Helper()
	var be *BudgetExceededError
	require.True(t, errors.As(err, &be), "expected BudgetExceededError, got %v", err)
	return be
}

func TestBudget_TokenCap_StopsAfterTheCompletionThatCrossesIt(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{"n":1}`, 400, 200), toolTurn("c2", `{"n":2}`, 400, 200), textTurn("done", 10, 10))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1000}}, client, pingRegistry(&calls))

	_, err := ag.Run("go")

	be := budgetExceeded(t, err)
	assert.Equal(t, "tokens", be.Dimension)
	assert.Equal(t, float64(1000), be.Limit)
	assert.Equal(t, float64(1200), be.Spent)
	assert.Equal(t, "budget exceeded: tokens spent 1200 of 1000", err.Error())
	assert.Len(t, client.Requests, 2, "no LLM call after the cap is crossed")
	assert.Equal(t, 1, calls, "the tool requested in the completion that crossed the cap does not run")
}

func TestBudget_TokenCap_UnderTheCap_Completes(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{}`, 100, 50), textTurn("done", 100, 50))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1000}}, client, pingRegistry(&calls))

	reply, err := ag.Run("go")

	require.NoError(t, err)
	assert.Equal(t, "done", reply)
}

func TestBudget_ToolCallCap_TheExtraCallDoesNotRun(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{"n":1}`, 1, 1), toolTurn("c2", `{"n":2}`, 1, 1), toolTurn("c3", `{"n":3}`, 1, 1), textTurn("done", 1, 1))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{ToolCalls: 2}}, client, pingRegistry(&calls))

	_, err := ag.Run("go")

	be := budgetExceeded(t, err)
	assert.Equal(t, "tool_calls", be.Dimension)
	assert.Equal(t, "budget exceeded: tool_calls spent 3 of 2", err.Error())
	assert.Equal(t, 2, calls)
}

func TestBudget_WallCap_IsCheckedBeforeEachStep(t *testing.T) {
	calls := 0
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	client := &advancingClient{inner: NewMockClient(toolTurn("c1", `{}`, 1, 1), textTurn("done", 1, 1)), advance: func() { now = now.Add(2 * time.Minute) }}
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Wall: time.Minute, Clock: clock}}, client, pingRegistry(&calls))

	_, err := ag.Run("go")

	be := budgetExceeded(t, err)
	assert.Equal(t, "wall", be.Dimension)
	assert.Equal(t, 0, calls, "the tool call after the wall cap is crossed does not run")
}

type advancingClient struct {
	inner   *MockLLMClient
	advance func()
}

func (a *advancingClient) Complete(req CompletionRequest) (CompletionResponse, error) {
	defer a.advance()
	return a.inner.Complete(req)
}

func TestBudget_USDCap_UsesPerTokenPrices(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{}`, 1000, 1000), textTurn("done", 1000, 1000))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{USD: 0.015, PriceInput: 0.000002, PriceOutput: 0.000008}}, client, pingRegistry(&calls))

	_, err := ag.Run("go")

	be := budgetExceeded(t, err)
	assert.Equal(t, "usd", be.Dimension)
	assert.InDelta(t, 0.015, be.Limit, 1e-12)
	assert.InDelta(t, 0.02, be.Spent, 1e-12)
}

func TestBudget_ChatScope_ResetsEachRun(t *testing.T) {
	calls := 0
	client := NewMockClient(textTurn("a", 600, 0), textTurn("b", 600, 0))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1000, Scope: "chat"}}, client, pingRegistry(&calls))

	_, err1 := ag.Run("one")
	_, err2 := ag.Run("two")

	assert.NoError(t, err1)
	assert.NoError(t, err2)
}

func TestBudget_InstanceScope_AccumulatesAcrossRuns(t *testing.T) {
	calls := 0
	client := NewMockClient(textTurn("a", 600, 0), textTurn("b", 600, 0))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1000, Scope: "instance"}}, client, pingRegistry(&calls))

	_, err1 := ag.Run("one")
	_, err2 := ag.Run("two")

	assert.NoError(t, err1)
	assert.Equal(t, "tokens", budgetExceeded(t, err2).Dimension)
}

func TestBudget_SharedUsage_IsChargedByEveryAgent(t *testing.T) {
	shared := &BudgetUsage{}
	calls := 0
	a := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1500, Scope: "instance", Usage: shared}}, NewMockClient(textTurn("a", 1000, 0)), pingRegistry(&calls))
	b := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 1500, Scope: "instance", Usage: shared}}, NewMockClient(textTurn("b", 800, 0)), pingRegistry(&calls))

	_, err1 := a.Run("one")
	_, err2 := b.Run("two")

	assert.NoError(t, err1)
	assert.Equal(t, float64(1800), budgetExceeded(t, err2).Spent)
}

func TestLoop_IdenticalCallRepeated_EndsTheChat(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{"url":"u"}`, 1, 1), toolTurn("c2", `{"url":"u"}`, 1, 1), toolTurn("c3", `{"url": "u"}`, 1, 1), textTurn("done", 1, 1))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{RepeatLimit: 3}}, client, pingRegistry(&calls))

	_, err := ag.Run("go")

	var le *LoopDetectedError
	require.True(t, errors.As(err, &le), "got %v", err)
	assert.Equal(t, "tool 'Ping' called 3 times with identical arguments", err.Error())
	assert.Equal(t, 2, calls, "the repeated call is refused before it runs; whitespace in JSON does not hide it")
}

func TestLoop_DifferentArguments_AreNotALoop(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{"url":"a"}`, 1, 1), toolTurn("c2", `{"url":"b"}`, 1, 1), toolTurn("c3", `{"url":"c"}`, 1, 1), textTurn("done", 1, 1))
	ag := NewAgent(AgentConfig{Model: "m", Budget: &Budget{RepeatLimit: 3}}, client, pingRegistry(&calls))

	reply, err := ag.Run("go")

	require.NoError(t, err)
	assert.Equal(t, "done", reply)
	assert.Equal(t, 3, calls)
}

func TestBudget_NoBudget_BehavesAsBefore(t *testing.T) {
	calls := 0
	client := NewMockClient(toolTurn("c1", `{}`, 100000, 100000), textTurn("done", 100000, 100000))
	ag := NewAgent(AgentConfig{Model: "m"}, client, pingRegistry(&calls))

	reply, err := ag.Run("go")

	require.NoError(t, err)
	assert.Equal(t, "done", reply)
}

func TestBudget_MeshBudget_IsCheckedAlongsideTheAgentsOwn(t *testing.T) {
	shared := &Budget{Tokens: 1500, Scope: "instance", Usage: &BudgetUsage{}}
	calls := 0
	a := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 5000}, MeshBudget: shared}, NewMockClient(textTurn("a", 1000, 0)), pingRegistry(&calls))
	b := NewAgent(AgentConfig{Model: "m", Budget: &Budget{Tokens: 5000}, MeshBudget: shared}, NewMockClient(textTurn("b", 800, 0)), pingRegistry(&calls))

	_, err1 := a.Run("one")
	_, err2 := b.Run("two")

	assert.NoError(t, err1)
	be := budgetExceeded(t, err2)
	assert.Equal(t, float64(1500), be.Limit, "the mesh cap, not the agent's own 5000")
}
