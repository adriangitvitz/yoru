package stdlib

import (
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Subprocess Effect Provider
//
// Subprocess.run(cmd, args, stdin?, timeout_ms?) returns
// SubprocessResult { stdout, stderr, exit_code } on completion (even when
// the child exits non-zero). Spawn failure (not-found), bad arguments, and
// timeout return Result.Err with a stable `kind`.
// ---------------------------------------------------------------------------

func newSubprocessInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	p := NewSubprocessProvider()
	p.DefaultTimeout = 5 * time.Second
	interp.InstallProvider(p)
	return interp
}

func subprocessResultField(t *testing.T, v interpreter.Value, field string) interpreter.Value {
	t.Helper()
	obj, ok := v.(*interpreter.ObjectVal)
	require.True(t, ok, "expected SubprocessResult ObjectVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "SubprocessResult", obj.TypeName)
	val, exists := obj.Fields[field]
	require.True(t, exists, "expected field %q", field)
	return val
}

func Test_Subprocess_Run_EchoesStdoutAndZeroExit(t *testing.T) {
	interp := newSubprocessInterp(t)
	res := evalRaw(t, interp, `Subprocess.run("/bin/echo", ["hello", "world"])`)
	stdout := subprocessResultField(t, res, "stdout").(*interpreter.StringVal).V
	exit := subprocessResultField(t, res, "exit_code").(*interpreter.IntVal).V
	assert.Equal(t, "hello world\n", stdout)
	assert.Equal(t, int64(0), exit)
}

func Test_Subprocess_Run_CapturesStderrAndNonZeroExit(t *testing.T) {
	interp := newSubprocessInterp(t)
	// `sh -c 'echo err 1>&2; exit 2'` — emits to stderr, exits 2.
	res := evalRaw(t, interp, `Subprocess.run("/bin/sh", ["-c", "echo bang 1>&2; exit 2"])`)
	stderr := subprocessResultField(t, res, "stderr").(*interpreter.StringVal).V
	exit := subprocessResultField(t, res, "exit_code").(*interpreter.IntVal).V
	assert.Equal(t, "bang\n", stderr)
	assert.Equal(t, int64(2), exit)
}

func Test_Subprocess_Run_ForwardsStdinToChild(t *testing.T) {
	interp := newSubprocessInterp(t)
	res := evalRaw(t, interp, `Subprocess.run("/bin/cat", [], "piped-input\n")`)
	stdout := subprocessResultField(t, res, "stdout").(*interpreter.StringVal).V
	assert.Equal(t, "piped-input\n", stdout)
}

func Test_Subprocess_Run_NotFoundReturnsResultErr(t *testing.T) {
	interp := newSubprocessInterp(t)
	res := evalRaw(t, interp, `Subprocess.run("/does/not/exist", [])`)
	assertErrResult(t, res, "subprocess_spawn_failed")
}

func Test_Subprocess_Run_TimeoutReturnsResultErr(t *testing.T) {
	interp := newSubprocessInterp(t)
	// timeout_ms = 200, child sleeps 5s → should kill and return timeout
	res := evalRaw(t, interp, `Subprocess.run("/bin/sleep", ["5"], "", 200)`)
	assertErrResult(t, res, "subprocess_timeout")
}

func Test_Subprocess_Run_MissingArgsReturnsBadArgs(t *testing.T) {
	interp := newSubprocessInterp(t)
	res := evalRaw(t, interp, `Subprocess.run("/bin/echo")`)
	assertErrResult(t, res, "subprocess_bad_args")
}

func Test_Subprocess_Run_NonStringArgReturnsBadArgs(t *testing.T) {
	interp := newSubprocessInterp(t)
	res := evalRaw(t, interp, `Subprocess.run("/bin/echo", [1, 2])`)
	assertErrResult(t, res, "subprocess_bad_args")
}
