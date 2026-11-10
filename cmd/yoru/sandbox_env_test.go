package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pyEnvProbe = `import os, json
import yoru_sdk as yoru

def probe(inp):
    home = os.environ.get("HOME", "")
    return json.dumps({
        "env": sorted(os.environ.keys()),
        "home": home,
        "home_entries": sorted(os.listdir(home)) if home and os.path.isdir(home) else None,
    })

yoru.run(probe)
`

type envProbe struct {
	Env         []string `json:"env"`
	Home        string   `json:"home"`
	HomeEntries []string `json:"home_entries"`
}

func runEnvProbe(t *testing.T) envProbe {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	toolPath := filepath.Join(t.TempDir(), "probe.py")
	require.NoError(t, os.WriteFile(toolPath, []byte(pyEnvProbe), 0o644))

	interp := interpreter.NewInterpreter()
	res, err := interp.RunSandboxedTool([]string{"python3", toolPath},
		[]string{"PYTHONPATH=" + sdkPythonDir(t)}, "Probe", nil, &interpreter.ObjectVal{TypeName: "Input"})
	require.NoError(t, err)
	sv, ok := res.(*interpreter.StringVal)
	require.True(t, ok, "got %T %s", res, res.Inspect())
	var p envProbe
	require.NoError(t, json.Unmarshal([]byte(sv.V), &p))
	return p
}

func TestSandbox_GuestDoesNotInheritCredentialEnvironment(t *testing.T) {
	adc := filepath.Join(t.TempDir(), "adc.json")
	require.NoError(t, os.WriteFile(adc, []byte(`{"type":"authorized_user"}`), 0o600))
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adc)
	t.Setenv("CLOUDSDK_CONFIG", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
	t.Setenv("YORU_SIGNING_KEY", "00")

	p := runEnvProbe(t)

	for _, leaked := range []string{"GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CONFIG", "OPENROUTER_API_KEY", "AWS_SECRET_ACCESS_KEY", "YORU_SIGNING_KEY"} {
		assert.NotContains(t, p.Env, leaked)
	}
}

func TestSandbox_GuestEnvironmentIsTheAllowListPlusExplicitEntries(t *testing.T) {
	t.Setenv("SOME_UNRELATED_VAR", "x")

	p := runEnvProbe(t)

	allowed := map[string]bool{
		"PATH": true, "LANG": true, "LC_ALL": true, "LC_CTYPE": true, "TZ": true, "TMPDIR": true,
		"HOME": true, "PYTHONPATH": true,
	}
	for _, k := range p.Env {
		if k == "__CF_USER_TEXT_ENCODING" || k == "LC_CTYPE" {
			continue
		}
		assert.True(t, allowed[k], "unexpected variable %q reached the guest", k)
	}
	assert.Contains(t, p.Env, "PATH")
	assert.Contains(t, p.Env, "PYTHONPATH", "explicitly passed entries reach the guest")
	assert.NotContains(t, p.Env, "SOME_UNRELATED_VAR")
}

func TestSandbox_GuestHomeIsAFreshEmptyDirectory(t *testing.T) {
	p := runEnvProbe(t)

	parentHome, _ := os.UserHomeDir()
	assert.NotEqual(t, parentHome, p.Home, "the guest must not resolve ~ to the operator's home (gcloud ADC lives under it)")
	assert.NotEmpty(t, p.Home)
	assert.Empty(t, p.HomeEntries)
	_, err := os.Stat(p.Home)
	assert.True(t, os.IsNotExist(err), "the per-invocation home is removed after the run")
}
