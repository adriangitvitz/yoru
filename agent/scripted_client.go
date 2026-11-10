package agent

import "fmt"

type ScriptStep struct {
	Call  string
	Args  string
	Reply string
}

type ScriptedClient struct {
	agent string
	steps []ScriptStep
	next  int
}

func NewScriptedClient(agentName string, steps []ScriptStep) *ScriptedClient {
	return &ScriptedClient{agent: agentName, steps: steps}
}

func (c *ScriptedClient) Complete(req CompletionRequest) (CompletionResponse, error) {
	if c.next >= len(c.steps) {
		return CompletionResponse{}, fmt.Errorf("script exhausted after %d steps", len(c.steps))
	}
	step := c.steps[c.next]
	c.next++
	if step.Call == "" {
		return CompletionResponse{
			Content:    []ContentBlock{{Type: "text", Text: step.Reply}},
			StopReason: "end_turn",
		}, nil
	}
	known := false
	for _, t := range req.Tools {
		if t.Name == step.Call {
			known = true
			break
		}
	}
	if !known {
		return CompletionResponse{}, fmt.Errorf("script step %d: agent '%s' has no tool '%s'", c.next, c.agent, step.Call)
	}
	return CompletionResponse{
		Content: []ContentBlock{{
			Type: "tool_use", ToolUseID: fmt.Sprintf("script-%d", c.next), ToolName: step.Call, Input: step.Args,
		}},
		StopReason: "tool_use",
	}, nil
}
