package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const echoToolSrc = `
tool Echo {
  description: "echo"
  input { s: String }
  output: String
  fn run(self, i: Echo.Input) -> String { i.s }
}
`

func TestInvokeToolJSONLabelled_InputsCarryLabelsAndResultLabelsAreReported(t *testing.T) {
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(echoToolSrc)
	require.NoError(t, err)

	out, labels, err := interp.InvokeToolJSONLabelled("Echo", []byte(`{"s":"hi"}`), LabelUntrusted)

	require.NoError(t, err)
	assert.Equal(t, "hi", out)
	assert.Equal(t, LabelUntrusted, labels)
}

func TestInvokeToolJSON_UnlabelledInvocationReportsNoLabels(t *testing.T) {
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(echoToolSrc)
	require.NoError(t, err)

	out, labels, err := interp.InvokeToolJSONLabelled("Echo", []byte(`{"s":"hi"}`), 0)

	require.NoError(t, err)
	assert.Equal(t, "hi", out)
	assert.Equal(t, Label(0), labels)
}

func TestInvokeToolJSONLabelled_ResultLabelsIncludeSourcesTheToolRead(t *testing.T) {
	interp := NewInterpreter()
	calls := 0
	interp.InstallProvider(&mockEffect{name: "IO", calls: &calls})
	_, err := interp.EvalSourceRaw(`
tool Peek {
  description: "peek"
  input { s: String }
  output: String
  fn run(self, i: Peek.Input) -> String { IO.echo(i.s) }
}
`)
	require.NoError(t, err)

	_, labels, err := interp.InvokeToolJSONLabelled("Peek", []byte(`{"s":"hi"}`), 0)

	require.NoError(t, err)
	assert.Equal(t, LabelUntrusted, labels)
}
