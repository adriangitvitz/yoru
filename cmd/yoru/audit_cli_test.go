package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTrail(t *testing.T, entries []audit.Entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trail.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	for _, e := range entries {
		line, err := json.Marshal(e)
		require.NoError(t, err)
		_, err = f.WriteString(string(line) + "\n")
		require.NoError(t, err)
	}
	require.NoError(t, f.Close())
	return path
}

func buildTrail(t *testing.T, n int) []audit.Entry {
	t.Helper()
	tr := audit.New("cli-test")
	var out []audit.Entry
	for i := 0; i < n; i++ {
		out = append(out, tr.Append(audit.Entry{
			Tool:           []string{"ReadFile", "WriteFile", "SearchOrders"}[i%3],
			AvailableTools: []string{"ReadFile", "WriteFile", "SearchOrders"},
			Effects:        []string{"FS"},
			Decision:       audit.Allowed,
			Context:        audit.Context{Agent: "cli"},
		}))
	}
	return out
}

func TestCLI_AuditVerify_IntactTrail(t *testing.T) {
	path := writeTrail(t, buildTrail(t, 3))
	r := runYoru(t, []string{"audit", "verify", path}, "")
	assert.Equal(t, 0, r.exitCode, "stderr: %s", r.stderr)
	assert.Contains(t, r.stdout+r.stderr, "3 entries")
	assert.Contains(t, r.stdout+r.stderr, "intact")
}

func TestCLI_AuditVerify_TamperedTrailFails(t *testing.T) {
	entries := buildTrail(t, 3)
	path := writeTrail(t, entries)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	tampered := replaceOnce(string(data), `"tool":"WriteFile"`, `"tool":"EVIL"`)
	require.NotEqual(t, string(data), tampered)
	require.NoError(t, os.WriteFile(path, []byte(tampered), 0o644))

	r := runYoru(t, []string{"audit", "verify", path}, "")
	assert.NotEqual(t, 0, r.exitCode)
	out := r.stdout + r.stderr
	assert.Contains(t, out, "BROKEN")
	assert.Contains(t, out, "seq 1")
}

func TestCLI_AuditVerify_MissingFileFails(t *testing.T) {
	r := runYoru(t, []string{"audit", "verify", filepath.Join(t.TempDir(), "nope.jsonl")}, "")
	assert.NotEqual(t, 0, r.exitCode)
}

func TestCLI_AuditShow_RendersEntries(t *testing.T) {
	tr := audit.New("show-test")
	e0 := tr.Append(audit.Entry{
		Tool:           "ReadFile",
		AvailableTools: []string{"ReadFile"},
		Effects:        []string{"FS"},
		Decision:       audit.Allowed,
		Context:        audit.Context{Agent: "cli"},
	})
	e1 := tr.Append(audit.Entry{
		Tool:           "WriteFile",
		AvailableTools: []string{"ReadFile", "WriteFile"},
		Effects:        []string{"FS"},
		Decision:       audit.Denied,
		DeniedCap:      ".admin",
		Context:        audit.Context{Agent: "cli"},
	})
	path := writeTrail(t, []audit.Entry{e0, e1})

	r := runYoru(t, []string{"audit", "show", path}, "")
	assert.Equal(t, 0, r.exitCode, "stderr: %s", r.stderr)
	out := r.stdout + r.stderr
	assert.Contains(t, out, "allowed")
	assert.Contains(t, out, "denied")
	assert.Contains(t, out, ".admin", "denied entries include the denied capability")
	assert.Contains(t, out, "ReadFile")
	assert.Contains(t, out, "WriteFile")
}

func replaceOnce(s, old, new string) string {
	idx := indexOf(s, old)
	if idx < 0 {
		return s
	}
	return s[:idx] + new + s[idx+len(old):]
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
