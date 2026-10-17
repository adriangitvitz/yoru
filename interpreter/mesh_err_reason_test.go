package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMeshErr_PropagatesMessageAsReason(t *testing.T) {
	errVal := makeErrResultWithFields("agent_error",
		"agent exceeded max_turns (4)",
		errField{"turns", &IntVal{V: 4}})

	out := propagateAsMeshErr(0, "Researcher", errVal)
	ev, ok := out.(*EnumVal)
	require.True(t, ok)
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Err", ev.Variant)
	meshObj := ev.Fields["error"].(*ObjectVal)
	require.Equal(t, "MeshError", meshObj.TypeName)

	reason := meshObj.Fields["reason"].(*StringVal)
	assert.Equal(t, "agent exceeded max_turns (4)", reason.V,
		"the Error's message must surface as the MeshError reason")

	kind := meshObj.Fields["kind"].(*StringVal)
	assert.Equal(t, "agent_error", kind.V)

	stage := meshObj.Fields["stage"].(*IntVal)
	assert.Equal(t, int64(0), stage.V)

	agentName := meshObj.Fields["agent"].(*StringVal)
	assert.Equal(t, "Researcher", agentName.V)
}

func TestMeshErr_LegacyReasonField_StillRead(t *testing.T) {
	errVal := makeErrResultWithFields("circuit_open", "ctx",
		errField{"reason", &StringVal{V: "breaker open"}})
	errVal.Fields["error"].(*ObjectVal).Fields["message"] = &StringVal{V: ""}

	out := propagateAsMeshErr(1, "Draftsman", errVal)
	ev := out.(*EnumVal)
	reason := ev.Fields["error"].(*ObjectVal).Fields["reason"].(*StringVal)
	assert.Equal(t, "breaker open", reason.V,
		"legacy reason field still surfaces when message is empty")
}

func TestMeshErr_NonResultSubject_BecomesMeshInternal(t *testing.T) {
	out := propagateAsMeshErr(2, "X", &StringVal{V: "not a result"})
	ev := out.(*EnumVal)
	assert.Equal(t, "mesh_internal", ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V)
}
