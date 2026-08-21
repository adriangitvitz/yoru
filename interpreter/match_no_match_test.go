package interpreter

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Match no-match diagnostics (GAPS Tier 5, step 1): a match expression
// whose subject matches no arm must PANIC with a runtime error naming the
// subject type — never silently evaluate to NilVal. This converts the
// tool-output-shape trap (bare `output: Type` tools return the raw value,
// so matching against Result.Ok silently matched nothing) into an
// immediate, located diagnostic.

func matchNoMatchPanic(t *testing.T, src string, wantSubstrings ...string) {
	t.Helper()
	defer func() {
		r := recover()
		require.NotNil(t, r, "expected runtime panic for no-match")
		for _, w := range wantSubstrings {
			assert.Contains(t, fmt.Sprintf("%v", r), w)
		}
	}()
	_, _ = EvalSource(src)
}

func TestMatch_NoMatch_PanicsWithType(t *testing.T) {
	matchNoMatchPanic(t, `
let x = 5
match x {
  "hello" => "str",
  true => "bool",
}
`, "match expression matched no arm", "Int")
}

func TestMatch_NoMatch_EnumVariantMismatch_Panics(t *testing.T) {
	matchNoMatchPanic(t, `
let r = Result.Ok(7)
match r {
  Result.Err(e) => "err",
}
`, "match expression matched no arm")
}

func TestMatch_GuardRejectsAll_Panics(t *testing.T) {
	matchNoMatchPanic(t, `
let x = 5
match x {
  n if n > 100 => "big",
  n if n < 0 => "neg",
}
`, "match expression matched no arm")
}

func TestMatch_WildcardArm_StillCatchesAll(t *testing.T) {
	src := `
let x = 5
match x {
  "hello" => "str",
  other => "caught: " + to_string(other),
}
`
	v, err := EvalSource(src)
	require.NoError(t, err)
	assert.Equal(t, "caught: 5", v.LastValue.(*StringVal).V)
}

func TestMatch_ResultErrSubject_NoOkArm_Panics(t *testing.T) {
	matchNoMatchPanic(t, `
let r = Result.Err(makeErrResultForTest())
match r {
  Result.Ok(v) => "ok",
}
`, "match expression matched no arm")
}

// makeErrResultForTest builds a canonical Error object for the Err variant.
func makeErrResultForTest() Value {
	return &ObjectVal{
		TypeName: "Error",
		Fields: map[string]Value{
			"kind":    &StringVal{V: "x"},
			"message": &StringVal{V: "y"},
		},
	}
}
