package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Run executes the agent's reasoning loop.
// It sends the user prompt, processes tool calls, and returns the final text response.
//
// When AgentConfig.OutputSchema is set, the final text reply must parse
// as JSON matching the schema. Validation failures trigger up to
// RetryInvalidOutput re-prompts (with the validator's error fed back as
// a user message). If retries exhaust, returns an error whose message
// contains "agent_output_invalid" so the interpreter bridge can surface
// a typed Result.Err to Yoru callers.
func (a *Agent) Run(userPrompt string) (string, error) {
	a.LastUsage = TokenUsage{}
	a.LastTurns = 0
	messages := []Message{
		{Role: "user", Content: []ContentBlock{{Type: "text", Text: userPrompt}}},
	}

	maxTurns := a.Config.MaxTurns
	if maxTurns == 0 {
		maxTurns = 10
	}

	maxTokens := a.Config.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}

	system := a.Config.System
	if a.Config.OutputSchema != nil {
		system = augmentSystemPromptWithSchema(system, a.Config.OutputSchema)
	}

	// Retry budget for output-schema validation failures. Defaults to 2
	// (so 1 initial attempt + 2 retries = 3 total calls). Negative to
	// disable retries entirely.
	retriesLeft := a.Config.RetryInvalidOutput
	if a.Config.OutputSchema != nil && a.Config.RetryInvalidOutput == 0 {
		retriesLeft = 2
	}

	budget := a.startBudget()

	for turn := 0; turn < maxTurns; turn++ {
		if err := budget.beforeCompletion(); err != nil {
			return "", err
		}
		tools := a.Config.Tools
		if a.Config.RefreshTools != nil {
			if fresh := a.Config.RefreshTools(); fresh != nil {
				tools = fresh
			}
		}
		req := CompletionRequest{
			Model:     a.Config.Model,
			System:    system,
			Messages:  messages,
			Tools:     tools,
			MaxTokens: maxTokens,
		}

		resp, err := a.Client.Complete(req)
		if err != nil {
			return "", fmt.Errorf("LLM error on turn %d: %w", turn, err)
		}
		a.LastTurns++
		a.LastUsage.InputTokens += resp.Usage.InputTokens
		a.LastUsage.OutputTokens += resp.Usage.OutputTokens
		if err := budget.afterCompletion(resp.Usage); err != nil {
			return "", err
		}
		if a.Debug {
			fmt.Fprintf(os.Stderr, "[agent] turn=%d in=%d out=%d cumulative_in=%d cumulative_out=%d\n",
				a.LastTurns, resp.Usage.InputTokens, resp.Usage.OutputTokens,
				a.LastUsage.InputTokens, a.LastUsage.OutputTokens)
		}

		// Append assistant response
		messages = append(messages, Message{Role: "assistant", Content: resp.Content})

		if resp.StopReason == "end_turn" || resp.StopReason == "" {
			text := extractText(resp.Content)
			if a.Config.OutputSchema == nil {
				return text, nil
			}
			cleaned, validateErr := validateAgainstSchema(text, a.Config.OutputSchema)
			if validateErr == nil {
				return cleaned, nil
			}
			if retriesLeft <= 0 {
				return "", fmt.Errorf("agent_output_invalid: %w", validateErr)
			}
			retriesLeft--
			messages = append(messages, Message{
				Role: "user",
				Content: []ContentBlock{{Type: "text", Text: "Your previous response did not match the required schema: " +
					validateErr.Error() + ". Respond again with valid JSON matching the schema."}},
			})
			continue
		}

		if resp.StopReason == "tool_use" {
			toolResults, err := a.processToolCalls(resp.Content, budget)
			if err != nil {
				return "", err
			}
			messages = append(messages, Message{Role: "user", Content: toolResults})
			continue
		}
	}

	return "", fmt.Errorf("agent exceeded max_turns (%d)", maxTurns)
}

// augmentSystemPromptWithSchema appends a "respond in JSON matching this
// shape" instruction so providers without native structured output still
// see the contract. Native paths (OpenAI response_format, Anthropic
// forced-tool) can layer on top later without changing this fallback.
func augmentSystemPromptWithSchema(system string, schema *OutputSchema) string {
	schemaJSON, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return system
	}
	hint := "\n\nIMPORTANT: Respond with ONLY valid JSON matching this schema. " +
		"Do not include prose, explanation, or markdown fencing.\n\nSchema:\n" + string(schemaJSON)
	return strings.TrimSpace(system) + hint
}

