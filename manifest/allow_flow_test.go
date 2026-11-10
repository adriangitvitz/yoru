package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const allowFlowSrc = `
capability Publish { effect: [HTTP], allow_flow: [.untrusted, .private] }
capability Plain { effect: [DB] }
`

func grantNamed(m *Manifest, name string) *Grant {
	for i := range m.Capabilities {
		if m.Capabilities[i].Name == name {
			return &m.Capabilities[i]
		}
	}
	return nil
}

func TestManifest_RecordsAllowFlowSorted(t *testing.T) {
	m, err := FromSource(allowFlowSrc)
	require.NoError(t, err)

	assert.Equal(t, []string{"private", "untrusted"}, grantNamed(m, "Publish").AllowFlow)
	assert.Nil(t, grantNamed(m, "Plain").AllowFlow)
	assert.Equal(t, "1", m.SchemaVersion)
}

func TestManifest_GrantWithoutAllowFlow_SerializesWithoutTheField(t *testing.T) {
	m, err := FromSource(`capability Plain { effect: [DB] }`)
	require.NoError(t, err)
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "allow_flow")
}

func TestManifest_AllowFlowIsSigned(t *testing.T) {
	m, err := FromSource(allowFlowSrc)
	require.NoError(t, err)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	require.True(t, m.Verify())

	grantNamed(m, "Plain").AllowFlow = []string{"private"}

	assert.False(t, m.Verify(), "widening a grant's allow_flow after signing must fail verification")
}

func TestManifest_LoadAndVerify_TamperedAllowFlow_FailsClosed(t *testing.T) {
	m, err := FromSource(allowFlowSrc)
	require.NoError(t, err)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	raw, err := m.Marshal()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "m.json")
	tampered := strings.Replace(string(raw), "\"private\",\n        \"untrusted\"", "\"private\"", 1)
	require.NotEqual(t, string(raw), tampered, "fixture must contain the allow_flow list")
	require.NoError(t, os.WriteFile(path, []byte(tampered), 0o644))

	_, err = LoadAndVerify(path, m.PublicKey)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}
