package interpreter

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gatedRequest(t *testing.T, ch approvalChannel, req agent.ApprovalRequest, hardTimeout time.Duration) agent.ApprovalDecision {
	t.Helper()
	done := make(chan agent.ApprovalDecision, 1)
	go func() {
		done <- ch.request(req)
	}()
	select {
	case d := <-done:
		return d
	case <-time.After(hardTimeout):
		t.Fatalf("approval channel hung past hardTimeout %s", hardTimeout)
		return agent.ApprovalDecision{}
	}
}

func TestApproval_CLIChannel_ReadsApprove(t *testing.T) {
	ch := newCLIApprovalChannel(strings.NewReader("approve\n"), &bytes.Buffer{}, &sync.Mutex{})
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T", Args: json.RawMessage(`{}`)}, time.Second)
	assert.True(t, d.Allow, "approve → Allow")
}

func TestApproval_CLIChannel_ReadsDeny(t *testing.T) {
	ch := newCLIApprovalChannel(strings.NewReader("no\n"), &bytes.Buffer{}, &sync.Mutex{})
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T", Args: json.RawMessage(`{}`)}, time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "user denied")
}

func TestApproval_CLIChannel_PromptIncludesToolAndArgs(t *testing.T) {
	out := &bytes.Buffer{}
	ch := newCLIApprovalChannel(strings.NewReader("yes\n"), out, &sync.Mutex{})
	_ = gatedRequest(t, ch, agent.ApprovalRequest{
		ToolName: "IssueRefund",
		Args:     json.RawMessage(`{"amount":750}`),
	}, time.Second)
	assert.Contains(t, out.String(), "IssueRefund")
	assert.Contains(t, out.String(), `"amount":750`)
}

func TestApproval_ProgramChannel_HandlerReturnsApprove(t *testing.T) {
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(`set_approval_handler(fn(req) => "approve")`)
	require.NoError(t, err)

	ch := newProgramApprovalChannel(interp)
	d := gatedRequest(t, ch, agent.ApprovalRequest{
		ToolName: "T", Args: json.RawMessage(`{"x":1}`),
	}, time.Second)
	assert.True(t, d.Allow)
}

func TestApproval_ProgramChannel_HandlerReturnsDeny(t *testing.T) {
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(`set_approval_handler(fn(req) => "deny")`)
	require.NoError(t, err)

	ch := newProgramApprovalChannel(interp)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T", Args: json.RawMessage(`{}`)}, time.Second)
	assert.False(t, d.Allow)
}

func TestApproval_ProgramChannel_NoHandlerRegistered_Denies(t *testing.T) {
	interp := NewInterpreter()
	ch := newProgramApprovalChannel(interp)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T", Args: json.RawMessage(`{}`)}, time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "approval_no_handler")
}

func TestApproval_ProgramChannel_HandlerPanicReturnsDenyAndCrashKind(t *testing.T) {
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(`set_approval_handler(fn(req) => 42)`)
	require.NoError(t, err)

	ch := newProgramApprovalChannel(interp)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T", Args: json.RawMessage(`{}`)}, time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "approval_handler_bad_return")
}

func TestApproval_ProgramChannel_HandlerSeesTypedArgs(t *testing.T) {
	interp := NewInterpreter()
	src := `
set_approval_handler(fn(req) => {
  if req.tool == "Refund" {
    "approve"
  } else {
    "deny"
  }
})
`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	ch := newProgramApprovalChannel(interp)

	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "Refund", Args: json.RawMessage(`{}`)}, time.Second)
	assert.True(t, d.Allow, "matches tool name 'Refund'")

	d = gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "Other", Args: json.RawMessage(`{}`)}, time.Second)
	assert.False(t, d.Allow, "non-matching tool denies")
}

func TestApproval_WebhookChannel_HappyPath_Approves(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST", r.Method)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"decision":"approve"}`))
	}))
	defer srv.Close()

	ch := newWebhookApprovalChannel(srv.URL, 2*time.Second)
	d := gatedRequest(t, ch, agent.ApprovalRequest{
		ToolName:  "Refund",
		ToolUseID: "call_1",
		Args:      json.RawMessage(`{"amount":250}`),
	}, 3*time.Second)
	assert.True(t, d.Allow)
}

func TestApproval_WebhookChannel_DenyWithReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"decision":"deny","reason":"policy violation"}`))
	}))
	defer srv.Close()

	ch := newWebhookApprovalChannel(srv.URL, 2*time.Second)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T"}, 3*time.Second)
	assert.False(t, d.Allow)
	assert.Equal(t, "policy violation", d.Reason)
}

func TestApproval_WebhookChannel_Non200IsDeny(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()

	ch := newWebhookApprovalChannel(srv.URL, 2*time.Second)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T"}, 3*time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "500")
}

func TestApproval_WebhookChannel_MalformedBodyIsDeny(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	ch := newWebhookApprovalChannel(srv.URL, 2*time.Second)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T"}, 3*time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "approval_bad_response")
}

func TestApproval_WebhookChannel_TransportError_FlaggedDistinctly(t *testing.T) {
	ch := newWebhookApprovalChannel("http://127.0.0.1:1/", 500*time.Millisecond)
	d := gatedRequest(t, ch, agent.ApprovalRequest{ToolName: "T"}, 2*time.Second)
	assert.False(t, d.Allow)
	assert.Contains(t, d.Reason, "approval_transport_error")
}
