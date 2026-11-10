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
	// Called WITHOUT with_capability → the gate denies.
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

	// Enforcement: the call returned a denial (body did not run).
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Err", ev.Variant)

	// Recording: exactly one entry, a denial naming the ungranted cap.
	entries := tr.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, audit.Denied, entries[0].Decision)
	assert.Equal(t, "Web", entries[0].DeniedCap)
	assert.True(t, tr.Verify())
}

func TestInterp_AuditTrail_NilByDefault_NoRecording(t *testing.T) {
	// With no trail installed, governed calls behave exactly as before.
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

	// An approval gate with no channel denies (channel_not_configured) —
	// exercises the recording without needing an LLM or a live channel.
	decl := &parser.AgentDecl{
		Name:     "Agent1",
		Approval: &parser.ApprovalConfig{OnTools: []string{"Fetch"}, Channel: ""},
	}
	gate := interp.buildApprovalGate(decl)

	d := gate(agent.ApprovalRequest{ToolName: "Fetch"})
	assert.False(t, d.Allow, "no channel → denied")

	// A tool NOT in on_tools is not gated → no approval outcome recorded.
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

// --- Item 5: static→runtime binding (manifest enforcement) ---

func TestInterp_Manifest_UndeclaredEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	// Manifest says Fetch may perform only DB — but its body performs HTTP.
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
	interp.BindManifest(&manifest.Manifest{}) // empty — no entry for a governed tool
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

// Cred (AGENT-SUBSTRATE §4): the runtime gate is generic over effect names,
// so a tool whose manifest entry omits Cred hard-faults when its body mints
// a token — the signed claim is enforced, not advisory.
func TestInterp_Manifest_CredUndeclared_HardFault(t *testing.T) {
	interp := NewInterpreter()
	// Source declares [Cred, HTTP] (checker-clean), but the BOUND manifest
	// entry says only [HTTP] — the runtime gate must catch the divergence
	// when the body mints.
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
    HTTP.get("https://svc.example.run.app/runs/" + i.run_id).body
  }
}
FetchRun.run(run_id: "r")
`)
		})
}

func TestInterp_Manifest_UngovernedTool_Runs(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{}) // empty
	// Echo declares no effects/caps → ungoverned → runs unchecked even with
	// enforcement on (no manifest entry required).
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

// Verify (P0-B): a tool invoked as a VALUE (`let t = Tool; t.run(...)`)
// pushes the same manifest frame as the special-form call — a one-indirection
// governance bypass otherwise.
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

// Verify (P0-A): child interpreters (service handlers, pipeline transforms,
// actor receives all use cloneForChild) inherit the governance fields, so
// effects they perform stay enforced and audited.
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

// Verify follow-up: a service handler's DIRECT effects are bound to the
// service's manifest entry — not just tools it invokes.
func TestInterp_ServiceHandler_DirectEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "service", Name: "S", Effects: []string{"DB"}}},
	})
	// Raw eval skips the typechecker so the handler can perform HTTP without
	// declaring it — the runtime frame must still catch it.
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
	// Empty declared set → ungoverned service → handler runs unrestricted.
	res, err := interp.CallGovernedHandler(fn.(*FunctionVal), map[string]Value{}, "S", nil)
	require.NoError(t, err)
	assert.Equal(t, "ok", res.(*StringVal).V)
}

// Verify follow-up: a pipeline's source/sink direct effects are bound to the
// pipeline's manifest entry.
func TestInterp_Pipeline_SourceEffect_HardFault(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{
		Constructs: []manifest.Construct{{Kind: "pipeline", Name: "P", Effects: []string{"DB"}}},
	})
	// Declares [DB, HTTP] (so static passes) but the manifest allows only DB;
	// the source performs HTTP → runtime frame fault.
	assert.PanicsWithValue(t,
		"runtime error: pipeline 'P' performed effect 'HTTP' not in its manifest",
		func() {
			_, _ = interp.EvalSourceInto(`
pipeline P {
  effect: [DB, HTTP]
  source: HTTP.get("u")
  |> sink: Collector.collect()
}
P.run()
`)
		})
}

// Verify P0 (senior review): the effect ceiling must be TRANSITIVE — a
// governed construct cannot escape its ceiling by delegating an effect to a
// tool. Service S (ceiling {DB}) calls tool Inner (does HTTP); Inner's HTTP
// must still be denied against S's ceiling.
func TestInterp_Manifest_ToolDelegationBypass_Closed(t *testing.T) {
	interp := NewInterpreter()
	interp.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{
		{Kind: "service", Name: "S", Effects: []string{"DB"}},
		{Kind: "tool", Name: "Inner", Effects: []string{"HTTP"}},
	}})
	// Raw eval skips the typechecker so we exercise the runtime ceiling.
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

// The legitimate case still works: when S's ceiling covers the delegated
// effect, the tool call runs.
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

