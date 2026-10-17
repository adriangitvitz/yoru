package agent

import "encoding/json"

type ApprovalRequest struct {
	ToolName  string
	ToolUseID string
	Args      json.RawMessage
	Labels    []string
}

type ApprovalDecision struct {
	Allow  bool
	Reason string
}
