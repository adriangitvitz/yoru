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
