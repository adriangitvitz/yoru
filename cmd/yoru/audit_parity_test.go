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

// Parity test (close-governance-bypasses, task 1.5): the same program +
// audit env must produce equivalent trails via `yoru run` and via the
// built CLI binary — same entry count, same tool/decision/denied-cap
// fields. Timestamps and correlation ids may differ by design.
func TestCLI_AuditTrail_Parity_RunVsBinary(t *testing.T) {
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "app.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(auditDenialSrc), 0o644))

	// Path 1: yoru run.
	runTrail := filepath.Join(tmp, "run.jsonl")
	runCmd := exec.Command(yoruBin, "run", srcPath)
	runCmd.Env = append(os.Environ(),
		"YORU_AUDIT=parity-run",
		"YORU_AUDIT_FILE="+runTrail,
	)
	runOut, _ := runCmd.CombinedOutput()
	runData, err := os.ReadFile(runTrail)
	require.NoError(t, err, "yoru run must write the trail; out: %s", runOut)

	// Path 2: built binary.
	binPath := filepath.Join(tmp, "app")
	rb := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")
	require.Equal(t, 0, rb.exitCode, "build failed: %s", rb.stderr)
	binTrail := filepath.Join(tmp, "bin.jsonl")
	runBinaryWithEnv(t, binPath, map[string]string{
		"YORU_AUDIT":      "parity",
		"YORU_AUDIT_FILE": binTrail,
	})
	binData, err := os.ReadFile(binTrail)
	require.NoError(t, err)

	runEntries, err1 := audit.ParseTrail(runData)
	binEntries, err2 := audit.ParseTrail(binData)
	require.NoError(t, err1)
	require.NoError(t, err2)

	require.Len(t, runEntries, 1)
	require.Len(t, binEntries, 1)
	ru, bi := runEntries[0], binEntries[0]
	assert.Equal(t, ru.Tool, bi.Tool)
	assert.Equal(t, ru.Decision, bi.Decision)
	assert.Equal(t, ru.DeniedCap, bi.DeniedCap)
	assert.Equal(t, ru.Capabilities, bi.Capabilities)
	assert.Equal(t, -1, audit.VerifyEntries(runEntries))
	assert.Equal(t, -1, audit.VerifyEntries(binEntries))
}
