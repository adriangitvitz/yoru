package interpreter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier A — Silent Error Fixes
//
// These tests assert that division-by-zero, modulo-by-zero, actor ask timeout,
// and index-out-of-bounds all produce Result.Err values rather than silent
// NilVal or uncatchable Go panics. The `?` operator propagates them; the `??`
// operator allows fallback.
// ---------------------------------------------------------------------------

func assertErrResult(t *testing.T, v Value, wantKind string) {
	t.Helper()
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", ev.TypeName, "expected Result enum")
	require.Equal(t, "Err", ev.Variant, "expected Err variant, got %s", ev.Variant)
	if wantKind != "" {
		errField, hasField := ev.Fields["error"]
		require.True(t, hasField, "Result.Err missing 'error' field")
		errObj, isObj := errField.(*ObjectVal)
		require.True(t, isObj, "expected error field to be ObjectVal, got %T", errField)
		kindVal, hasKind := errObj.Fields["kind"]
		require.True(t, hasKind, "error object missing 'kind' field")
		kindStr, isStr := kindVal.(*StringVal)
		require.True(t, isStr, "expected kind to be String, got %T", kindVal)
		assert.Equal(t, wantKind, kindStr.V)
	}
}

// ---------------------------------------------------------------------------
// A1: Division & Modulo by Zero
// ---------------------------------------------------------------------------

func Test_DivByZero_Int_ReturnsErrResult(t *testing.T) {
	v := evalOK(t, `10 / 0`)
	assertErrResult(t, v, "div_by_zero")
}

func Test_ModByZero_Int_ReturnsErrResult(t *testing.T) {
	v := evalOK(t, `10 % 0`)
	assertErrResult(t, v, "div_by_zero")
}

func Test_DivByZero_Float_ReturnsErrResult(t *testing.T) {
	v := evalOK(t, `1.0 / 0.0`)
	assertErrResult(t, v, "div_by_zero")
}

func Test_DivByZero_PropagatesThroughQuestionOp(t *testing.T) {
	src := `
fn safe_div(a: Int, b: Int) -> Int {
  let x = (a / b)?
  x + 1
}
safe_div(10, 0)
`
	v := evalOK(t, src)
	assertErrResult(t, v, "div_by_zero")
}

func Test_DivByZero_CanBeRecoveredWithCoalesce(t *testing.T) {
	src := `(10 / 0) ?? 99`
	assert.Equal(t, int64(99), evalInt(t, src))
}

func Test_DivByNonZero_StillReturnsInt(t *testing.T) {
	assert.Equal(t, int64(5), evalInt(t, `10 / 2`))
	assert.Equal(t, int64(1), evalInt(t, `10 % 3`))
}

// ---------------------------------------------------------------------------
// A2: Actor Ask Timeout
// ---------------------------------------------------------------------------

func Test_ActorAsk_NormalReply_ReturnsValue(t *testing.T) {
	src := `
actor Counter {
  state count: Int = 0
  receive Inc { self.count += 1 }
  receive Get -> Int { self.count }
}
let c = spawn Counter()
c <- Inc
c.ask(Get) ?? -1
`
	assert.Equal(t, int64(1), evalInt(t, src))
}

func Test_ActorAsk_Timeout_ReturnsErrResult(t *testing.T) {
	// Shorten the ask timeout so the test runs in milliseconds rather than seconds.
	old := AskTimeout
	AskTimeout = 50 * time.Millisecond
	t.Cleanup(func() { AskTimeout = old })

	// `BusyForever` never replies — its receive runs an infinite loop, so
	// the ReplyCh stays empty and the ask must time out via AskTimeout. A
	// pure-Yoru busy loop avoids needing the stdlib Time provider in this
	// fresh interpreter.
	src := `
actor BusyForever {
  state n: Int = 0
  receive Get -> Int {
    while true { self.n += 1 }
    42
  }
}
let s = spawn BusyForever()
s.ask(Get)
`
	v := evalOK(t, src)
	assertErrResult(t, v, "ask_timeout")
}

func Test_ActorAsk_TimeoutDistinguishableFromNilReply(t *testing.T) {
	// An actor that explicitly replies nil should produce Result.Ok(nil),
	// NOT Result.Err. The Ok wrapping keeps the timeout case (Err) distinct
	// from a legitimate nil reply.
	src := `
actor NilReplier {
  receive Get -> Nil { nil }
}
let n = spawn NilReplier()
n.ask(Get)
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result EnumVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Ok", ev.Variant, "explicit nil reply should be Ok(nil), not Err")
	_, isNil := ev.Fields["value"].(*NilVal)
	require.True(t, isNil, "Ok payload should be NilVal")
}

// ---------------------------------------------------------------------------
// A3: Index Out of Bounds — no Go panic
// ---------------------------------------------------------------------------

func Test_ListIndex_InBounds_StillWorks(t *testing.T) {
	assert.Equal(t, int64(2), evalInt(t, `[1, 2, 3][1]`))
}

func Test_ListIndex_OutOfBounds_NoGoPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		v := evalOK(t, `[1, 2, 3][10]`)
		assertErrResult(t, v, "index_out_of_bounds")
	})
}

func Test_StringIndex_OutOfBounds_NoGoPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		v := evalOK(t, `"abc"[5]`)
		assertErrResult(t, v, "index_out_of_bounds")
	})
}

func Test_NegativeListIndex_ReturnsErr(t *testing.T) {
	v := evalOK(t, `[1, 2, 3][-1]`)
	assertErrResult(t, v, "index_out_of_bounds")
}

func Test_OOBIndex_CoalesceProvidesFallback(t *testing.T) {
	assert.Equal(t, int64(99), evalInt(t, `[1, 2, 3][10] ?? 99`))
}
