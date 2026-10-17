package interpreter

import (
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func installMetricOnly(interp *Interpreter) {
	interp.InstallProvider(&bareMetricProvider{counters: &metricCounters{series: map[string]*uint64{}}})
}

type metricCounters struct {
	series map[string]*uint64
}

func (c *metricCounters) inc(name string) {
	if s, ok := c.series[name]; ok {
		*s++
		return
	}
	v := uint64(1)
	c.series[name] = &v
}

type bareMetricProvider struct {
	counters *metricCounters
}

func (p *bareMetricProvider) EffectName() string { return "Metric" }

func (p *bareMetricProvider) Methods() map[string]Value {
	return map[string]Value{
		"inc": &BuiltinVal{Name: "Metric.inc", Fn: func(args []Value) (Value, error) {
			name, ok := args[0].(*StringVal)
			if !ok {
				return nil, nil
			}
			p.counters.inc(name.V)
			return &NilVal{}, nil
		}},
		"expose": &BuiltinVal{Name: "Metric.expose", Fn: func(args []Value) (Value, error) {
			var b strings.Builder
			for key, s := range p.counters.series {
				b.WriteString(key)
				b.WriteString(" ")
				b.WriteString(fmtUint(*s))
				b.WriteString("\n")
			}
			return &StringVal{V: b.String()}, nil
		}},
	}
}

func fmtUint(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func timeSleepMs(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func metricExpose(t *testing.T, interp *Interpreter) string {
	t.Helper()
	provider, ok := interp.ResolveEffectProvider("Metric")
	require.True(t, ok, "Metric provider must be installed")
	obj, ok := provider.(*ObjectVal)
	require.True(t, ok)
	fn, ok := obj.Fields["expose"].(*BuiltinVal)
	require.True(t, ok)
	v, err := fn.Fn(nil)
	require.NoError(t, err)
	return v.(*StringVal).V
}

const metricToolSrc = `
tool Echo {
  description: "echoes"
  input { text: String }
  output: String
  effect: []
  fn run(self, i: Echo.Input) -> String { i.text }
}
let a = Echo.run(text: "one")
let b = Echo.run(text: "two")
"done"
`

func TestAgentMetrics_ToolCallsCounted(t *testing.T) {
	interp := NewInterpreter()
	installMetricOnly(interp)

	res, err := interp.EvalSourceInto(metricToolSrc)
	require.NoError(t, err)
	require.Equal(t, "done", res.LastValue.(*StringVal).V)

	exposed := metricExpose(t, interp)
	assert.Contains(t, exposed, "yoru_agent_tool_calls_total")
	assert.Contains(t, exposed, `2`)
}

func TestAgentMetrics_DenialsCounted(t *testing.T) {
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
let denied = Secret.run(x: "nope")
"done"
`
	interp := NewInterpreter()
	installMetricOnly(interp)

	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	exposed := metricExpose(t, interp)
	assert.Contains(t, exposed, "yoru_agent_tool_denials_total")
}

func TestAgentMetrics_NoProvider_NoPanic(t *testing.T) {
	interp := NewInterpreter()
	assert.NotPanics(t, func() {
		_, err := interp.EvalSourceInto(metricToolSrc)
		require.NoError(t, err)
	})
}

func TestAgentMetrics_BreakerTripCounted(t *testing.T) {
	src := `
agent Flaky {
  model: "test"
  system: "s"
  config {
    max_turns: 1,
    circuit { threshold: 1, cooldown: 60s, fallback: .cached("degraded") },
  }
}
let f = spawn Flaky()
let r1 = f.chat("hello")
let r2 = f.chat("hello again")
"done"
`
	interp := NewInterpreter()
	installMetricOnly(interp)
	interp.SetLLMClient(failingClient{})

	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	deadline := 50
	exposed := ""
	for i := 0; i < deadline; i++ {
		exposed = metricExpose(t, interp)
		if strings.Contains(exposed, "yoru_agent_breaker_trips_total") {
			break
		}
		timeSleepMs(10)
	}
	assert.Contains(t, exposed, "yoru_agent_breaker_trips_total",
		"breaker should trip after threshold failures; got:\n%s", exposed)
}

var errFailing = errorString("llm down")

type failingClient struct{}

func (failingClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	return agent.CompletionResponse{}, errFailing
}

type errorString string

func (e errorString) Error() string { return string(e) }

func metricExposeSimple(interp *Interpreter) string {
	provider, ok := interp.ResolveEffectProvider("Metric")
	if !ok {
		return "NO PROVIDER"
	}
	obj, ok := provider.(*ObjectVal)
	if !ok {
		return "NOT OBJECT"
	}
	fn, ok := obj.Fields["expose"].(*BuiltinVal)
	if !ok {
		return "NO EXPOSE"
	}
	v, _ := fn.Fn(nil)
	return v.(*StringVal).V
}
