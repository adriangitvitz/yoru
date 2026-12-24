package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInterp_AuditTrail_RecordsAllowedToolCall(t *testing.T) {
	tr := audit.New("run-1")
	interp := NewInterpreter()
	interp.SetAuditTrail(tr)
	_, err := interp.EvalSourceInto(`
capability Web {}
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  capability: [.Web]
  effect: []
  fn run(self, i: Fetch.Input) -> String { "ok" }
}
with_capability("Web", fn() => Fetch.run(url: "u"))
`)
	require.NoError(t, err)

	entries := tr.Entries()
	require.Len(t, entries, 1)
	e := entries[0]
	assert.Equal(t, "Fetch", e.Tool)
	assert.Equal(t, audit.Allowed, e.Decision)
	assert.Equal(t, []string{"Fetch"}, e.AvailableTools)
	assert.Equal(t, []string{"Web"}, e.Capabilities)
	assert.Contains(t, e.Context.GrantedCaps, "Web")
	assert.Equal(t, "run-1", e.CorrelationID)
	assert.True(t, tr.Verify())
}

func TestInterp_AuditTrail_RecordsDeniedToolCall_Atomic(t *testing.T) {
	tr := audit.New("run-2")
	interp := NewInterpreter()
	interp.SetAuditTrail(tr)
	v, err := interp.EvalSourceInto(`
capability Web {}
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  capability: [.Web]
  effect: []
  fn run(self, i: Fetch.Input) -> String { "ok" }
}
Fetch.run(url: "u")
`)
	require.NoError(t, err)

	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Err", ev.Variant)

	entries := tr.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, audit.Denied, entries[0].Decision)
	assert.Equal(t, "Web", entries[0].DeniedCap)
	assert.True(t, tr.Verify())
}

func TestInterp_AuditTrail_NilByDefault_NoRecording(t *testing.T) {
	interp := NewInterpreter()
	require.Nil(t, interp.AuditTrail())
	_, err := interp.EvalSourceInto(`
tool Echo {
  description: "d"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: Echo.Input) -> String { i.x }
}
Echo.run(x: "hi")
`)
	require.NoError(t, err)
}

func TestInterp_AuditTrail_RecordsApprovalOutcome(t *testing.T) {
	tr := audit.New("run-3")
	interp := NewInterpreter()
	interp.SetAuditTrail(tr)

	decl := &parser.AgentDecl{
		Name:     "Agent1",
		Approval: &parser.ApprovalConfig{OnTools: []string{"Fetch"}, Channel: ""},
	}
	gate := interp.buildApprovalGate(decl)

	d := gate(agent.ApprovalRequest{ToolName: "Fetch"})
	assert.False(t, d.Allow, "no channel → denied")

	d2 := gate(agent.ApprovalRequest{ToolName: "Other"})
	assert.True(t, d2.Allow)

	entries := tr.Entries()
	require.Len(t, entries, 1, "only the gated tool records an approval outcome")
	assert.Equal(t, "Fetch", entries[0].Tool)
	assert.Equal(t, audit.ApprovalDenied, entries[0].Approval)
	assert.Equal(t, audit.Denied, entries[0].Decision)
	assert.Equal(t, "Agent1", entries[0].Context.Agent)
	assert.True(t, tr.Verify())
}


