package interpreter

import (
	"bytes"
	"encoding/json"
	"io"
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

func TestApprovalChannel_CLI_ShowsLabelsWhenPresent(t *testing.T) {
	var out bytes.Buffer
	ch := newCLIApprovalChannel(strings.NewReader("yes\n"), &out, &sync.Mutex{})

	ch.request(agent.ApprovalRequest{ToolName: "Send", Args: []byte(`{"body":"x"}`), Labels: []string{"untrusted"}})

	assert.Equal(t, `[approval] Allow Send({"body":"x"}) [labels: untrusted]? [yes/no]: `, out.String())
}

func TestApprovalChannel_CLI_UnlabelledPromptIsUnchanged(t *testing.T) {
	var out bytes.Buffer
	ch := newCLIApprovalChannel(strings.NewReader("yes\n"), &out, &sync.Mutex{})

	ch.request(agent.ApprovalRequest{ToolName: "Send", Args: []byte(`{"body":"x"}`)})

	assert.Equal(t, `[approval] Allow Send({"body":"x"})? [yes/no]: `, out.String())
}

func TestApprovalChannel_Webhook_SendsLabels(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		_, _ = w.Write([]byte(`{"decision":"approve"}`))
	}))
	defer srv.Close()

	d := newWebhookApprovalChannel(srv.URL, time.Second).request(agent.ApprovalRequest{
		ToolName: "Send", ToolUseID: "c1", Args: []byte(`{}`), Labels: []string{"private", "untrusted"},
	})

	require.True(t, d.Allow)
	assert.Equal(t, []any{"private", "untrusted"}, got["labels"])
}

func TestApprovalChannel_Webhook_OmitsLabelsWhenEmpty(t *testing.T) {
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"decision":"approve"}`))
	}))
	defer srv.Close()

	newWebhookApprovalChannel(srv.URL, time.Second).request(agent.ApprovalRequest{ToolName: "Send", ToolUseID: "c1", Args: []byte(`{}`)})

	assert.NotContains(t, string(raw), "labels")
}
