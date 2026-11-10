package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func makeAddTool() (*tool.ToolSchema, tool.InvokeFunc) {
	schema := &tool.ToolSchema{
		Name:        "add",
		Description: "Add two integers",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"a": {Type: "integer"},
				"b": {Type: "integer"},
			},
			Required: []string{"a", "b"},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		var params struct {
			A float64 `json:"a"`
			B float64 `json:"b"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", int(params.A)+int(params.B)), nil
	}
	return schema, fn
}

func makeGreetTool() (*tool.ToolSchema, tool.InvokeFunc) {
	schema := &tool.ToolSchema{
		Name:        "greet",
		Description: "Greet someone",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"name": {Type: "string"},
			},
			Required: []string{"name"},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		var params struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			return "", err
		}
		return "hello " + params.Name, nil
	}
	return schema, fn
}

func makeListTool() (*tool.ToolSchema, tool.InvokeFunc) {
	schema := &tool.ToolSchema{
		Name:        "list_items",
		Description: "Return a list of items",
		InputSchema: tool.InputSchema{
			Type:       "object",
			Properties: map[string]tool.PropertySchema{},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		return "[1, 2, 3]", nil
	}
	return schema, fn
}

func makeErrorTool() (*tool.ToolSchema, tool.InvokeFunc) {
	schema := &tool.ToolSchema{
		Name:        "fail",
		Description: "Always fails",
		InputSchema: tool.InputSchema{
			Type:       "object",
			Properties: map[string]tool.PropertySchema{},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		return "", fmt.Errorf("tool runtime error: something went wrong")
	}
	return schema, fn
}

func makeDefaultTool() (*tool.ToolSchema, tool.InvokeFunc) {
	schema := &tool.ToolSchema{
		Name:        "with_default",
		Description: "Tool with default arg",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"x": {Type: "integer"},
			},
			// x is NOT required (has default)
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		var params struct {
			X *float64 `json:"x"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			return "", err
		}
		val := 42
		if params.X != nil {
			val = int(*params.X)
		}
		return fmt.Sprintf("%d", val), nil
	}
	return schema, fn
}

func makeServer(t *testing.T) *Server {
	t.Helper()
	registry := tool.NewRegistry()
	schema, fn := makeAddTool()
	require.NoError(t, registry.Register(schema, fn))
	return NewServer(ServerConfig{
		Name:    "test-server",
		Version: "1.0.0",
		Tools:   registry,
	})
}

func makeRequest(method string, id any, params any) *Request {
	req := &Request{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
	}
	if params != nil {
		data, _ := json.Marshal(params)
		req.Params = data
	}
	return req
}

