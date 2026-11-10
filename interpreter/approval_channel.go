package interpreter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/agent"
)

// approvalChannel is the runtime adapter for one configured approval
// channel kind (CLI / Program / Webhook). Implementations BLOCK on
// request(); the calling agent gate is responsible for racing the
// blocking call against the configured approval timeout.
//
// Implementations must be safe to invoke concurrently from multiple
// agent goroutines — even when sharing a single physical resource
// (stdin for CLI). CLI uses a mutex; the others are stateless modulo
// their dependencies.
type approvalChannel interface {
	request(req agent.ApprovalRequest) agent.ApprovalDecision
}

// ---------------------------------------------------------------------------
// CLI channel
// ---------------------------------------------------------------------------

// cliApprovalChannel prompts a human at a TTY-like reader/writer.
// Reads a single line from `in`; writes the prompt to `out`. "approve",
// "yes", "y" (case-insensitive) → Allow; anything else → Deny.
//
// Concurrent approvals across multiple spawns would interleave on
// stdin; the mutex serializes reads.
type cliApprovalChannel struct {
	mu  *sync.Mutex
	in  io.Reader
	out io.Writer
}

func newCLIApprovalChannel(in io.Reader, out io.Writer, mu *sync.Mutex) *cliApprovalChannel {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stderr
	}
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &cliApprovalChannel{mu: mu, in: in, out: out}
}

func (c *cliApprovalChannel) request(req agent.ApprovalRequest) agent.ApprovalDecision {
	c.mu.Lock()
	defer c.mu.Unlock()
	labels := ""
	if len(req.Labels) > 0 {
		labels = " [labels: " + strings.Join(req.Labels, ", ") + "]"
	}
	fmt.Fprintf(c.out, "[approval] Allow %s(%s)%s? [yes/no]: ", req.ToolName, string(req.Args), labels)
	reader := bufio.NewReader(c.in)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return agent.ApprovalDecision{Allow: false, Reason: "cli_read_error: " + err.Error()}
	}
	line = strings.ToLower(strings.TrimSpace(line))
	switch line {
	case "yes", "y", "approve":
		return agent.ApprovalDecision{Allow: true}
	default:
		return agent.ApprovalDecision{Allow: false, Reason: "user denied at cli"}
	}
}

// ---------------------------------------------------------------------------
// Program channel — Yoru-side handler
// ---------------------------------------------------------------------------

// programApprovalChannel calls a Yoru function registered via
// `set_approval_handler(fn(req) => "approve" | "deny")`. The handler
// runs on a child interpreter (cloneForChild) so block-scoped env
// mutation doesn't race the parent.
type programApprovalChannel struct {
	interp *Interpreter
}

func newProgramApprovalChannel(interp *Interpreter) *programApprovalChannel {
	return &programApprovalChannel{interp: interp}
}

func (c *programApprovalChannel) request(req agent.ApprovalRequest) (decision agent.ApprovalDecision) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "[approval program handler] panicked: %v\n", r)
			decision = agent.ApprovalDecision{
				Allow:  false,
				Reason: fmt.Sprintf("approval_handler_crashed: %v", r),
			}
		}
	}()

	c.interp.approvalMu.Lock()
	handler := c.interp.approvalHandler
	c.interp.approvalMu.Unlock()

	if handler == nil {
		return agent.ApprovalDecision{
			Allow:  false,
			Reason: "approval_no_handler: set_approval_handler not called",
		}
	}

	// Build the request Value for the Yoru handler.
	reqObj := &ObjectVal{
		TypeName: "ApprovalRequest",
		Fields: map[string]Value{
			"tool":        &StringVal{V: req.ToolName},
			"tool_use_id": &StringVal{V: req.ToolUseID},
			"args":        jsonRawToValue(req.Args),
			"labels":      stringList(req.Labels),
		},
	}

	// Child interp ensures handler body mutations don't race the parent.
	child := c.interp.cloneForChild(NewEnclosedEnvironment(handler.Env))
	if len(handler.Params) > 0 {
		child.env.Set(handler.Params[0].Name, reqObj)
	}
	result := child.evalBlock(handler.Body)
	if rs, ok := result.(*ReturnSignal); ok {
		result = rs.Value
	}

	s, ok := result.(*StringVal)
	if !ok {
		return agent.ApprovalDecision{
			Allow:  false,
			Reason: "approval_handler_bad_return: expected String, got " + result.Type(),
		}
	}
	switch strings.ToLower(strings.TrimSpace(s.V)) {
	case "approve", "yes", "y":
		return agent.ApprovalDecision{Allow: true}
	default:
		return agent.ApprovalDecision{Allow: false, Reason: "user denied via handler: " + s.V}
	}
}