func TestInterp_Manifest_UndeclaredEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "tool", Name: "Fetch", Effects: []string{"DB"}}},
	})
	assert.PanicsWithValue(t,
		"runtime error: tool 'Fetch' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.EvalSourceInto(`
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
Fetch.run(url: "u")
`)
		})
}

func TestInterp_Manifest_MissingEntry_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{})
	assert.PanicsWithValue(t,
		"runtime error: governed tool 'Fetch' has no manifest entry",
		func() {
			_, _ = interp.EvalSourceInto(`
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
Fetch.run(url: "u")
`)
		})
}

func TestInterp_Manifest_CredUndeclared_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "tool", Name: "FetchRun", Effects: []string{"HTTP"}}},
	})
	assert.PanicsWithValue(t,
		"runtime error: tool 'FetchRun' performed effect 'Cred' not in its manifest",
		func() {
			_, _ = interp.EvalSourceInto(`
tool FetchRun {
  description: "d"
  input { run_id: String }
  output: String
  effect: [Cred, HTTP]
  fn run(self, i: FetchRun.Input) -> String {
    let tok = Cred.identity_token("https://svc.example.run.app")?
    match HTTP.get("https://svc.example.run.app/runs/" + i.run_id) {
      Err(e) => e.message,
      resp => resp.body
    }
  }
}
FetchRun.run(run_id: "r")
`)
		})
}

func TestInterp_Manifest_UngovernedTool_Runs(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{})
	res, err := interp.EvalSourceInto(`
tool Echo {
  description: "d"
  input { x: String }
  output: String
  ungoverned: "test: no manifest entry required"
  fn run(self, i: Echo.Input) -> String { i.x }
}
Echo.run(x: "hi")
`)
	require.NoError(t, err)
	assert.Equal(t, "hi", res.LastValue.(*StringVal).V)
}

func TestInterp_Manifest_ValueCallTool_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "tool", Name: "Fetch", Effects: []string{"DB"}}},
	})
	assert.PanicsWithValue(t,
		"runtime error: tool 'Fetch' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.EvalSourceInto(`
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
let t = Fetch
t.run(url: "u")
`)
		})
}

func TestInterp_CloneForChild_PropagatesGovernance(t *testing.T) {
	interp := NewInterpreter()
	tr := audit.New("c")
	interp.SetAuditTrail(tr)
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "tool", Name: "X", Effects: []string{"DB"}}},
	})

	child := interp.cloneForChild(NewEnclosedEnvironment(interp.env))
	assert.Same(t, tr, child.auditTrail, "child must share the parent's audit trail")
	assert.True(t, child.enforceManifest, "child must inherit manifest enforcement")
	assert.NotNil(t, child.manifestEffects, "child must inherit the manifest ceiling")
	assert.Empty(t, child.constructScope, "child starts with a fresh construct scope")
}

func TestInterp_ServiceHandler_DirectEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "service", Name: "S", Effects: []string{"DB"}}},
	})
	_, err := interp.EvalSourceRaw(`fn handler(req: Request) -> String { HTTP.get("u") }`)
	require.NoError(t, err)
	h, ok := interp.env.Get("handler")
	require.True(t, ok)
	fn := h.(*FunctionVal)

	assert.PanicsWithValue(t,
		"runtime error: service 'S' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.CallGovernedHandler(fn, map[string]Value{}, "S", []string{"DB"})
		})
}

func TestInterp_ServiceHandler_UngovernedService_Runs(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{})
	_, err := interp.EvalSourceRaw(`fn handler(req: Request) -> String { "ok" }`)
	require.NoError(t, err)
	fn, _ := interp.env.Get("handler")
	res, err := interp.CallGovernedHandler(fn.(*FunctionVal), map[string]Value{}, "S", nil)
	require.NoError(t, err)
	assert.Equal(t, "ok", res.(*StringVal).V)
}

func TestInterp_Pipeline_SourceEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "pipeline", Name: "P", Effects: []string{"DB"}}},
	})
	assert.PanicsWithValue(t,
		"runtime error: pipeline 'P' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.EvalSourceInto(`
pipeline P {
  effect: [DB, HTTP]
  source: [HTTP.get("u")]
  |> sink: Collector.collect()
}
P.run()
`)
		})
}

func TestInterp_Manifest_ToolDelegationBypass_Closed(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{
		{Kind: "service", Name: "S", Effects: []string{"DB"}},
		{Kind: "tool", Name: "Inner", Effects: []string{"HTTP"}},
	}})
	_, err := interp.EvalSourceRaw(`
tool Inner {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Inner.Input) -> String { HTTP.get(i.url) }
}
fn handler(req: Request) -> String { Inner.run(url: "u") }
`)
	require.NoError(t, err)
	h, ok := interp.env.Get("handler")
	require.True(t, ok)

	assert.PanicsWithValue(t,
		"runtime error: service 'S' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.CallGovernedHandler(h.(*FunctionVal), map[string]Value{}, "S", []string{"DB"})
		})
}

func TestInterp_Manifest_ToolDelegation_WithinCeiling_OK(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{
		{Kind: "service", Name: "S", Effects: []string{"DB", "HTTP"}},
		{Kind: "tool", Name: "Inner", Effects: []string{"HTTP"}},
	}})
	interp.InstallProvider(&mockEffect{name: "HTTP", calls: new(int)})
	_, err := interp.EvalSourceRaw(`
tool Inner {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Inner.Input) -> String { HTTP.echo(i.url) }
}
fn handler(req: Request) -> String { Inner.run(url: "u") }
`)
	require.NoError(t, err)
	h, _ := interp.env.Get("handler")
	res, err := interp.CallGovernedHandler(h.(*FunctionVal), map[string]Value{}, "S", []string{"DB", "HTTP"})
	require.NoError(t, err)
	assert.Equal(t, "u", res.(*StringVal).V)
}