func initServer(t *testing.T, s *Server) {
	t.Helper()
	resp := s.HandleRequest(makeRequest("initialize", 1, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	// Send initialized notification
	resp = s.HandleRequest(&Request{JSONRPC: "2.0", Method: "notifications/initialized"})
	assert.Nil(t, resp)
}

// ---------------------------------------------------------------------------
// Group 1 — Initialize Handshake (5 tests)
// ---------------------------------------------------------------------------

func TestServer_Initialize_Success(t *testing.T) {
	s := makeServer(t)
	resp := s.HandleRequest(makeRequest("initialize", 1, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	// Unmarshal result to check fields
	data, err := json.Marshal(resp.Result)
	require.NoError(t, err)
	var result InitializeResult
	require.NoError(t, json.Unmarshal(data, &result))

	assert.Equal(t, "2024-11-05", result.ProtocolVersion)
	assert.Equal(t, "test-server", result.ServerInfo.Name)
	assert.Equal(t, "1.0.0", result.ServerInfo.Version)
	assert.NotNil(t, result.Capabilities.Tools)
}

func TestServer_Initialize_SetsInitialized(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	// tools/list should now succeed
	resp := s.HandleRequest(makeRequest("tools/list", 2, nil))
	require.NotNil(t, resp)
	assert.Nil(t, resp.Error)
}

func TestServer_ToolsListBeforeInitialize(t *testing.T) {
	s := makeServer(t)
	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Equal(t, CodeInvalidRequest, resp.Error.Code)
	assert.Contains(t, resp.Error.Message, "not initialized")
}

func TestServer_Initialize_Twice(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	// Second initialize should succeed (idempotent)
	resp := s.HandleRequest(makeRequest("initialize", 2, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test2", "version": "2"},
	}))
	require.NotNil(t, resp)
	assert.Nil(t, resp.Error)
}

func TestServer_NotificationsInitialized_NoResponse(t *testing.T) {
	s := makeServer(t)
	resp := s.HandleRequest(&Request{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
	})
	assert.Nil(t, resp)
}

// ---------------------------------------------------------------------------
// Group 2 — tools/list (5 tests)
// ---------------------------------------------------------------------------

func TestServer_ToolsList_ReturnsRegisteredTools(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.Len(t, result.Tools, 1)
	assert.Equal(t, "add", result.Tools[0].Name)
}

func TestServer_ToolsList_InputSchemaProperties(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	data, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	require.NoError(t, json.Unmarshal(data, &result))

	require.Len(t, result.Tools, 1)
	td := result.Tools[0]
	assert.Equal(t, "object", td.InputSchema.Type)
	assert.Contains(t, td.InputSchema.Properties, "a")
	assert.Contains(t, td.InputSchema.Properties, "b")

	aProp := td.InputSchema.Properties["a"].(map[string]any)
	assert.Equal(t, "integer", aProp["type"])
	assert.Contains(t, td.InputSchema.Required, "a")
	assert.Contains(t, td.InputSchema.Required, "b")
}

func TestServer_ToolsList_MultipleTools(t *testing.T) {
	registry := tool.NewRegistry()
	s1, f1 := makeAddTool()
	s2, f2 := makeGreetTool()
	s3, f3 := makeListTool()
	require.NoError(t, registry.Register(s1, f1))
	require.NoError(t, registry.Register(s2, f2))
	require.NoError(t, registry.Register(s3, f3))

	s := NewServer(ServerConfig{Name: "multi", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	data, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.Len(t, result.Tools, 3)
}

func TestServer_ToolsList_EmptyRegistry(t *testing.T) {
	registry := tool.NewRegistry()
	s := NewServer(ServerConfig{Name: "empty", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	data, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.NotNil(t, result.Tools)
	assert.Len(t, result.Tools, 0)
}

func TestServer_ToolsList_IDPreserved(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", "my-request-id", nil))
	require.NotNil(t, resp)
	assert.Equal(t, "my-request-id", resp.ID)
}

// ---------------------------------------------------------------------------
// Group 3 — tools/call (10 tests)
// ---------------------------------------------------------------------------

func TestServer_ToolsCall_ValidArgs(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "add",
		"arguments": map[string]any{"a": 3, "b": 4},
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.False(t, result.IsError)
	require.Len(t, result.Content, 1)
	assert.Equal(t, "7", result.Content[0].Text)
}

func TestServer_ToolsCall_StringResult(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeGreetTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "greet", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "greet",
		"arguments": map[string]any{"name": "world"},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.False(t, result.IsError)
	assert.Equal(t, "hello world", result.Content[0].Text)
}

func TestServer_ToolsCall_ListResult(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeListTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "list", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "list_items",
		"arguments": map[string]any{},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.False(t, result.IsError)
	assert.Equal(t, "[1, 2, 3]", result.Content[0].Text)
}

func TestServer_ToolsCall_UnknownTool(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "nonexistent",
		"arguments": map[string]any{},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.True(t, result.IsError)
	assert.Contains(t, result.Content[0].Text, "unknown tool")
}

func TestServer_ToolsCall_InvalidJSON(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	req := &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  json.RawMessage(`{invalid json`),
	}
	resp := s.HandleRequest(req)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Equal(t, CodeInvalidParams, resp.Error.Code)
}

func TestServer_ToolsCall_MissingRequiredArg(t *testing.T) {
	registry := tool.NewRegistry()
	schema := &tool.ToolSchema{
		Name:        "strict",
		Description: "Tool requiring name",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"name": {Type: "string"},
			},
			Required: []string{"name"},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		var params struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			return "", err
		}
		if params.Name == "" {
			return "", fmt.Errorf("missing required argument: name")
		}
		return params.Name, nil
	}
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "strict", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "strict",
		"arguments": map[string]any{},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.True(t, result.IsError)
	assert.Contains(t, result.Content[0].Text, "missing required")
}

func TestServer_ToolsCall_WrongArgType(t *testing.T) {
	registry := tool.NewRegistry()
	schema := &tool.ToolSchema{
		Name:        "typed",
		Description: "Tool expecting int",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"count": {Type: "integer"},
			},
			Required: []string{"count"},
		},
	}
	fn := func(args json.RawMessage) (string, error) {
		var params struct {
			Count json.RawMessage `json:"count"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			return "", err
		}
		// Check if it's a string (wrong type)
		var s string
		if err := json.Unmarshal(params.Count, &s); err == nil {
			return "", fmt.Errorf("type mismatch for 'count': expected integer, got string")
		}
		var n float64
		if err := json.Unmarshal(params.Count, &n); err != nil {
			return "", fmt.Errorf("type mismatch for 'count': expected integer")
		}
		return fmt.Sprintf("%d", int(n)), nil
	}
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "typed", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "typed",
		"arguments": map[string]any{"count": "not-a-number"},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.True(t, result.IsError)
	assert.Contains(t, result.Content[0].Text, "type mismatch")
}

func TestServer_ToolsCall_ToolRuntimeError(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeErrorTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "fail", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "fail",
		"arguments": map[string]any{},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.True(t, result.IsError)
	assert.Contains(t, result.Content[0].Text, "something went wrong")
}

func TestServer_ToolsCall_DefaultArgUsed(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeDefaultTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{Name: "default", Version: "1.0.0", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 1, map[string]any{
		"name":      "with_default",
		"arguments": map[string]any{},
	}))
	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.False(t, result.IsError)
	assert.Equal(t, "42", result.Content[0].Text)
}

func TestServer_ToolsCall_IDPreserved(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/call", 42, map[string]any{
		"name":      "add",
		"arguments": map[string]any{"a": 1, "b": 2},
	}))
	require.NotNil(t, resp)
	// ID stays as int(42) when passed directly (not through JSON roundtrip)
	assert.Equal(t, 42, resp.ID)
}

// ---------------------------------------------------------------------------
// Group 4 — JSON-RPC Compliance (5 tests)
// ---------------------------------------------------------------------------

func TestServer_UnknownMethod(t *testing.T) {
	s := makeServer(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("unknown/method", 1, nil))
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Equal(t, CodeMethodNotFound, resp.Error.Code)
}

func TestServer_InvalidJSONRPCVersion(t *testing.T) {
	s := makeServer(t)
	req := &Request{JSONRPC: "1.0", ID: 1, Method: "initialize"}
	resp := s.HandleRequest(req)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Equal(t, CodeInvalidRequest, resp.Error.Code)
}

func TestServer_MissingMethod(t *testing.T) {
	s := makeServer(t)
	req := &Request{JSONRPC: "2.0", ID: 1, Method: ""}
	resp := s.HandleRequest(req)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Equal(t, CodeInvalidRequest, resp.Error.Code)
}

func TestServer_NullID(t *testing.T) {
	s := makeServer(t)
	resp := s.HandleRequest(makeRequest("initialize", nil, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)

	// Serialize and check ID is null, not omitted
	data, err := json.Marshal(resp)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"id":null`)
}

func TestServer_StringID(t *testing.T) {
	s := makeServer(t)
	resp := s.HandleRequest(makeRequest("initialize", "abc-123", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)
	assert.Equal(t, "abc-123", resp.ID)
}

// ---------------------------------------------------------------------------
// Group 5 — Stdio Transport (3 tests)
// ---------------------------------------------------------------------------

func sendReceive(t *testing.T, s *Server, messages []string) []string {
	t.Helper()
	input := strings.Join(messages, "\n") + "\n"
	r := strings.NewReader(input)
	var buf bytes.Buffer

	err := s.ServeStdioWithReaderWriter(r, &buf)
	require.NoError(t, err)

	var responses []string
	scanner := bufio.NewScanner(&buf)
	for scanner.Scan() {
		line := scanner.Text()
		if line != "" {
			responses = append(responses, line)
		}
	}
	return responses
}

func TestTransport_Stdio_InitializeRoundTrip(t *testing.T) {
	s := makeServer(t)
	msg := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

	responses := sendReceive(t, s, []string{msg})
	require.Len(t, responses, 1)

	var resp Response
	require.NoError(t, json.Unmarshal([]byte(responses[0]), &resp))
	assert.Equal(t, "2.0", resp.JSONRPC)
	assert.Equal(t, float64(1), resp.ID)
	assert.Nil(t, resp.Error)
}

func TestTransport_Stdio_ToolsListRoundTrip(t *testing.T) {
	s := makeServer(t)
	msgs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}

	responses := sendReceive(t, s, msgs)
	// Should have 2 responses (initialize + tools/list; notification returns nothing)
	require.Len(t, responses, 2)

	var resp Response
	require.NoError(t, json.Unmarshal([]byte(responses[1]), &resp))
	assert.Equal(t, float64(2), resp.ID)
	assert.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.Len(t, result.Tools, 1)
}

func TestTransport_Stdio_ToolCallRoundTrip(t *testing.T) {
	s := makeServer(t)
	msgs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"add","arguments":{"a":10,"b":20}}}`,
	}

	responses := sendReceive(t, s, msgs)
	require.Len(t, responses, 2)

	var resp Response
	require.NoError(t, json.Unmarshal([]byte(responses[1]), &resp))
	assert.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ToolCallResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.False(t, result.IsError)
	assert.Equal(t, "30", result.Content[0].Text)
}

// ---------------------------------------------------------------------------
// Group 6 — yoru build --target mcp (2 tests)
// ---------------------------------------------------------------------------

func findYoruRoot(t *testing.T) string {
	t.Helper()
	// Walk up from the test file's directory
	_, filename, _, ok := runtime.Caller(0)
	require.True(t, ok)
	dir := filepath.Dir(filename) // mcp/
	root := filepath.Dir(dir)     // yoru/

	// Verify go.mod exists
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err, "cannot find yoru go.mod at %s", root)
	return root
}

func buildYoruCLI(t *testing.T, root string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "yoru")
	cmd := exec.Command("go", "build", "-o", binary, "./cmd/yoru")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "go build failed: %s", string(out))
	return binary
}

func TestBuild_MCPBinary_Compiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	yoruBin := buildYoruCLI(t, root)

	// Write a minimal .yr source
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "math.yr")
	yoruSrc := `tool Add {
  description: "Add two numbers"
  input {
    a: Int,
    b: Int,
  }
  output: Int
  effect: []
  fn run(self, i: Add.Input) -> Int {
    i.a + i.b
  }
}

mcp MathServer {
  name: "math-server"
  version: "1.0.0"
  tools: [Add]
  transport: .stdio
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(yoruSrc), 0644))

	outBin := filepath.Join(srcDir, "math-server")
	cmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build failed: %s", string(out))

	// Verify binary exists and is executable
	info, err := os.Stat(outBin)
	require.NoError(t, err)
	assert.True(t, info.Mode().IsRegular())
	assert.NotZero(t, info.Size())
}

