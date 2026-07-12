package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// helper to build a stock text-reply CompletionResponse
func mkText(text string) agent.CompletionResponse {
	return agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: text}},
		StopReason: "end_turn",
	}
}

// ---------------------------------------------------------------------------
// Decl registration + collision (Layer 2)
// ---------------------------------------------------------------------------

func TestMesh_NameCollidesWithAgent_FailsAtLoad(t *testing.T) {
	interp := NewInterpreter()
	src := `
agent X { model: "test" system: "x" tools: [] }
mesh X { pipeline: [X] }
`
	_, err := interp.EvalSourceRaw(src)
	require.Error(t, err, "name collision must surface at load")
	assert.Contains(t, err.Error(), "collides")
}

func TestMesh_PipelineReferencesUndeclaredAgent_FailsAtLoad(t *testing.T) {
	interp := NewInterpreter()
	src := `mesh M { pipeline: [Ghost] }`
	_, err := interp.EvalSourceRaw(src)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "undeclared agent")
	assert.Contains(t, err.Error(), "Ghost")
}

// ---------------------------------------------------------------------------
// Runtime happy paths (Layer 3)
// ---------------------------------------------------------------------------

func TestMesh_SingleStage_DelegatesToAgent(t *testing.T) {
	mock := agent.NewMockClient(mkText("hello from A"))
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "test" system: "x" tools: [] }
mesh Solo { pipeline: [A] }
Solo.run("prompt")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "hello from A", ev.Fields["value"].(*StringVal).V)
}

func TestMesh_ThreeStage_ChainsOutputAsInput(t *testing.T) {
	mock := agent.NewMockClient(
		mkText("from A"),
		mkText("from B"),
		mkText("from C"),
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "ma" system: "x" tools: [] }
agent B { model: "mb" system: "x" tools: [] }
agent C { model: "mc" system: "x" tools: [] }
mesh Chain { pipeline: [A, B, C] }
Chain.run("initial")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "from C", ev.Fields["value"].(*StringVal).V)

	// Stage 1 sees "initial"; stage 2 sees stage-1's reply "from A";
	// stage 3 sees stage-2's reply "from B".
	require.Len(t, mock.Requests, 3)
	assert.Equal(t, "initial", mock.Requests[0].Messages[0].Content[0].Text)
	assert.Equal(t, "from A", mock.Requests[1].Messages[0].Content[0].Text)
	assert.Equal(t, "from B", mock.Requests[2].Messages[0].Content[0].Text)
}

// ---------------------------------------------------------------------------
// Runtime error paths (Layer 3)
// ---------------------------------------------------------------------------

func TestMesh_StageError_FailFast_ReturnsMeshError(t *testing.T) {
	// MockClient with 1 successful response then exhausted (forces
	// stage 2's chat to fail). Default policy is fail_fast.
	mock := agent.NewMockClient(mkText("from A"))
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "test" system: "x" tools: [] }
agent B { model: "test" system: "x" tools: [] }
mesh Brittle { pipeline: [A, B] }
Brittle.run("go")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	mesh := ev.Fields["error"].(*ObjectVal)
	require.Equal(t, "MeshError", mesh.TypeName)
	assert.Equal(t, int64(1), mesh.Fields["stage"].(*IntVal).V, "stage index of failure (0-based)")
	assert.Equal(t, "B", mesh.Fields["agent"].(*StringVal).V)
	assert.Equal(t, "agent_error", mesh.Fields["kind"].(*StringVal).V)
}

func TestMesh_StageError_Retry_RecoversAfterOneRetry(t *testing.T) {
	// Stage 2 attempt #1 will fail (mock exhausted after stage 1's
	// response). To exercise retry-recovers we need a mock that errors
	// once then succeeds for the SAME stage. Use sequenceMock from
	// agent_bridge_test.go.
	mock := &sequenceMock{seq: []sequenceEntry{
		// Stage 1: succeed
		{resp: mkText("from A")},
		// Stage 2 attempt 1: transport error
		{err: fmtErr("transient")},
		// Stage 2 attempt 2: success
		{resp: mkText("from B retry")},
	}}
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "a" system: "x" tools: [] }
agent B { model: "b" system: "x" tools: [] }
mesh Resilient { pipeline: [A, B], on_error: .retry(max: 2) }
Resilient.run("go")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "from B retry", ev.Fields["value"].(*StringVal).V)
	assert.Equal(t, 3, len(mock.Requests), "1 stage-1 + 2 stage-2 attempts")
}

