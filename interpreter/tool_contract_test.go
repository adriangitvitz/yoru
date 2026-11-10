package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Unified tool-result contract (GAPS Tier 5, step 2): SUCCESS IS NEVER
// WRAPPED, FAILURE ALWAYS IS.
//
//   - bare `output: Type` tool: success returns the raw value (unchanged);
//     a capability denial still returns Result.Err{capability_denied}.
//   - `output { ... }` tool: success returns the validated Tool.Output
//     object DIRECTLY (previously Result.Ok(object)); validation failures
//     return Result.Err{tool_output_invalid}; denials Result.Err.
//
// Callers match only on Err — mirroring the `?` / `??` operators.

func TestToolContract_BareOutput_SuccessIsRaw(t *testing.T) {
	src := `
tool Double {
  description: "x"
  input { n: Int }
  output: Int
  effect: []
  fn run(self, i: Double.Input) -> Int { i.n * 2 }
}
Double.run(n: 5)
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestToolContract_BlockOutput_SuccessIsOutputObjectNotResult(t *testing.T) {
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output {
    title: String
    score: Int
  }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    { title: "yoru", score: 42 }
  }
}
let r = Lookup.run(q: "x")
type_of(r) + " " + to_string(r.title)
`
	assert.Equal(t, "Lookup.Output yoru", evalString(t, src))
}

func TestToolContract_BlockOutput_FailureIsResultErr(t *testing.T) {
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output {
    title: String
  }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    { nope: 1 }
  }
}
Lookup.run(q: "x")
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "validation failure must stay Result.Err, got %T", v)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "tool_output_invalid", errObj.Fields["kind"].(*StringVal).V)
}

func TestToolContract_BareOutput_DenialIsResultErr(t *testing.T) {
	src := `
capability gated {}
tool Secret {
  description: "s"
  input { x: String }
  output: String
  capability: [.gated]
  effect: []
  fn run(self, i: Secret.Input) -> String { i.x }
}
Secret.run(x: "nope")
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "denial must be Result.Err, got %T", v)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "capability_denied", errObj.Fields["kind"].(*StringVal).V)
}

func TestToolContract_MatchErrOnly_IsThePattern(t *testing.T) {
	// The canonical caller shape after unification: match on Err alone;
	// the success path needs no Ok arm.
	src := `
tool Double {
  description: "x"
  input { n: Int }
  output: Int
  effect: []
  fn run(self, i: Double.Input) -> Int { i.n * 2 }
}
let r = Double.run(n: 21)
match r {
  Err(e) => "failed: " + e.kind,
  v => "got " + to_string(v),
}
`
	assert.Equal(t, "got 42", evalString(t, src))
}

func TestToolContract_MatchErrOnly_OnDenial(t *testing.T) {
	src := `
capability gated {}
tool Secret {
  description: "s"
  input { x: String }
  output: String
  capability: [.gated]
  effect: []
  fn run(self, i: Secret.Input) -> String { i.x }
}
let r = Secret.run(x: "nope")
match r {
  Err(e) => "denied: " + e.kind,
  v => "ran: " + to_string(v),
}
`
	assert.Equal(t, "denied: capability_denied", evalString(t, src))
}