// ---------------------------------------------------------------------------
// Group 7 — resources/list and resources/read (4 tests)
// ---------------------------------------------------------------------------

func makeServerWithResources(t *testing.T) *Server {
	t.Helper()
	registry := tool.NewRegistry()
	schema, fn := makeAddTool()
	require.NoError(t, registry.Register(schema, fn))
	return NewServer(ServerConfig{
		Name:    "resource-server",
		Version: "1.0.0",
		Tools:   registry,
		Resources: []MCPResourceEntry{
			{URI: "file:///schema.json", Name: "schema", Content: `{"type":"object"}`, MimeType: "application/json"},
			{URI: "file:///readme.md", Name: "readme", Content: "# Hello", MimeType: "text/markdown"},
		},
	})
}

func TestServer_ResourcesList_ReturnsResources(t *testing.T) {
	s := makeServerWithResources(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("resources/list", 1, nil))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ResourcesListResult
	require.NoError(t, json.Unmarshal(data, &result))
	require.Len(t, result.Resources, 2)
	assert.Equal(t, "schema", result.Resources[0].Name)
	assert.Equal(t, "file:///schema.json", result.Resources[0].URI)
}

func TestServer_ResourcesRead_ValidURI(t *testing.T) {
	s := makeServerWithResources(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("resources/read", 1, map[string]any{
		"uri": "file:///schema.json",
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result ResourceReadResult
	require.NoError(t, json.Unmarshal(data, &result))
	require.Len(t, result.Contents, 1)
	assert.Equal(t, `{"type":"object"}`, result.Contents[0].Text)
	assert.Equal(t, "application/json", result.Contents[0].MimeType)
}

func TestServer_ResourcesRead_NotFound(t *testing.T) {
	s := makeServerWithResources(t)
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("resources/read", 1, map[string]any{
		"uri": "file:///nonexistent",
	}))
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Contains(t, resp.Error.Message, "resource not found")
}

// ---------------------------------------------------------------------------
// Group 8 — MCP auth (3 tests)
// ---------------------------------------------------------------------------

func TestServer_Auth_RejectsUnauthenticated(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeAddTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{
		Name:    "auth-server",
		Version: "1.0.0",
		Tools:   registry,
		Auth:    "api_key",
	})
	s.SetAPIKey("secret-key-123")
	initServer(t, s)

	// Request without auth token → rejected
	resp := s.HandleRequest(makeRequest("tools/list", 1, nil))
	require.NotNil(t, resp)
	require.NotNil(t, resp.Error)
	assert.Contains(t, resp.Error.Message, "authentication required")
}

func TestServer_Auth_AcceptsValidKey(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeAddTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{
		Name:    "auth-server",
		Version: "1.0.0",
		Tools:   registry,
		Auth:    "api_key",
	})
	s.SetAPIKey("secret-key-123")
	initServer(t, s)

	// Request with valid auth token → accepted
	req := makeRequest("tools/list", 1, nil)
	req.AuthToken = "secret-key-123"
	resp := s.HandleRequest(req)
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)
}