func TestMesh_StageError_Retry_ExhaustsAndFails(t *testing.T) {
	mock := &sequenceMock{seq: []sequenceEntry{
		{resp: mkText("from A")},
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
	}}
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "a" system: "x" tools: [] }
agent B { model: "b" system: "x" tools: [] }
mesh Stubborn { pipeline: [A, B], on_error: .retry(max: 2) }
Stubborn.run("go")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	mesh := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "MeshError", mesh.TypeName)
	assert.Equal(t, int64(1), mesh.Fields["stage"].(*IntVal).V)
	assert.Equal(t, 4, len(mock.Requests), "1 stage-1 + 3 stage-2 attempts (1 initial + 2 retries)")
}

// ---------------------------------------------------------------------------
// Integration tests (Layer 4)
// ---------------------------------------------------------------------------

func TestMesh_OutputBlock_StringifiesAsJSON(t *testing.T) {
	// Stage A declares output { category: String, score: Int }. The mesh
	// serializes that typed Output as JSON for stage B's prompt.
	mock := agent.NewMockClient(
		mkText(`{"category":"billing","score":3}`),
		mkText("seen billing"),
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A {
  model: "a" system: "x" tools: []
  output { category: String, score: Int }
}
agent B { model: "b" system: "x" tools: [] }
mesh M { pipeline: [A, B] }
M.run("classify this")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "seen billing", ev.Fields["value"].(*StringVal).V)

	// Stage B's request should have seen JSON-serialized typed Output.
	require.GreaterOrEqual(t, len(mock.Requests), 2)
	stageBPrompt := mock.Requests[1].Messages[0].Content[0].Text
	assert.Contains(t, stageBPrompt, "billing")
	assert.Contains(t, stageBPrompt, "category")
}

func TestMesh_SameAgentTwice_AllowedAndIndependent(t *testing.T) {
	mock := agent.NewMockClient(
		mkText("first"),
		mkText("second"),
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent A { model: "a" system: "x" tools: [] }
mesh Doubled { pipeline: [A, A] }
Doubled.run("start")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "second", ev.Fields["value"].(*StringVal).V)
	assert.Equal(t, 2, len(mock.Requests))
}

// Layer 5 — full Yoru source covering the multi_agent.yr migration
// shape (4 agents in a pipeline with retry policy). Verifies the
// mesh declaration's end-to-end semantics with a mock LLM.
func TestMesh_FourStageBriefing_EndToEnd(t *testing.T) {
	mock := agent.NewMockClient(
		mkText("historical context for Berlin"),
		mkText("1 USD = 0.92 EUR"),
		mkText("Berlin combined briefing"),
		mkText("OK: clear and accurate"),
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)
	src := `
agent History     { model: "h" system: "x" tools: [] }
agent Finance     { model: "f" system: "x" tools: [] }
agent Synthesizer { model: "s" system: "x" tools: [] }
agent Critic      { model: "c" system: "x" tools: [] }

mesh Briefing {
  pipeline: [History, Finance, Synthesizer, Critic]
  on_error: .retry(max: 1)
}

Briefing.run("Berlin")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Contains(t, ev.Fields["value"].(*StringVal).V, "OK")
	assert.Equal(t, 4, len(mock.Requests), "one LLM call per stage")
}

func TestMesh_RunBadArgs_ReturnsMeshErr(t *testing.T) {
	interp := NewInterpreter()
	interp.SetLLMClient(agent.NewMockClient())
	src := `
agent A { model: "a" system: "x" tools: [] }
mesh Solo { pipeline: [A] }
Solo.run()
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	mesh := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "mesh_bad_args", mesh.Fields["kind"].(*StringVal).V)
}
