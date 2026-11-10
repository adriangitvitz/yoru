package main

import (
	"fmt"
	"io"
	"strings"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// HTTP + MCP target audit-trail coverage (spec binary-audit-trail).

func TestCLI_Build_HTTPTarget_EmitsAuditTrail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "api.yr")

	src := `
capability admin {}

tool Delete {
  description: "d"
  input { id: String }
  output: String
  capability: [.admin]
  effect: []
  fn run(self, i: Delete.Input) -> String { "deleted " + i.id }
}

fn handle_delete(req: Request) -> Response {
  let denied = Delete.run(id: "U-1")
  ok("done")
}

service API {
  GET "/go" -> handle_delete
  transport: .http(port: 19877)
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))

	outBin := filepath.Join(srcDir, "api-server")
	buildCmd := exec.Command(yoruBin, "build", "--target", "http", "--output", outBin, srcFile)
	buildCmd.Dir = root
	out, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "build failed: %s", out)

	trailPath := filepath.Join(srcDir, "trail.jsonl")
	srvCmd := exec.Command(outBin)
	srvCmd.Env = append(os.Environ(),
		"YORU_AUDIT=http-req",
		"YORU_AUDIT_FILE="+trailPath,
	)
	require.NoError(t, srvCmd.Start())
	defer func() { _ = srvCmd.Process.Kill() }()

	// Wait for the server to listen.
	var resp *http.Response
	for i := 0; i < 50; i++ {
		resp, err = http.Get("http://127.0.0.1:19877/go")
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NoError(t, err, "server never came up")
	_ = resp.Body.Close()

	// Give the fsync a moment.
	time.Sleep(200 * time.Millisecond)

	data, err := os.ReadFile(trailPath)
	require.NoError(t, err, "HTTP binary must write the trail")
	entries, perr := audit.ParseTrail(data)
	require.NoError(t, perr)
	require.Len(t, entries, 1)
	assert.Equal(t, "http-req", entries[0].CorrelationID)
	assert.Equal(t, "denied", string(entries[0].Decision))
	assert.Equal(t, -1, audit.VerifyEntries(entries))
}

func TestCLI_Build_MCPTarget_EmitsAuditTrail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}
	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "srv.yr")

	src := `
capability admin {}

tool Delete {
  description: "d"
  input { id: String }
  output: String
  capability: [.admin]
  effect: []
  fn run(self, i: Delete.Input) -> String { "deleted " + i.id }
}

mcp OpsServer {
  tools: [Delete],
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))

	outBin := filepath.Join(srcDir, "ops-server")
	buildCmd := exec.Command(yoruBin, "build", "--target", "mcp", "--output", outBin, srcFile)
	buildCmd.Dir = root
	out, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "build failed: %s", out)

	trailPath := filepath.Join(srcDir, "trail.jsonl")
	// Drive the MCP stdio server with an initialize + tools/call sequence
	// that will be denied.
	stdin := fmt.Sprintf(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`+"\n"+
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"Delete","arguments":{"id":"U-1"}}}`+"\n")
	runCmd := exec.Command(outBin)
	runCmd.Env = append(os.Environ(),
		"YORU_AUDIT=mcp-req",
		"YORU_AUDIT_FILE="+trailPath,
	)
	runCmd.Stdin = newStringReader(stdin)
	out2, _ := runCmd.CombinedOutput()
	_ = out2

	data, err := os.ReadFile(trailPath)
	require.NoError(t, err, "MCP binary must write the trail; got: %s", out2)
	entries, perr := audit.ParseTrail(data)
	require.NoError(t, perr)
	require.Len(t, entries, 1)
	assert.Equal(t, "mcp-req", entries[0].CorrelationID)
	assert.Equal(t, "denied", string(entries[0].Decision))
	assert.Equal(t, -1, audit.VerifyEntries(entries))
}

func newStringReader(s string) io.Reader { return strings.NewReader(s) }
