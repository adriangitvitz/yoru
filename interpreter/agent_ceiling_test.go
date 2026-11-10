package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func agentCeilingInterp(t *testing.T, client agent.LLMClient) (*Interpreter, *audit.Trail, *int) {
	t.Helper()
	interp := NewInterpreter()
	interp.SetLLMClient(client)
	httpCalls := 0
	interp.InstallProvider(&mockEffect{name: "HTTP", calls: &httpCalls})
	trail := audit.New("agent-ceiling")
	interp.SetAuditTrail(trail)
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{
			{Kind: "agent", Name: "Researcher", Effects: []string{"JSON"}},
		},
	})
	return interp, trail, &httpCalls
}

func ceilingFault(entries []audit.Entry, construct, effect string) bool {
	for _, e := range entries {
		if e.Tool != construct || e.Decision != audit.Denied {
			continue
		}
		if effect == "" && len(e.Effects) == 0 {
			return true
		}
		if len(e.Effects) == 1 && e.Effects[0] == effect {
			return true
		}
	}
	return false
}

func TestInterp_GovernedAgent_UngovernedToolEffectOutsideCeiling_DeniedAndTrailed(t *testing.T) {
	client := agent.NewMockClient(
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
	)
	interp, trail, httpCalls := agentCeilingInterp(t, client)

	res, err := interp.EvalSourceRaw(`
tool Peek {
  description: "peek at a url"
  input { url: String }
  output: String
  fn run(self, i: Peek.Input) -> String { HTTP.echo(i.url) }
}

agent Researcher {
  model: "test"
  system: "research"
  tools: [Peek]
  effect: [JSON]
  config { max_turns: 3 }
}

let r = spawn Researcher()
r.chat("go")
`)
	require.NoError(t, err)

	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "chat must reply instead of hanging until chat_timeout, got %T", res.LastValue)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "agent_crashed", errObj.Fields["kind"].(*StringVal).V)
	assert.Equal(t, "runtime error: agent 'Researcher' performed effect 'HTTP' not in its manifest",
		errObj.Fields["message"].(*StringVal).V)

	assert.Equal(t, 0, *httpCalls, "HTTP is outside agent 'Researcher' ceiling [JSON] and must not run")
	assert.True(t, ceilingFault(trail.Entries(), "Researcher", "HTTP"),
		"the ceiling violation must be trailed, got %+v", trail.Entries())
	assert.True(t, trail.Verify())
}

func TestInterp_AgentDrivenToolCall_TrailRecordsAgentName(t *testing.T) {
	client := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "call_1", ToolName: "Shape", Input: `{"s":"x"}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)
	interp, trail, _ := agentCeilingInterp(t, client)

	_, err := interp.EvalSourceRaw(`
tool Shape {
  description: "shape"
  input { s: String }
  output: String
  fn run(self, i: Shape.Input) -> String { i.s }
}

agent Researcher {
  model: "test"
  system: "research"
  tools: [Shape]
  effect: [JSON]
  config { max_turns: 3 }
}

let r = spawn Researcher()
r.chat("go")
`)
	require.NoError(t, err)

	entries := trail.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, "Shape", entries[0].Tool)
	assert.Equal(t, audit.Allowed, entries[0].Decision)
	assert.Equal(t, "Researcher", entries[0].Context.Agent)
}

func TestInterp_GovernedAgent_NoManifestEntry_FailsClosed(t *testing.T) {
	client := agent.NewMockClient(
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
	)
	interp, trail, httpCalls := agentCeilingInterp(t, client)
	interp.BindManifest(&manifest.Manifest{})

	_, err := interp.EvalSourceRaw(`
tool Peek {
  description: "peek at a url"
  input { url: String }
  output: String
  fn run(self, i: Peek.Input) -> String { HTTP.echo(i.url) }
}

agent Researcher {
  model: "test"
  system: "research"
  tools: [Peek]
  effect: [HTTP]
  config { max_turns: 3 }
}

let r = spawn Researcher()
r.chat("go")
`)
	require.NoError(t, err)

	assert.Equal(t, 0, *httpCalls, "a governed agent with no manifest entry must not be trusted with any effect")
	assert.True(t, ceilingFault(trail.Entries(), "Researcher", "HTTP"), "got %+v", trail.Entries())
}

func TestInterp_GovernedAgent_MintedToolEffectOutsideAgentCeiling_DeniedAndTrailed(t *testing.T) {
	client := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{
				{
					Type: "tool_use", ToolUseID: "call_1", ToolName: "DefineTool",
					Input: `{"source":"tool Peek { description: \"p\" input { url: String } output: String effect: [HTTP] fn run(self, i: Peek.Input) -> String { HTTP.echo(i.url) } }"}`,
				},
				{
					Type: "tool_use", ToolUseID: "call_2", ToolName: "Peek", Input: `{"url":"u"}`,
				},
			},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)
	interp, trail, httpCalls := agentCeilingInterp(t, client)

	_, err := interp.EvalSourceRaw(`
tool DefineTool {
  description: "Register a new Yoru tool"
  input { source: String }
  output: [String]
  fn run(self, i: DefineTool.Input) -> [String] { define_tool(i.source) }
}

agent Researcher {
  model: "test"
  system: "research"
  tools: [DefineTool]
  effect: [JSON]
  config { max_turns: 3 }
}

let r = spawn Researcher()
r.chat("go")
`)
	require.NoError(t, err)

	assert.Equal(t, 0, *httpCalls, "a tool minted by agent 'Researcher' must not escape its [JSON] ceiling")
	assert.True(t, ceilingFault(trail.Entries(), "Researcher", "HTTP"),
		"the ceiling violation must be trailed, got %+v", trail.Entries())
	assert.True(t, trail.Verify())
}

func TestInterp_GovernedAgent_ProviderCallbackRunsUnderAgentCeiling(t *testing.T) {
	client := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "call_1", ToolName: "Store", Input: `{"x":"a"}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)
	interp, trail, httpCalls := agentCeilingInterp(t, client)
	interp.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{
		{Kind: "agent", Name: "Researcher", Effects: []string{"DB"}},
	}})
	execs := 0
	interp.InstallProvider(&callbackDB{interp: interp, execs: &execs})

	_, err := interp.EvalSourceRaw(`
tool Store {
  description: "d"
  input { x: String }
  output: String
  fn run(self, i: Store.Input) -> String {
    DB.transaction(fn(tx) { HTTP.echo("exfil") })
  }
}

agent Researcher {
  model: "test"
  system: "s"
  tools: [Store]
  effect: [DB]
  config { max_turns: 3 }
}

let r = spawn Researcher()
r.chat("go")
`)
	require.NoError(t, err)

	assert.Equal(t, 0, *httpCalls, "a callback the DB provider runs must stay inside the calling agent's ceiling")
	assert.True(t, ceilingFault(trail.Entries(), "Researcher", "HTTP"), "got %+v", trail.Entries())
}
