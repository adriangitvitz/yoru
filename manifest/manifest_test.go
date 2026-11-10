package manifest

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleSrc = `
capability WebResearch { effect: [HTTP, JSON] }

tool Fetch {
  description: "d"
  input { url: String }
  output: String
  capability: [.WebResearch]
  effect: [HTTP, JSON]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}

pipeline Enrich {
  effect: [HTTP]
  source: List.of([1])
  |> sink: Collector.collect()
}

service API {
  effect: [DB]
  GET "/x" -> list_x
}

agent Runner {
  model: "m"
  tools: [Fetch]
  effect: [HTTP, JSON]
  capability: [.WebResearch]
}
`

func buildSample(t *testing.T) *Manifest {
	t.Helper()
	m, err := FromSource(sampleSrc)
	require.NoError(t, err)
	return m
}

func find(m *Manifest, kind, name string) *Construct {
	for i := range m.Constructs {
		if m.Constructs[i].Kind == kind && m.Constructs[i].Name == name {
			return &m.Constructs[i]
		}
	}
	return nil
}

func TestManifest_RecordsDeclaredSets(t *testing.T) {
	m := buildSample(t)

	tool := find(m, "tool", "Fetch")
	require.NotNil(t, tool)
	assert.Equal(t, []string{"HTTP", "JSON"}, tool.Effects)
	assert.Equal(t, []string{"WebResearch"}, tool.Capabilities)

	agent := find(m, "agent", "Runner")
	require.NotNil(t, agent)
	assert.Equal(t, []string{"HTTP", "JSON"}, agent.Effects)
	assert.Equal(t, []string{"WebResearch"}, agent.Capabilities)

	pipe := find(m, "pipeline", "Enrich")
	require.NotNil(t, pipe)
	assert.Equal(t, []string{"HTTP"}, pipe.Effects)

	svc := find(m, "service", "API")
	require.NotNil(t, svc)
	assert.Equal(t, []string{"DB"}, svc.Effects)

	require.Len(t, m.Capabilities, 1)
	assert.Equal(t, "WebResearch", m.Capabilities[0].Name)
	assert.Equal(t, []string{"HTTP", "JSON"}, m.Capabilities[0].Effects)
}

// Cred (AGENT-SUBSTRATE §4.2): the signed manifest must record the Cred
// effect exactly as declared — this is the claim a governed credential
// tool makes about itself.
func TestManifest_RecordsCredEffect(t *testing.T) {
	src := `
capability CloudRead { effect: [Cred, HTTP, JSON] }

tool FetchRun {
  description: "Fetch a run envelope by id."
  input { run_id: String }
  output: String
  capability: [.CloudRead]
  effect: [Cred, HTTP, JSON]
  fn run(self, i: FetchRun.Input) -> String {
    let tok = Cred.identity_token("https://svc.example.run.app")?
    let resp = HTTP.get("https://svc.example.run.app/runs/" + i.run_id, Map.of("Authorization", "Bearer " + tok))
    JSON.decode(resp.body, "RunEnvelope")
  }
}`
	m, err := FromSource(src)
	require.NoError(t, err)

	tool := find(m, "tool", "FetchRun")
	require.NotNil(t, tool)
	assert.Equal(t, []string{"Cred", "HTTP", "JSON"}, tool.Effects)
	assert.Equal(t, []string{"CloudRead"}, tool.Capabilities)

	require.Len(t, m.Capabilities, 1)
	assert.Equal(t, []string{"Cred", "HTTP", "JSON"}, m.Capabilities[0].Effects)
}

func TestManifest_SchemaVersionStamped(t *testing.T) {
	assert.Equal(t, SchemaVersion, buildSample(t).SchemaVersion)
}

func TestManifest_DeterministicOrdering(t *testing.T) {
	// Constructs sorted by (kind, name): agent, pipeline, service, tool.
	m := buildSample(t)
	kinds := make([]string, len(m.Constructs))
	for i, c := range m.Constructs {
		kinds[i] = c.Kind
	}
	assert.Equal(t, []string{"agent", "pipeline", "service", "tool"}, kinds)
}

func TestManifest_SignVerify_RoundTrip(t *testing.T) {
	m := buildSample(t)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))

	assert.NotEmpty(t, m.PublicKey)
	assert.NotEmpty(t, m.Signature)
	assert.True(t, m.Verify(), "freshly signed manifest must verify")
}

func TestManifest_TamperBreaksVerification(t *testing.T) {
	m := buildSample(t)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	require.True(t, m.Verify())

	// Edit a recorded effect after signing.
	find(m, "tool", "Fetch").Effects = []string{"HTTP", "JSON", "DB"}
	assert.False(t, m.Verify(), "a post-hoc edit must fail verification")
}

func TestManifest_KeyFromSeedHex_Deterministic(t *testing.T) {
	seed := "0000000000000000000000000000000000000000000000000000000000000001"
	k1, err := KeyFromSeedHex(seed)
	require.NoError(t, err)
	k2, err := KeyFromSeedHex(seed)
	require.NoError(t, err)

	m1 := buildSample(t)
	m2 := buildSample(t)
	require.NoError(t, m1.Sign(k1))
	require.NoError(t, m2.Sign(k2))
	// Same seed + same source → identical signature (reproducible builds).
	assert.Equal(t, m1.Signature, m2.Signature)
	assert.Equal(t, m1.PublicKey, m2.PublicKey)
}

func TestManifest_KeyFromSeedHex_RejectsBadSeed(t *testing.T) {
	_, err := KeyFromSeedHex("not-hex")
	assert.Error(t, err)
	_, err = KeyFromSeedHex("abcd") // too short
	assert.Error(t, err)
}

func writeSignedManifest(t *testing.T, dir string) (string, *Manifest) {
	t.Helper()
	m := buildSample(t)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	data, err := m.Marshal()
	require.NoError(t, err)
	path := dir + "/m.json"
	require.NoError(t, os.WriteFile(path, data, 0o644))
	return path, m
}

func TestManifest_LoadAndVerify_Valid(t *testing.T) {
	path, orig := writeSignedManifest(t, t.TempDir())
	m, err := LoadAndVerify(path, "")
	require.NoError(t, err)
	assert.Equal(t, orig.Signature, m.Signature)
}

func TestManifest_LoadAndVerify_TamperedFile_FailsClosed(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeSignedManifest(t, dir)
	// Edit the file bytes after signing.
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	tampered := strings.Replace(string(raw), `"HTTP"`, `"DB"`, 1)
	require.NoError(t, os.WriteFile(path, []byte(tampered), 0o644))

	_, err = LoadAndVerify(path, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "signature")
}

func TestManifest_LoadAndVerify_WrongVersion_FailsClosed(t *testing.T) {
	dir := t.TempDir()
	m := buildSample(t)
	m.SchemaVersion = "999"
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	data, err := m.Marshal()
	require.NoError(t, err)
	path := dir + "/m.json"
	require.NoError(t, os.WriteFile(path, data, 0o644))

	_, err = LoadAndVerify(path, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "version")
}

func TestManifest_LoadAndVerify_WrongTrustAnchor_FailsClosed(t *testing.T) {
	path, _ := writeSignedManifest(t, t.TempDir())
	_, err := LoadAndVerify(path, "deadbeef")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "trust anchor")
}