func TestServer_Auth_InitializeSkipsAuth(t *testing.T) {
	registry := tool.NewRegistry()
	schema, fn := makeAddTool()
	require.NoError(t, registry.Register(schema, fn))
	s := NewServer(ServerConfig{
		Name:    "auth-server",
		Version: "1.0.0",
		Tools:   registry,
		Auth:    "api_key",
	})
	s.SetAPIKey("secret-key-123")

	// Initialize should work without auth token
	resp := s.HandleRequest(makeRequest("initialize", 1, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)
}

func TestServer_ResourcesCap_AdvertisedWhenPresent(t *testing.T) {
	s := makeServerWithResources(t)
	resp := s.HandleRequest(makeRequest("initialize", 1, map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}))
	require.NotNil(t, resp)
	require.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result InitializeResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.NotNil(t, result.Capabilities.Resources, "expected resources capability advertised")
}

func TestBuild_MCPBinary_RespondsToInitialize(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	yoruBin := buildYoruCLI(t, root)

	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "math.yr")
	yoruSrc := `tool Add {
  description: "Add two numbers"
  input {
    a: Int,
    b: Int,
  }
  output: Int
  effect: []
  fn run(self, i: Add.Input) -> Int {
    i.a + i.b
  }
}

mcp MathServer {
  name: "math-server"
  version: "1.0.0"
  tools: [Add]
  transport: .stdio
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(yoruSrc), 0644))

	outBin := filepath.Join(srcDir, "math-server")
	cmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build failed: %s", string(out))

	// Run the binary and send initialize request
	mcpCmd := exec.Command(outBin)
	stdin, err := mcpCmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := mcpCmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, mcpCmd.Start())

	// Send initialize
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}` + "\n"
	_, err = io.WriteString(stdin, initReq)
	require.NoError(t, err)

	// Read response
	scanner := bufio.NewScanner(stdout)
	require.True(t, scanner.Scan())
	line := scanner.Text()

	var resp Response
	require.NoError(t, json.Unmarshal([]byte(line), &resp))
	assert.Nil(t, resp.Error)

	data, _ := json.Marshal(resp.Result)
	var result InitializeResult
	require.NoError(t, json.Unmarshal(data, &result))
	assert.Equal(t, "math-server", result.ServerInfo.Name)
	assert.Equal(t, "1.0.0", result.ServerInfo.Version)

	_ = stdin.Close()
	_ = mcpCmd.Wait()
}

