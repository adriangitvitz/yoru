package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Binary audit trails (close-governance-bypasses, spec binary-audit-trail):
// all three build targets honor YORU_AUDIT / YORU_AUDIT_FILE with the same
// semantics as `yoru run` — streaming JSONL when a file is set, stderr
// summary otherwise, loud failure on an unopenable path.

func buildBinaryForAudit(t *testing.T, target string, src string) string {
	t.Helper()
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "app.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "app")

	r := runYoru(t, []string{"build", "--target", target, "--output", binPath, srcPath}, "")
	require.Equal(t, 0, r.exitCode, "build failed: stderr=%s", r.stderr)
	return binPath
}

func runBinaryWithEnv(t *testing.T, binPath string, extraEnv map[string]string) string {
	t.Helper()
	cmd := exec.Command(binPath)
	env := os.Environ()
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, _ := cmd.CombinedOutput()
	return string(out)
}

const auditDenialSrc = `
capability admin {}
tool Delete {
  description: "d"
  input { id: String }
  output: String
  capability: [.admin]
  effect: []
  fn run(self, i: Delete.Input) -> String { "deleted " + i.id }
}
let denied = Delete.run(id: "U-1")
`

func TestCLI_Build_CLITarget_EmitsAuditTrail(t *testing.T) {
	binPath := buildBinaryForAudit(t, "cli", auditDenialSrc)
	trailPath := filepath.Join(t.TempDir(), "trail.jsonl")

	runBinaryWithEnv(t, binPath, map[string]string{
		"YORU_AUDIT":      "req-1",
		"YORU_AUDIT_FILE": trailPath,
	})

	data, err := os.ReadFile(trailPath)
	require.NoError(t, err, "trail file must exist after binary run")
	entries, perr := audit.ParseTrail(data)
	require.NoError(t, perr)
	require.Len(t, entries, 1)
	assert.Equal(t, "req-1", entries[0].CorrelationID)
	assert.Equal(t, "denied", string(entries[0].Decision))
	assert.Equal(t, "admin", entries[0].DeniedCap)
	assert.Equal(t, -1, audit.VerifyEntries(entries))
}

func TestCLI_Build_CLITarget_MissingAuditFile_FailsLoudly(t *testing.T) {
	src := "println(\"hi\")\n"
	binPath := buildBinaryForAudit(t, "cli", src)

	badPath := filepath.Join(t.TempDir(), "no-such-dir", "trail.jsonl")
	out := runBinaryWithEnv(t, binPath, map[string]string{
		"YORU_AUDIT":      "1",
		"YORU_AUDIT_FILE": badPath,
	})
	assert.Contains(t, out, badPath, "binary must fail naming the unopenable path")
}

func TestCLI_Build_CLITarget_NoAuditEnv_UnchangedBehavior(t *testing.T) {
	src := "fn main() { println(\"hello\") }\n"
	binPath := buildBinaryForAudit(t, "cli", src)
	out := runBinaryWithEnv(t, binPath, nil)
	assert.Contains(t, out, "hello")
}

func TestCLI_Build_CLITarget_StderrSummaryWithoutFile(t *testing.T) {
	binPath := buildBinaryForAudit(t, "cli", auditDenialSrc)
	out := runBinaryWithEnv(t, binPath, map[string]string{
		"YORU_AUDIT": "stderr-demo",
	})
	assert.Contains(t, out, "governance audit trail")
	assert.Contains(t, out, "chain intact")
}
