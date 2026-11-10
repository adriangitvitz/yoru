package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier H — Tool Capability Enforcement
//
// A tool declared with `capability: .name` only runs when the active
// capability scope grants that name. Grant a capability with the builtin
// `with_capability(name, fn)` — runs fn() with name pushed onto the scope.
// Tools without a declared capability are unaffected.
// ---------------------------------------------------------------------------

func Test_Tool_NoCapability_RunsByDefault(t *testing.T) {
	src := `
tool Echo {
  description: "Returns the input verbatim"
  input {
    text: String,
  }
  output: String
  effect: []
  fn run(self, i: Echo.Input) -> String {
    i.text
  }
}
Echo.run(text: "hi")
`
	assert.Equal(t, "hi", evalString(t, src))
}

func Test_Tool_RequiresCapability_NotGranted_ReturnsErr(t *testing.T) {
	src := `
capability phi_read {}
tool ReadPHI {
  description: "Reads PHI"
  input {
    mrn: String,
  }
  output: String
  capability: .phi_read
  effect: []
  fn run(self, i: ReadPHI.Input) -> String {
    "patient " + i.mrn
  }
}
ReadPHI.run(mrn: "M-1")
`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "capability_denied", errObj.Fields["kind"].(*StringVal).V)
}

func Test_Tool_RequiresCapability_Granted_Runs(t *testing.T) {
	src := `
capability phi_read {}
tool ReadPHI {
  description: "Reads PHI"
  input {
    mrn: String,
  }
  output: String
  capability: .phi_read
  effect: []
  fn run(self, i: ReadPHI.Input) -> String {
    "patient " + i.mrn
  }
}
with_capability("phi_read", fn() => ReadPHI.run(mrn: "M-1"))
`
	assert.Equal(t, "patient M-1", evalString(t, src))
}

func Test_Tool_CapabilityScope_RevokedAfterBlock(t *testing.T) {
	// After the with_capability block exits, the capability is no longer
	// in scope. A second call without re-granting must fail.
	src := `
capability phi_read {}
tool ReadPHI {
  description: "Reads PHI"
  input { mrn: String }
  output: String
  capability: .phi_read
  effect: []
  fn run(self, i: ReadPHI.Input) -> String { "ok" }
}

let granted = with_capability("phi_read", fn() => ReadPHI.run(mrn: "M-1"))
let after = ReadPHI.run(mrn: "M-2")
after
`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "second call must return Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Err", ev.Variant)
}

func Test_Tool_DifferentCapability_StillDenied(t *testing.T) {
	// Granting capability X does not let a tool that needs capability Y run.
	src := `
capability write_admin {}
capability phi_read {}
tool NeedsY {
  description: "Needs Y"
  input { x: Int }
  output: Int
  capability: .write_admin
  effect: []
  fn run(self, i: NeedsY.Input) -> Int { i.x }
}
with_capability("phi_read", fn() => NeedsY.run(x: 7))
`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T (%s)", v.LastValue, v.LastValue.Inspect())
	assert.Equal(t, "Err", ev.Variant)
}

func Test_Tool_NestedCapabilities_OuterStillInScope(t *testing.T) {
	src := `
capability cap_a {}
capability cap_b {}
tool NeedsA {
  description: "Needs A"
  input { x: Int }
  output: Int
  capability: .cap_a
  effect: []
  fn run(self, i: NeedsA.Input) -> Int { i.x }
}

with_capability("cap_a", fn() => with_capability("cap_b", fn() => NeedsA.run(x: 42)))
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func Test_WithCapability_BadArgs_ReturnsErr(t *testing.T) {
	src := `with_capability(42, fn() => 1)`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant)
}

// Session 35 / Item 2c: a tool requiring multiple capabilities runs only
// when ALL are granted (the pre-2c gate checked only the first).
func TestInterp_ToolMultiCapability_AllRequired(t *testing.T) {
	src := `
capability a {}
capability b {}
tool T {
  description: "d"
  input { x: Int }
  output: Int
  capability: [.a, .b]
  effect: []
  fn run(self, i: T.Input) -> Int { i.x }
}
with_capability("a", fn() => T.run(x: 1))
`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "only 'a' granted; 'b' missing → expected Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Err", ev.Variant)
}

func TestInterp_ToolMultiCapability_BothGranted_Runs(t *testing.T) {
	src := `
capability a {}
capability b {}
tool T {
  description: "d"
  input { x: Int }
  output: Int
  capability: [.a, .b]
  effect: []
  fn run(self, i: T.Input) -> Int { i.x }
}
with_capability("a", fn() => with_capability("b", fn() => T.run(x: 7)))
`
	assert.Equal(t, int64(7), evalInt(t, src))
}

// Session 35 / Item 2c: with_capability fails closed on a grant name that
// was never declared as a `capability <Name> { ... }`.
func TestInterp_WithCapability_UndeclaredGrant_Errors(t *testing.T) {
	src := `with_capability("ghost", fn() => 1)`
	v, err := EvalSource(src)
	require.NoError(t, err)
	ev, ok := v.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", v.LastValue)
	assert.Equal(t, "Err", ev.Variant)
	kind := ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V
	assert.Equal(t, "capability_undeclared", kind)
}