// ---------------------------------------------------------------------------
// Session 30 — Outbound notification Publisher
//
// `Publisher` serializes both inbound responses and outbound notifications
// onto a single channel, drained by ONE writer goroutine — prevents
// byte-interleave on stdout when concurrent senders exist. Pre-init
// buffering enforces the MCP spec rule that notifications must not be
// sent before `notifications/initialized`.
// ---------------------------------------------------------------------------

func makeTestPublisher(notifs []MCPNotificationDef) *Publisher {
	return NewPublisher(notifs)
}

func drainPublisher(t *testing.T, pub *Publisher, w io.Writer) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		pub.Run(w)
		close(done)
	}()
	return done
}

func TestMCPPublisher_NotificationFrameFormat(t *testing.T) {
	pub := makeTestPublisher([]MCPNotificationDef{
		{Name: "SourceUpdated", Params: []MCPNotificationParam{{Name: "path", Type: "String"}}},
	})
	pub.MarkInitialized()

	var buf bytes.Buffer
	done := drainPublisher(t, pub, &buf)

	err := pub.Publish("SourceUpdated", json.RawMessage(`{"path":"/x"}`))
	require.NoError(t, err)

	pub.Stop()
	<-done

	line := strings.TrimSpace(buf.String())
	assert.Equal(t,
		`{"jsonrpc":"2.0","method":"notifications/SourceUpdated","params":{"path":"/x"}}`,
		line,
		"frame format must be exact JSON-RPC notification")
}