// jsonRawToValue lifts a json.RawMessage into a Yoru Value so the Yoru
// approval handler can match on args fields naturally.
func jsonRawToValue(raw json.RawMessage) Value {
	if len(raw) == 0 {
		return &ObjectVal{TypeName: "Object", Fields: map[string]Value{}}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return &StringVal{V: string(raw)}
	}
	return jsonValueToYoruValue(v)
}

// ---------------------------------------------------------------------------
// Webhook channel — synchronous HTTP POST
// ---------------------------------------------------------------------------

// webhookApprovalChannel POSTs an approval request to the configured
// URL and reads the decision from the response body.
//
// Response shape: `{"decision": "approve" | "deny", "reason"?: "..."}`.
//
//   - Non-2xx status → deny with status in reason.
//   - Malformed body / missing decision → deny.
//   - Transport error → reason starts with "approval_transport_error"
//     so the caller knows to fire the on_timeout policy instead of a
//     plain deny.
//   - Bounded by http.Client.Timeout (set to the approval timeout for
//     a single source of truth).
type webhookApprovalChannel struct {
	url     string
	client  *http.Client
	timeout time.Duration
}

func newWebhookApprovalChannel(url string, timeout time.Duration) *webhookApprovalChannel {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &webhookApprovalChannel{
		url:     url,
		timeout: timeout,
		client:  &http.Client{Timeout: timeout},
	}
}

type webhookReqBody struct {
	RequestID string          `json:"request_id"`
	Tool      string          `json:"tool"`
	Args      json.RawMessage `json:"args"`
	Labels    []string        `json:"labels,omitempty"`
}
type webhookRespBody struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

func (c *webhookApprovalChannel) request(req agent.ApprovalRequest) agent.ApprovalDecision {
	body := webhookReqBody{
		RequestID: req.ToolUseID,
		Tool:      req.ToolName,
		Args:      req.Args,
		Labels:    req.Labels,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return agent.ApprovalDecision{Allow: false, Reason: "approval_marshal_error: " + err.Error()}
	}

	httpReq, err := http.NewRequest("POST", c.url, bytes.NewReader(raw))
	if err != nil {
		return agent.ApprovalDecision{Allow: false, Reason: "approval_transport_error: " + err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(httpReq)
	if err != nil {
		// Transport-level failures (DNS, conn refused, timeout) need to
		// be distinguishable from semantic denies so the caller can
		// fire the on_timeout policy.
		return agent.ApprovalDecision{Allow: false, Reason: "approval_transport_error: " + err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return agent.ApprovalDecision{
			Allow:  false,
			Reason: fmt.Sprintf("webhook returned %d", resp.StatusCode),
		}
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return agent.ApprovalDecision{Allow: false, Reason: "approval_read_error: " + err.Error()}
	}

	var parsed webhookRespBody
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return agent.ApprovalDecision{Allow: false, Reason: "approval_bad_response: " + err.Error()}
	}

	switch strings.ToLower(strings.TrimSpace(parsed.Decision)) {
	case "approve", "yes":
		return agent.ApprovalDecision{Allow: true}
	case "deny", "no":
		reason := parsed.Reason
		if reason == "" {
			reason = "user denied via webhook"
		}
		return agent.ApprovalDecision{Allow: false, Reason: reason}
	default:
		return agent.ApprovalDecision{
			Allow:  false,
			Reason: "approval_bad_response: decision field missing or invalid",
		}
	}
}

func stringList(items []string) *ListVal {
	elems := make([]Value, len(items))
	for i, item := range items {
		elems[i] = &StringVal{V: item}
	}
	return &ListVal{Elements: elems}
}
