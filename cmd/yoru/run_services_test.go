package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func getEventually(t *testing.T, url string) string {
	t.Helper()
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = http.Get(url); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NoError(t, err, "no answer from %s", url)
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestCLI_Run_StartsEveryService(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "two.yr")
	require.NoError(t, os.WriteFile(src, []byte(`
fn a(req: Request) -> Response { ok("from A") }
fn b(req: Request) -> Response { ok("from B") }
service A {
  GET "/" -> a
  transport: .http(port: 19881)
}
service B {
  GET "/" -> b
  transport: .http(port: 19882)
}
`), 0o644))
	cmd := exec.Command(yoruBin, "run", src)
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill() }()

	assert.Equal(t, `"from A"`, getEventually(t, "http://127.0.0.1:19881/"))
	assert.Equal(t, `"from B"`, getEventually(t, "http://127.0.0.1:19882/"))
}

func TestCLI_Run_ServicesOnTheSamePort_Rejected(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "clash.yr")
	require.NoError(t, os.WriteFile(src, []byte("fn a(req: Request) -> Response { ok(1) }\nservice A {\n  GET \"/\" -> a\n  transport: .http(port: 19883)\n}\nservice B {\n  GET \"/\" -> a\n  transport: .http(port: 19883)\n}\n"), 0o644))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, yoruBin, "run", src).CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(out), "service error: services 'A' and 'B' both listen on :19883")
}