func TestMCPPublisher_SerializedWriter_NoInterleaveUnderConcurrency(t *testing.T) {
	pub := makeTestPublisher([]MCPNotificationDef{{Name: "Event"}})
	pub.MarkInitialized()

	var buf bytes.Buffer
	done := drainPublisher(t, pub, &buf)

	const N = 100
	var wg sync.WaitGroup
	wg.Add(2 * N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			params := json.RawMessage(fmt.Sprintf(`{"i":%d}`, i))
			_ = pub.Publish("Event", params)
		}()
		go func() {
			defer wg.Done()
			frame := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"x":%d}}`, i, i))
			_ = pub.EnqueueRaw(frame)
		}()
	}
	wg.Wait()
	pub.Stop()
	<-done

	scanner := bufio.NewScanner(&buf)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	count := 0
	for scanner.Scan() {
		var any map[string]any
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &any),
			"line %q must be valid standalone JSON", scanner.Text())
		count++
	}
	require.NoError(t, scanner.Err())
	assert.Equal(t, 2*N, count, "every frame must appear on its own line, no interleave")
}

func TestMCPPublisher_PreInitBufferDrainsOnInitialized(t *testing.T) {
	pub := makeTestPublisher([]MCPNotificationDef{{Name: "Event"}})

	var buf bytes.Buffer
	done := drainPublisher(t, pub, &buf)

	// 3 publishes pre-init — must succeed (buffered) but not yet emitted
	for i := 0; i < 3; i++ {
		err := pub.Publish("Event", json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)))
		require.NoError(t, err, "pre-init publish should buffer, not error")
	}

	// Trigger drain
	pub.MarkInitialized()
	pub.Stop()
	<-done

	count := 0
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line != "" {
			count++
		}
	}
	assert.Equal(t, 3, count, "all 3 pre-init frames should drain after MarkInitialized")
}

func TestMCPPublisher_PreInitBufferOverflow_ReturnsErr(t *testing.T) {
	pub := makeTestPublisher([]MCPNotificationDef{{Name: "Event"}})

	// Default pre-init buffer cap is 16. Fill it.
	for i := 0; i < 16; i++ {
		err := pub.Publish("Event", json.RawMessage(`{}`))
		require.NoError(t, err, "publish %d should fit pre-init buffer", i)
	}

	// 17th should fail with mcp_not_initialized
	err := pub.Publish("Event", json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mcp_not_initialized",
		"buffer overflow should surface mcp_not_initialized")
}

func TestMCPPublisher_UnknownMethod_ReturnsErr(t *testing.T) {
	pub := makeTestPublisher([]MCPNotificationDef{{Name: "Event"}})
	pub.MarkInitialized()

	err := pub.Publish("WrongName", json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mcp_notify_unknown_method")
}

// ---------------------------------------------------------------------------
// Session 30 — End-to-end build + outbound notification (2 tests)
// ---------------------------------------------------------------------------

func TestBuildMCP_WithNotifications_BinaryCompilesAndInitializes(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	yoruBin := buildYoruCLI(t, root)

	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "notif_server.yr")
	yoruSrc := `mcp NotifServer {
  name: "notif-server"
  version: "1.0.0"
  tools: []
  transport: .stdio
  notifications: [SourceUpdated(path: String)]
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(yoruSrc), 0644))

	outBin := filepath.Join(srcDir, "notif-server")
	cmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build with notifications failed: %s", string(out))

	mcpCmd := exec.Command(outBin)
	stdin, err := mcpCmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := mcpCmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, mcpCmd.Start())

	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}` + "\n"
	_, err = io.WriteString(stdin, initReq)
	require.NoError(t, err)

	scanner := bufio.NewScanner(stdout)
	require.True(t, scanner.Scan(), "initialize response should arrive")
	var resp Response
	require.NoError(t, json.Unmarshal([]byte(scanner.Text()), &resp))
	assert.Nil(t, resp.Error)

	_ = stdin.Close()
	_ = mcpCmd.Wait()
}

func TestE2E_ToolBodyEmits_ClientReceivesNotification(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	yoruBin := buildYoruCLI(t, root)

	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "emit_server.yr")
	yoruSrc := `tool Ping {
  description: "Emits an event and returns ack"
  input { msg: String, }
  output: String
  effect: []
  fn run(self, i: Ping.Input) -> String {
    mcp_notify("Heartbeat", { msg: i.msg })
    "ack"
  }
}

