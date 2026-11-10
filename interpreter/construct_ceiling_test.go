package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ceilingInterp(constructs ...manifest.Construct) (*Interpreter, *audit.Trail, *int) {
	interp := NewInterpreter()
	httpCalls := 0
	interp.InstallProvider(&mockEffect{name: "HTTP", calls: &httpCalls})
	trail := audit.New("construct-ceiling")
	interp.SetAuditTrail(trail)
	interp.BindManifest(&manifest.Manifest{Constructs: constructs})
	return interp, trail, &httpCalls
}

func TestInterp_GovernedPipeline_NoManifestEntry_FailsClosed(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp()

	assert.PanicsWithValue(t,
		"runtime error: governed pipeline 'P' has no manifest entry",
		func() {
			_, _ = interp.EvalSourceRaw(`
pipeline P {
  effect: [HTTP]
  source: HTTP.echo("u")
  |> sink: Collector.collect()
}
P.run()
`)
		})
	assert.Equal(t, 0, *httpCalls)
	assert.True(t, ceilingFault(trail.Entries(), "P", ""), "got %+v", trail.Entries())
}

func TestInterp_GovernedService_NoManifestEntry_FailsClosed(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp()
	_, err := interp.EvalSourceRaw(`let h = fn() { HTTP.echo("u") }`)
	require.NoError(t, err)
	h, ok := interp.Env().Get("h")
	require.True(t, ok)

	assert.PanicsWithValue(t,
		"runtime error: governed service 'S' has no manifest entry",
		func() {
			_, _ = interp.CallGovernedHandler(h.(*FunctionVal), nil, "S", []string{"HTTP"})
		})
	assert.Equal(t, 0, *httpCalls)
	assert.True(t, ceilingFault(trail.Entries(), "S", ""), "got %+v", trail.Entries())
}

func TestInterp_GovernedPipeline_TransformEffectOutsideCeiling_Denied(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp(
		manifest.Construct{Kind: "pipeline", Name: "P", Effects: []string{"JSON"}},
	)

	assert.PanicsWithValue(t,
		"runtime error: pipeline 'P' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.EvalSourceRaw(`
pipeline P {
  effect: [JSON]
  source: List.of(["a"])
  |> transform: fn(x: String) -> String { HTTP.echo(x) }
  |> sink: Collector.collect()
}
P.run()
`)
		})
	assert.Equal(t, 0, *httpCalls)
	assert.True(t, ceilingFault(trail.Entries(), "P", "HTTP"), "got %+v", trail.Entries())
}

func TestInterp_GovernedTool_SpawnedActorEffectOutsideCeiling_Denied(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp(
		manifest.Construct{Kind: "tool", Name: "T", Effects: []string{"JSON"}},
	)

	res, err := interp.EvalSourceRaw(`
actor Fetcher {
  receive Go -> String { HTTP.echo("u") }
}

tool T {
  description: "d"
  input { x: String }
  output: String
  effect: [JSON]
  fn run(self, i: T.Input) -> String {
    let f = spawn Fetcher()
    f.ask(Go)
  }
}

T.run(x: "a")
`)
	require.NoError(t, err)

	assert.Equal(t, 0, *httpCalls, "an actor spawned by tool 'T' must stay inside T's [JSON] ceiling")
	assert.True(t, ceilingFault(trail.Entries(), "T", "HTTP"), "got %+v", trail.Entries())
	assertErrResult(t, res.LastValue, "actor_stopped")
}

func TestInterp_GovernedTool_SpawnedAgentToolEffectOutsideCeiling_Denied(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp(
		manifest.Construct{Kind: "tool", Name: "T", Effects: []string{"JSON"}},
	)
	interp.SetLLMClient(agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "call_1", ToolName: "Peek", Input: `{"url":"u"}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	))

	res, err := interp.EvalSourceRaw(`
tool Peek {
  description: "peek"
  input { url: String }
  output: String
  fn run(self, i: Peek.Input) -> String { HTTP.echo(i.url) }
}

agent Helper {
  model: "test"
  system: "help"
  tools: [Peek]
  config { max_turns: 3 }
}

tool T {
  description: "d"
  input { x: String }
  output: String
  effect: [JSON]
  fn run(self, i: T.Input) -> String {
    let h = spawn Helper()
    h.chat("go")
  }
}

T.run(x: "a")
`)
	require.NoError(t, err)

	assert.Equal(t, 0, *httpCalls, "an agent spawned by tool 'T' must stay inside T's [JSON] ceiling")
	assert.True(t, ceilingFault(trail.Entries(), "T", "HTTP"), "got %+v", trail.Entries())
	assertErrResult(t, res.LastValue, "agent_crashed")
}

func TestInterp_EmptyEffectClauseTool_IsGovernedAtRuntime(t *testing.T) {
	interp, trail, httpCalls := ceilingInterp(manifest.Construct{Kind: "tool", Name: "Pure"})

	assert.PanicsWithValue(t, "runtime error: tool 'Pure' performed effect 'HTTP' not in its manifest", func() {
		_, _ = interp.EvalSourceRaw(`
tool Pure {
  description: "d"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: Pure.Input) -> String { HTTP.echo(i.x) }
}
Pure.run(x: "a")
`)
	})
	assert.Equal(t, 0, *httpCalls)
	assert.True(t, ceilingFault(trail.Entries(), "Pure", "HTTP"), "got %+v", trail.Entries())
}

func TestInterp_UngovernedTool_StillBoundByGovernedCaller(t *testing.T) {
	interp, _, httpCalls := ceilingInterp(manifest.Construct{Kind: "tool", Name: "Outer"}, manifest.Construct{Kind: "tool", Name: "Legacy"})

	assert.PanicsWithValue(t, "runtime error: tool 'Outer' performed effect 'HTTP' not in its manifest", func() {
		_, _ = interp.EvalSourceRaw(`
tool Legacy {
  description: "d"
  input { x: String }
  output: String
  ungoverned: "legacy shim"
  fn run(self, i: Legacy.Input) -> String { HTTP.echo(i.x) }
}
tool Outer {
  description: "d"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: Outer.Input) -> String { Legacy.run(x: i.x) }
}
Outer.run(x: "a")
`)
	})
	assert.Equal(t, 0, *httpCalls)
}
