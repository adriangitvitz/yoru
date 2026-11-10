package interpreter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func usageTurn(resp agent.CompletionResponse, in, out int) agent.CompletionResponse {
	resp.Usage = agent.TokenUsage{InputTokens: in, OutputTokens: out}
	return resp
}

const budgetTools = `
tool Ping {
  description: "ping"
  input { n: Int }
  output: String
  effect: []
  fn run(self, i: Ping.Input) -> String { "pong" }
}
`

func budgetInterp(t *testing.T, responses ...agent.CompletionResponse) (*Interpreter, *audit.Trail) {
	t.Helper()
	interp := NewInterpreter()
	trail := audit.New("budget")
	interp.SetAuditTrail(trail)
	interp.SetLLMClient(agent.NewMockClient(responses...))
	return interp, trail
}

func errFields(t *testing.T, v Value) map[string]Value {
	t.Helper()
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T %s", v, v.Inspect())
	require.Equal(t, "Err", ev.Variant, "got %s", v.Inspect())
	return ev.Fields["error"].(*ObjectVal).Fields
}

func TestAgentBudget_TokenCap_EndsChatWithTypedError(t *testing.T) {
	interp, trail := budgetInterp(t,
		usageTurn(toolUse("c1", "Ping", `{"n":1}`), 400, 200),
		usageTurn(toolUse("c2", "Ping", `{"n":2}`), 400, 200),
		finalText("done"),
	)

	got := evalIn(t, interp, budgetTools+`
agent Helper {
  model: "m"
  system: "s"
  tools: [Ping]
  config { budget { tokens: 1000 } }
}
let h = spawn Helper()
h.chat("go")
`)

	f := errFields(t, got)
	assert.Equal(t, "budget_exceeded", f["kind"].(*StringVal).V)
	assert.Equal(t, "budget exceeded: tokens spent 1200 of 1000", f["message"].(*StringVal).V)
	assert.Equal(t, "tokens", f["dimension"].(*StringVal).V)
	assert.Equal(t, 1000.0, f["limit"].(*FloatVal).V)
	assert.Equal(t, 1200.0, f["spent"].(*FloatVal).V)
	last := trail.Entries()[len(trail.Entries())-1]
	assert.Equal(t, "Helper", last.Tool)
	assert.Equal(t, audit.Denied, last.Decision)
	assert.Equal(t, "tokens 1200 of 1000", last.Budget)
}

func TestAgentBudget_LoopDetected_EndsChat(t *testing.T) {
	interp, _ := budgetInterp(t,
		toolUse("c1", "Ping", `{"n":1}`), toolUse("c2", "Ping", `{"n":1}`), toolUse("c3", "Ping", `{"n":1}`), finalText("done"),
	)

	got := evalIn(t, interp, budgetTools+`
agent Helper {
  model: "m"
  system: "s"
  tools: [Ping]
  config { budget { tool_calls: 100 } }
}
let h = spawn Helper()
h.chat("go")
`)

	f := errFields(t, got)
	assert.Equal(t, "loop_detected", f["kind"].(*StringVal).V)
	assert.Equal(t, "tool 'Ping' called 3 times with identical arguments", f["message"].(*StringVal).V)
}

func TestAgentBudget_USDWithoutKnownPrice_FailsAtSpawn(t *testing.T) {
	t.Setenv("YORU_PRICES", "")
	interp, _ := budgetInterp(t)

	got := evalIn(t, interp, `
agent Helper {
  model: "stealth/x"
  system: "s"
  config { budget { usd: 1.0 } }
}
spawn Helper()
`)

	f := errFields(t, got)
	assert.Equal(t, "budget_price_unknown", f["kind"].(*StringVal).V)
	assert.Equal(t, "no price for model 'stealth/x' (set YORU_PRICES)", f["message"].(*StringVal).V)
}

func TestAgentBudget_USDWithPriceTable_IsEnforced(t *testing.T) {
	prices := filepath.Join(t.TempDir(), "prices.json")
	require.NoError(t, os.WriteFile(prices, []byte(`{"m": {"input_per_mtok": 2.0, "output_per_mtok": 8.0}}`), 0o644))
	t.Setenv("YORU_PRICES", prices)
	interp, _ := budgetInterp(t,
		usageTurn(toolUse("c1", "Ping", `{"n":1}`), 1000, 1000),
		usageTurn(toolUse("c2", "Ping", `{"n":2}`), 1000, 1000),
		finalText("done"),
	)

	got := evalIn(t, interp, budgetTools+`
agent Helper {
  model: "m"
  system: "s"
  tools: [Ping]
  config { budget { usd: 0.015 } }
}
let h = spawn Helper()
h.chat("go")
`)

	f := errFields(t, got)
	assert.Equal(t, "usd", f["dimension"].(*StringVal).V)
	assert.Equal(t, "budget exceeded: usd spent 0.0200 of 0.0150", f["message"].(*StringVal).V)
}

func TestAgentBudget_FallbackOnExceeded_ReturnsDegradedReply(t *testing.T) {
	interp, _ := budgetInterp(t,
		usageTurn(finalText("expensive"), 2000, 0),
		finalText("cheap answer"),
	)

	got := evalIn(t, interp, `
agent Cheap {
  model: "m"
  system: "s"
}
agent Helper {
  model: "m"
  system: "s"
  config { budget { tokens: 1000, on_exceeded: .fallback(Cheap) } }
}
let h = spawn Helper()
h.chat("go")
`)

	ev, ok := got.(*EnumVal)
	require.True(t, ok, "got %T %s", got, got.Inspect())
	require.Equal(t, "Ok", ev.Variant, "got %s", got.Inspect())
	degraded := ev.Fields["value"].(*ObjectVal)
	assert.Equal(t, "Degraded", degraded.TypeName)
	assert.Equal(t, "cheap answer", degraded.Fields["reply"].Inspect())
}

func TestAgentBudget_KindsAreNotRetriedByMesh(t *testing.T) {
	for _, kind := range []string{"budget_exceeded", "loop_detected", "budget_price_unknown"} {
		assert.False(t, shouldRetryMeshKind(kind), kind)
		k, ok := ErrorKindLookup(kind)
		require.True(t, ok, kind)
		assert.False(t, k.RetryableByMesh, kind)
	}
}

func TestMeshBudget_SharedAcrossStages(t *testing.T) {
	interp, _ := budgetInterp(t,
		usageTurn(finalText("stage one"), 1000, 0),
		usageTurn(finalText("stage two"), 800, 0),
	)

	got := evalIn(t, interp, `
agent A {
  model: "m"
  system: "s"
}
agent B {
  model: "m"
  system: "s"
}
mesh M { pipeline: [A, B], budget { tokens: 1500 } }
M.run("go")
`)

	f := errFields(t, got)
	assert.Equal(t, "budget_exceeded", f["kind"].(*StringVal).V, "got %s", got.Inspect())
	assert.Equal(t, "B", f["agent"].(*StringVal).V)
}
