package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func streamableServer(t *testing.T, s *Server, token string, sse bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req Request
		require.NoError(t, json.Unmarshal(body, &req))
		if req.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "sess-1")
		} else if r.Header.Get("Mcp-Session-Id") != "sess-1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		resp := s.HandleRequest(&req)
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		out, _ := json.Marshal(resp)
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", out)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
	}))
}

func TestHTTPClient_JSONResponses_WithBearerAndSession(t *testing.T) {
	srv := streamableServer(t, makeServer(t), "tok-1", false)
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "tok-1", srv.Client())
	require.NoError(t, c.Initialize("yoru-test"))

	res, err := c.CallTool("add", json.RawMessage(`{"a":2,"b":3}`))

	require.NoError(t, err)
	assert.Equal(t, "5", res.Content[0].Text)
}

func TestHTTPClient_SSEResponses(t *testing.T) {
	srv := streamableServer(t, makeServer(t), "tok-1", true)
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "tok-1", srv.Client())
	require.NoError(t, c.Initialize("yoru-test"))

	tools, err := c.ListTools()

	require.NoError(t, err)
	assert.Equal(t, "add", tools[0].Name)
}

func TestHTTPClient_WrongTokenIsAnError(t *testing.T) {
	srv := streamableServer(t, makeServer(t), "tok-1", false)
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "wrong", srv.Client())

	err := c.Initialize("yoru-test")

	require.Error(t, err)
	assert.Equal(t, "mcp client: http 401", err.Error())
}
