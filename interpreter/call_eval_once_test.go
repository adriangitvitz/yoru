package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func countingEval(t *testing.T, src string) (Value, int) {
	t.Helper()
	calls := 0
	interp := NewInterpreter()
	interp.InstallProvider(&mockEffect{name: "IO", calls: &calls})
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	return res.LastValue, calls
}

func TestCall_UserFunctionPositionalArgument_IsEvaluatedOnce(t *testing.T) {
	v, calls := countingEval(t, "fn id(x: String) -> String { x }\nid(IO.echo(\"a\"))")
	assert.Equal(t, "a", v.Inspect())
	assert.Equal(t, 1, calls)
}

func TestCall_UserFunctionNamedArgument_IsEvaluatedOnce(t *testing.T) {
	v, calls := countingEval(t, "fn id(x: String) -> String { x }\nid(x: IO.echo(\"a\"))")
	assert.Equal(t, "a", v.Inspect())
	assert.Equal(t, 1, calls)
}

func TestCall_ArgumentEvaluatingToNil_IsEvaluatedOnce(t *testing.T) {
	_, calls := countingEval(t, "fn id(x: Int) -> Int { x }\nid(IO.echo())")
	assert.Equal(t, 1, calls)
}

func TestCall_NestedCallsInArguments_EachRunOnce(t *testing.T) {
	_, calls := countingEval(t, "fn wrap(s: String) -> String { \"[\" + s + \"]\" }\nprintln(wrap(wrap(IO.echo(\"a\"))))")
	assert.Equal(t, 1, calls)
}

func TestCall_ToolCallInsideUserFunctionArgument_RunsOnce(t *testing.T) {
	interp, trail, _ := sinkInterp(t, governedTool("Ping", "HTTP"))

	evalIn(t, interp, `
tool Ping {
  description: "d"
  input { msg: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Ping.Input) -> String { HTTP.post("x", i.msg) }
}
fn report(r: String) -> String { r }
report(Ping.run(msg: "hi"))
`)

	assert.Len(t, trail.Entries(), 1, "got %+v", trail.Entries())
}