mcp EmitServer {
  name: "emit-server"
  version: "1.0.0"
  tools: [Ping]
  transport: .stdio
  notifications: [Heartbeat(msg: String)]
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(yoruSrc), 0644))

	outBin := filepath.Join(srcDir, "emit-server")
	cmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build failed: %s", string(out))

	mcpCmd := exec.Command(outBin)
	stdin, err := mcpCmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := mcpCmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, mcpCmd.Start())
	defer func() {
		_ = stdin.Close()
		_ = mcpCmd.Wait()
	}()

	// Initialize handshake (server must not emit before initialized).
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}` + "\n"
	_, err = io.WriteString(stdin, initReq)
	require.NoError(t, err)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	require.True(t, scanner.Scan(), "initialize response")

	// Signal initialized so notifications drain.
	initNotif := `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	_, err = io.WriteString(stdin, initNotif)
	require.NoError(t, err)

	// Call the tool — the body emits a Heartbeat notification AND returns "ack".
	toolReq := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"Ping","arguments":{"msg":"hello"}}}` + "\n"
	_, err = io.WriteString(stdin, toolReq)
	require.NoError(t, err)

	// Expect TWO frames in some order: a notification + a response.
	var sawNotif, sawResponse bool
	for i := 0; i < 2 && scanner.Scan(); i++ {
		raw := scanner.Text()
		var generic map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &generic), "frame must be valid JSON: %s", raw)

		if method, ok := generic["method"].(string); ok && method == "notifications/Heartbeat" {
			sawNotif = true
			params, _ := generic["params"].(map[string]any)
			assert.Equal(t, "hello", params["msg"], "notification carries the emit payload")
			continue
		}
		if id, ok := generic["id"].(float64); ok && int(id) == 2 {
			sawResponse = true
			continue
		}
	}
	assert.True(t, sawNotif, "client should receive the Heartbeat notification from tool body")
	assert.True(t, sawResponse, "client should also receive the tools/call response")
}
