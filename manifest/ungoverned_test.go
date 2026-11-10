package manifest

import (
	"encoding/json"
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const ungovernedSrc = `
tool Legacy {
  description: "d"
  input { x: String }
  output: String
  ungoverned: "wraps the billing SDK; tracked in OPS-12"
  fn run(self, i: Legacy.Input) -> String { i.x }
}
tool Pure {
  description: "d"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: Pure.Input) -> String { i.x }
}
`

func TestManifest_RecordsUngovernedReason(t *testing.T) {
	m, err := FromSource(ungovernedSrc)
	require.NoError(t, err)

	assert.Equal(t, "wraps the billing SDK; tracked in OPS-12", find(m, "tool", "Legacy").Ungoverned)
	assert.Equal(t, "", find(m, "tool", "Pure").Ungoverned)
}

func TestManifest_GovernedTool_SerializesWithoutUngovernedField(t *testing.T) {
	m, err := FromSource(ungovernedSrc)
	require.NoError(t, err)
	raw, err := json.Marshal(find(m, "tool", "Pure"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "ungoverned")
}

func TestManifest_UngovernedReasonIsSigned(t *testing.T) {
	m, err := FromSource(ungovernedSrc)
	require.NoError(t, err)
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))

	find(m, "tool", "Pure").Ungoverned = "slipped in after review"

	assert.False(t, m.Verify(), "opting a tool out after signing must fail verification")
}

func TestManifest_FromProgramsAndFromProgram_Agree(t *testing.T) {
	src := ungovernedSrc + `
capability Publish { effect: [HTTP], allow_flow: [.untrusted] }
`
	single, err := FromSource(src)
	require.NoError(t, err)
	prog := parseForTest(t, src)

	multi := FromPrograms([]*parser.Program{prog})

	assert.Equal(t, single.Constructs, multi.Constructs)
	assert.Equal(t, single.Capabilities, multi.Capabilities)
}

func parseForTest(t *testing.T, src string) *parser.Program {
	t.Helper()
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	require.Empty(t, p.Errors())
	return prog
}

func TestManifest_RecordsImportedMCPToolsAsConstructs(t *testing.T) {
	m, err := FromSource(`mcp_import Linear { command: ["linear-mcp"] tools { search_issues { effect: [HTTP] } } }`)
	require.NoError(t, err)

	c := find(m, "tool", "Linear.search_issues")
	require.NotNil(t, c)
	assert.Equal(t, []string{"HTTP"}, c.Effects)
}

func TestManifest_MCPPinsAreSigned(t *testing.T) {
	m, err := FromSource(`mcp_import Linear { command: ["linear-mcp"] tools { search_issues { effect: [HTTP] } } }`)
	require.NoError(t, err)
	m.MCPPins = map[string]map[string]string{"Linear": {"search_issues": "aaaa"}}
	key, err := NewEphemeralKey()
	require.NoError(t, err)
	require.NoError(t, m.Sign(key))
	require.True(t, m.Verify())

	m.MCPPins["Linear"]["search_issues"] = "bbbb"

	assert.False(t, m.Verify(), "re-pinning after signing must fail verification")
}
