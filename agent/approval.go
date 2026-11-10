package agent

import "encoding/json"

// ApprovalRequest is what the runtime passes to a configured approval
// channel (CLI / Yoru function / webhook) before invoking a gated tool.
// The agent loop blocks on the channel's response.
type ApprovalRequest struct {
	ToolName  string
	ToolUseID string
	Args      json.RawMessage
	Labels    []string
}

// ApprovalDecision is the channel's response. Allow=true runs the tool
// normally; Allow=false short-circuits with an error tool_result block
// that the LLM sees ("approval denied: <reason>"). Reason is also used
// for telemetry / debug.
type ApprovalDecision struct {
	Allow  bool
	Reason string // for Deny
}
