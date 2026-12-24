package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTPServer_YoruClientRoundTrip(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler(""))
	defer ts.Close()
	c := NewHTTPClient(ts.URL, "", nil)

	require.NoError(t, c.Initialize("test"))
	tools, err := c.ListTools()
	require.NoError(t, err)
	require.Len(t, tools, 1)
	res, err := c.CallTool(tools[0].Name, json.RawMessage(`{"a": 2, "b": 3}`))
	require.NoError(t, err)
	assert.False(t, res.IsError)
	assert.Equal(t, "5", res.Content[0].Text)
}

func TestHTTPServer_InitializeSetsSessionHeader(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler(""))
	defer ts.Close()
	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Len(t, resp.Header.Get("Mcp-Session-Id"), 32)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
}

func TestHTTPServer_NotificationGets202(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler(""))
	defer ts.Close()
	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusAccepted, resp.StatusCode)
}

func TestHTTPServer_GetIsMethodNotAllowed(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler(""))
	defer ts.Close()
	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestHTTPServer_APIKey_RejectsMissingAndWrongBearer(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler("k3y"))
	defer ts.Close()
	for _, bearer := range []string{"", "wrong"} {
		c := NewHTTPClient(ts.URL, bearer, nil)
		err := c.Initialize("test")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "http 401")
	}
	c := NewHTTPClient(ts.URL, "k3y", nil)
	require.NoError(t, c.Initialize("test"))
}

func TestHTTPServer_MalformedBodyIsParseError(t *testing.T) {
	ts := httptest.NewServer(makeServer(t).HTTPHandler(""))
	defer ts.Close()
	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{nope`))
	require.NoError(t, err)
	defer resp.Body.Close()
	var r Response
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&r))
	require.NotNil(t, r.Error)
	assert.Equal(t, CodeParseError, r.Error.Code)
}
