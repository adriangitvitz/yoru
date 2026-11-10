package agent

import (
	"github.com/adriangitvitz/yoru/tool"
)

// LLMClient abstracts communication with an LLM provider.
type LLMClient interface {
	// Complete sends a completion request and returns the response.
	Complete(req CompletionRequest) (CompletionResponse, error)
}

// CompletionRequest is sent to the LLM.
type CompletionRequest struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []*tool.ToolSchema
	MaxTokens int
}

// Message is a conversation message (user, assistant, or tool result).
type Message struct {
	Role    string         // "user", "assistant"
	Content []ContentBlock // text or tool_use or tool_result blocks
}

// ContentBlock is one piece of content in a message.
type ContentBlock struct {
	Type string // "text", "tool_use", "tool_result"

	// For type="text"
	Text string

	// For type="tool_use"
	ToolUseID string
	ToolName  string
	Input     string // JSON string

	// For type="tool_result"
	ToolResultID string
	Content      string
	IsError      bool
}

// CompletionResponse is returned by the LLM.
type CompletionResponse struct {
	Content    []ContentBlock
	StopReason string // "end_turn", "tool_use", "max_tokens"
	// Usage reports the per-request token cost. Zero values when the
	// provider doesn't report usage. The Run loop accumulates these
	// across turns and exposes the total via Agent.LastUsage.
	Usage TokenUsage
}

// TokenUsage mirrors the {input,output} cost fields most providers
// return. Separate prompt and completion makes it easy to spot
// imbalanced runs (e.g. lots of context vs. lots of generation).
type TokenUsage struct {
	InputTokens  int
	OutputTokens int
}

// AgentConfig configures an agent.
//
// OutputSchema is optional. When set, the run loop:
//   - Augments the system prompt with a "respond in JSON matching this
//     shape" instruction (works with every provider; supersets like
//     OpenAI's `response_format` can be wired in later).
//   - Validates the final text response as JSON against the schema.
//   - Retries up to RetryInvalidOutput times on validation failure,
//     feeding the validator's error back into the conversation.
//   - Returns a stable JSON string (cleaned of any markdown fences)
//     when valid; returns `agent_output_invalid` after retries exhaust.
//
// RefreshTools, when set, is called before each LLM request. If it
// returns a non-nil slice it replaces Tools in that request — the
// hook lets a meta-tool register a new tool mid-conversation and
// have the model see it on the very next turn.
type AgentConfig struct {
	Model              string
	System             string
	Tools              []*tool.ToolSchema
	MaxTurns           int
	MaxTokens          int
	Temperature        float64
	OutputSchema       *OutputSchema
	RetryInvalidOutput int // 0 = use default (2); negative disables retries
	RefreshTools       func() []*tool.ToolSchema
	// ApprovalGate, when non-nil, is consulted before every tool
	// invocation. Deny short-circuits to an error tool_result block —
	// the LLM sees the denial and continues reasoning. The gate is
	// expected to block (with its own timeout) when waiting on a human
	// channel; ChatTimeout is bypassed for the wait portion.
	ApprovalGate func(req ApprovalRequest) ApprovalDecision
	// OnToolEvent, when non-nil, fires per agent-loop event: kind is one
	// of "tool_call" (tool invoked), "tool_denied" (approval denied),
	// "tool_error" (invocation failed), "approval" (decision recorded).
	// Must be non-blocking — it runs on the agent's turn goroutine.
	OnToolEvent func(kind, toolName string)
	Budget      *Budget
	MeshBudget  *Budget
}

// OutputSchema describes the structured response shape an agent must
// produce. Mirrors tool.OutputSchema but kept as a distinct type so the
// agent surface can evolve independently (e.g. streaming, confidence
// metadata) without forcing changes on the tool side.
type OutputSchema struct {
	Type       string                    `json:"type"`
	Properties map[string]OutputProperty `json:"properties"`
	Required   []string                  `json:"required"`
}

// OutputProperty is one field in an OutputSchema.
type OutputProperty struct {
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// Agent is an LLM-backed reasoning loop that can call tools.
type Agent struct {
	Config   AgentConfig
	Client   LLMClient
	Registry *tool.Registry
	// Debug, when true, writes a one-line trace per tool call to
	// stderr. Useful while wiring the loop; off by default.
	Debug bool
	// LastUsage holds the accumulated token usage from the most recent
	// Run call. Zero values when no provider returned usage data.
	LastUsage TokenUsage
	// LastTurns counts how many LLM completion requests the most recent
	// Run made. Together with LastUsage, callers can characterize a run.
	LastTurns int
}

// NewAgent creates a new agent with the given config and client.
func NewAgent(config AgentConfig, client LLMClient, registry *tool.Registry) *Agent {
	return &Agent{
		Config:   config,
		Client:   client,
		Registry: registry,
	}
}
