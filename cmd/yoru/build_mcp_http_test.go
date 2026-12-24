package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLI_Build_UnknownFlag_IsRejected(t *testing.T) {
	r := runYoru(t, []string{"build", "--target", "mcp", "--ouptut", "x", "a.yr"}, "")
	assert.Equal(t, 1, r.exitCode)
	assert.Contains(t, r.stderr, "yoru build: unknown flag --ouptut")
}

func TestCLI_Build_MCPHTTPTarget_ServesWithAPIKey_ShortOutputFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "calc.yr")
	src := `
tool Add {
  description: "Add two integers."
  input {
    a: Int,
    b: Int = 1,
  }
  output: Int
  effect: []
  fn run(self, i: Add.Input) -> Int { i.a + i.b }
}

mcp Calc {
  name: "calc"
  version: "1.0.0"
  tools: [Add]
  transport: .http(port: 19878)
  auth: .api_key
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))
	outBin := filepath.Join(srcDir, "calc-mcp")
	buildCmd := exec.Command(yoruBin, "build", "--target", "mcp", "-o", outBin, srcFile)
	buildCmd.Dir = root
	out, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "build failed: %s", out)

	srv := exec.Command(outBin)
	srv.Env = append(os.Environ(), "YORU_MCP_API_KEY=k3y")
	require.NoError(t, srv.Start())
	defer func() { _ = srv.Process.Kill() }()

	c := mcp.NewHTTPClient("http://127.0.0.1:19878", "k3y", nil)
	for i := 0; i < 50; i++ {
		if err = c.Initialize("test"); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NoError(t, err, "server never came up")
	tools, err := c.ListTools()
	require.NoError(t, err)
	require.Len(t, tools, 1)
	limit, _ := json.Marshal(tools[0].InputSchema.Properties["b"])
	assert.JSONEq(t, `{"type":"integer","default":1}`, string(limit))
	res, err := c.CallTool("Add", json.RawMessage(`{"a": 4}`))
	require.NoError(t, err)
	assert.Equal(t, "5", res.Content[0].Text)

	denied := mcp.NewHTTPClient("http://127.0.0.1:19878", "", nil)
	assert.ErrorContains(t, denied.Initialize("test"), "http 401")
}

func TestCLI_Build_MCPHTTPTarget_APIKeyUnset_FailsLoudly(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "calc.yr")
	src := "tool Add {\n  description: \"add\"\n  input { a: Int }\n  output: Int\n  effect: []\n  fn run(self, i: Add.Input) -> Int { i.a }\n}\nmcp Calc {\n  name: \"calc\"\n  version: \"1\"\n  tools: [Add]\n  transport: .http(port: 19879)\n  auth: .api_key\n}\n"
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))
	outBin := filepath.Join(srcDir, "calc-mcp")
	buildCmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	buildCmd.Dir = root
	out, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "build failed: %s", out)

	run := exec.Command(outBin)
	run.Env = append(os.Environ(), "YORU_MCP_API_KEY=")
	out, err = run.CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(out), "auth .api_key needs the YORU_MCP_API_KEY environment variable")
}