// fencedJSON matches the JSON payload inside ```json ... ``` or ``` ... ```
// fences — some providers wrap structured responses for readability.
var fencedJSON = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// validateAgainstSchema parses text as JSON (stripping markdown fences if
// present) and checks every Required field is present. Returns the
// cleaned JSON text on success.
//
// Field type checking is deliberately loose — presence is what matters
// for the cross-agent contract, and JSON's int-vs-float distinction is
// fuzzy enough that strict checking creates more friction than it saves.
// A future pass can add per-property type checks if real schema-drift
// bugs show up in practice.
func validateAgainstSchema(text string, schema *OutputSchema) (string, error) {
	candidate := strings.TrimSpace(text)
	if m := fencedJSON.FindStringSubmatch(candidate); len(m) == 2 {
		candidate = m[1]
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return "", fmt.Errorf("not valid JSON object: %s", err.Error())
	}
	for _, req := range schema.Required {
		if _, ok := parsed[req]; !ok {
			return "", fmt.Errorf("missing required field %q", req)
		}
	}
	return candidate, nil
}

// processToolCalls invokes each tool_use block and returns tool_result blocks.
func (a *Agent) processToolCalls(content []ContentBlock, budget budgetSet) ([]ContentBlock, error) {
	var results []ContentBlock

	for _, block := range content {
		if block.Type != "tool_use" {
			continue
		}
		if err := budget.beforeToolCall(block.ToolName, block.Input); err != nil {
			return nil, err
		}

		var resultText string
		var isError bool

		if a.Registry == nil {
			resultText = "error: no tool registry configured"
			isError = true
		} else {
			// Approval gate (Session 31): consult BEFORE invoking. Deny
			// short-circuits with an error tool_result the LLM sees.
			// The gate may block (waiting on a human via CLI / webhook /
			// Yoru handler) — that's intentional. ChatTimeout is bypassed
			// during the wait by the interpreter-level runAgent refactor.
			if a.Config.ApprovalGate != nil {
				decision := a.Config.ApprovalGate(ApprovalRequest{
					ToolName:  block.ToolName,
					ToolUseID: block.ToolUseID,
					Args:      json.RawMessage(block.Input),
				})
				if !decision.Allow {
					reason := decision.Reason
					if reason == "" {
						reason = "approval denied"
					}
					if a.Config.OnToolEvent != nil {
						a.Config.OnToolEvent("tool_denied", block.ToolName)
					}
					results = append(results, ContentBlock{
						Type:         "tool_result",
						ToolResultID: block.ToolUseID,
						Content:      "approval denied: " + reason,
						IsError:      true,
					})
					continue
				}
			}

			if a.Config.OnToolEvent != nil {
				a.Config.OnToolEvent("tool_call", block.ToolName)
			}
			result, err := a.Registry.Invoke(block.ToolName, json.RawMessage(block.Input))
			if err != nil {
				resultText = fmt.Sprintf("error: %s", err)
				isError = true
				if a.Config.OnToolEvent != nil {
					a.Config.OnToolEvent("tool_error", block.ToolName)
				}
			} else {
				resultText = result
			}
			// Side-effecting refresh: when a meta-tool like define_tool
			// just registered a new tool, the LLM may try to call it in
			// the very same response. Re-resolving the registry between
			// calls lets that work — the next block's Invoke sees the
			// freshly-minted tool.
			if !isError && a.Config.RefreshTools != nil {
				a.Config.RefreshTools()
			}
		}

		if a.Debug {
			fmt.Fprintf(os.Stderr, "[agent] tool=%s input=%s\n", block.ToolName, truncate(block.Input, 200))
			fmt.Fprintf(os.Stderr, "[agent] result(isError=%v)=%s\n", isError, truncate(resultText, 200))
		}

		results = append(results, ContentBlock{
			Type:         "tool_result",
			ToolResultID: block.ToolUseID,
			Content:      resultText,
			IsError:      isError,
		})
	}

	return results, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...[truncated]"
}

// extractText returns the concatenated text from content blocks.
func extractText(content []ContentBlock) string {
	var text strings.Builder
	for _, block := range content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return text.String()
}
