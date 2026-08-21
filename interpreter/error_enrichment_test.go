package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Error payload enrichment (agent-observability, D5): agent-produced Error
// objects gain optional context fields (turns, tool) alongside kind and
// message. Existing e.kind / e.message access is unchanged.

func TestMakeErrResult_WithFields_AttachesContext(t *testing.T) {
	ev := makeErrResultWithFields("agent_output_invalid",
		"agent reply could not be validated",
		errField{"turns", &IntVal{V: 3}},
		errField{"tool", &StringVal{V: "SearchOrders"}},
	)

	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Err", ev.Variant)

	errObj, ok := ev.Fields["error"].(*ObjectVal)
	require.True(t, ok)

	// Original fields intact.
	kind, ok := errObj.Fields["kind"].(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "agent_output_invalid", kind.V)

	msg, ok := errObj.Fields["message"].(*StringVal)
	require.True(t, ok)
	assert.Contains(t, msg.V, "could not be validated")

	// New context fields present.
	turns, ok := errObj.Fields["turns"].(*IntVal)
	require.True(t, ok, "turns field must be an Int")
	assert.Equal(t, int64(3), turns.V)

	tool, ok := errObj.Fields["tool"].(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "SearchOrders", tool.V)
}

func TestMakeErrResult_Plain_HasNoContextFields(t *testing.T) {
	ev := makeErrResult("capability_denied", "nope")
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Len(t, errObj.Fields, 2, "plain errors keep exactly kind+message")
	_, hasTurns := errObj.Fields["turns"]
	assert.False(t, hasTurns)
}

func TestAgentOutputInvalid_CarriesTurnCount(t *testing.T) {
	// The output-invalid exhaustion site attaches the turn count at which
	// retries ran out (bridge passes turns through errField).
	enriched := makeErrResultWithFields("agent_output_invalid", "x", errField{"turns", &IntVal{V: 4}})
	errObj := enriched.Fields["error"].(*ObjectVal)
	turns := errObj.Fields["turns"].(*IntVal)
	assert.Equal(t, int64(4), turns.V)
}

// failingOutputClient returns prose that can never satisfy an output schema.
type failingOutputClient struct{}

func (failingOutputClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	return agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: "I am prose, not JSON"}},
		StopReason: "end_turn",
	}, nil
}
