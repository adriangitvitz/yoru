package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sdkPythonDir returns the repo's committed Python SDK directory.
func sdkPythonDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "sdk", "python")
}

const pyToolBody = `import yoru_sdk as yoru

def my_tool(inp):
    try:
        return yoru.effects.Crypto.sha256(inp["text"])
    except yoru.EffectDenied as e:
        return "DENIED:" + str(e)

yoru.run(my_tool)
`

// Governance Item 7: a Python-authored tool runs under Yoru governance — its
// effects route back through the gate and are trailed identically to native.
func TestSandbox_PythonTool_GovernedEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	tmp := t.TempDir()
	toolPath := filepath.Join(tmp, "tool.py")
	require.NoError(t, os.WriteFile(toolPath, []byte(pyToolBody), 0o644))
	env := []string{"PYTHONPATH=" + sdkPythonDir(t)}
	input := &interpreter.ObjectVal{TypeName: "Input", Fields: map[string]interpreter.Value{
		"text": &interpreter.StringVal{V: "hi"},
	}}

	sum := sha256.Sum256([]byte("hi"))
	wantHash := hex.EncodeToString(sum[:])

	t.Run("allowed effect performed and trailed", func(t *testing.T) {
		interp := interpreter.NewInterpreter()
		stdlib.InstallAll(interp, os.Stderr)
		tr := audit.New("py-run")
		interp.SetAuditTrail(tr)

		// The Python tool declared effect [Crypto].
		res, err := interp.RunSandboxedTool([]string{"python3", toolPath}, env, "PyHasher", []string{"Crypto"}, input)
		require.NoError(t, err)
		sv, ok := res.(*interpreter.StringVal)
		require.True(t, ok, "got %T", res)
		assert.Equal(t, wantHash, sv.V, "the Python tool hashed via Yoru's governed Crypto effect")

		entries := tr.Entries()
		require.Len(t, entries, 1)
		assert.Equal(t, "PyHasher", entries[0].Tool)
		assert.Equal(t, audit.Allowed, entries[0].Decision)
		assert.Equal(t, []string{"Crypto"}, entries[0].Effects)
	})

	t.Run("undeclared effect denied", func(t *testing.T) {
		interp := interpreter.NewInterpreter()
		stdlib.InstallAll(interp, os.Stderr)
		tr := audit.New("py-run")
		interp.SetAuditTrail(tr)

		// This time the tool did NOT declare Crypto — the broker denies it,
		// the native provider never runs, and the Python body sees the denial.
		res, err := interp.RunSandboxedTool([]string{"python3", toolPath}, env, "PyHasher", []string{"HTTP"}, input)
		require.NoError(t, err)
		sv, ok := res.(*interpreter.StringVal)
		require.True(t, ok, "got %T", res)
		assert.Contains(t, sv.V, "DENIED", "the Python body must see the governance denial")

		entries := tr.Entries()
		require.Len(t, entries, 1)
		assert.Equal(t, audit.Denied, entries[0].Decision)
	})
}
