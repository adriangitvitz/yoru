package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The error-kind registry is the single source of truth for the documented
// taxonomy (D5). These tests keep it honest: sorted, unique, and every
// agent-bridge makeErrResult call site's kind present.

func TestErrorKindRegistry_SortedAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for i, k := range AgentBridgeErrorKinds {
		assert.False(t, seen[k.Kind], "duplicate kind %q", k.Kind)
		seen[k.Kind] = true
		if i > 0 {
			prev := AgentBridgeErrorKinds[i-1].Kind
			require.Less(t, prev, k.Kind, "registry must stay sorted by Kind (got %s before %s)", prev, k.Kind)
		}
		assert.NotEmpty(t, k.Site, "kind %q must name its producing site", k.Kind)
		assert.NotEmpty(t, k.Description, "kind %q must have a description", k.Kind)
	}
}

func TestErrorKindRegistry_CoversBridgeKinds(t *testing.T) {
	required := []string{
		"agent_crashed",
		"agent_error",
		"agent_output_invalid",
		"circuit_open",
		"chat_timeout",
		"llm_not_configured",
		"capability_denied",
		"capability_undeclared",
		"mesh_internal",
	}
	for _, kind := range required {
		_, ok := ErrorKindLookup(kind)
		assert.True(t, ok, "kind %q must be in the registry", kind)
	}
}

func TestErrorKindRegistry_PolicyKindsNotRetryable(t *testing.T) {
	for _, kind := range []string{"circuit_open", "llm_not_configured", "chat_timeout"} {
		k, ok := ErrorKindLookup(kind)
		require.True(t, ok)
		assert.False(t, k.RetryableByMesh, "%s must be marked non-retryable by mesh", kind)
	}
	retryable, ok := ErrorKindLookup("mesh_internal")
	require.True(t, ok)
	assert.True(t, retryable.RetryableByMesh)
}

func TestErrorKindRegistry_LookupUnknownKind(t *testing.T) {
	_, ok := ErrorKindLookup("no_such_kind")
	assert.False(t, ok)
}

func TestErrorKindRegistry_CoversMCPImportKinds(t *testing.T) {
	for _, kind := range []string{"mcp_import_failed", "mcp_tool_error", "mcp_tool_missing", "mcp_tool_pin_mismatch", "mcp_tool_unpinned"} {
		k, ok := ErrorKindLookup(kind)
		assert.True(t, ok, "kind %q must be in the registry", kind)
		if kind != "mcp_tool_error" {
			assert.False(t, k.RetryableByMesh, "%q is a governance refusal", kind)
		}
	}
}
