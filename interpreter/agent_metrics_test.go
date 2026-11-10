package interpreter

import (
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installMetricOnly registers a bare Metric provider (mirrors
// stdlib.NewMetricProvider without the stdlib import — the interpreter
// package cannot import stdlib, cycle).
func installMetricOnly(interp *Interpreter) {
	interp.InstallProvider(&bareMetricProvider{counters: &metricCounters{series: map[string]*uint64{}}})
}

// metricCounters is the tiny counter registry behind the bare provider.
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

// bareMetricProvider is a minimal Metric stand-in exposing the same
// inc/expose semantics the stdlib MetricProvider provides, so the
// interpreter package can test counter emission without an import cycle.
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

// metricExpose renders the Metric provider's registry.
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

// Agent metric counters (agent-observability, design D4): tool calls,
// capability denials, and breaker trips increment Metric-provider counters
// that surface on /metrics. Without a Metric provider, behavior is
// identical (best-effort emission, no panic).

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
	// Two direct tool.run invocations.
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
	interp := NewInterpreter() // no providers installed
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

	// Wait for the breaker goroutine to process releases.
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

// failingClient is an LLMClient whose Complete always errors, so each
// agent turn is a Run error → breaker failure.
type failingClient struct{}

func (failingClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	return agent.CompletionResponse{}, errFailing
}

type errorString string

func (e errorString) Error() string { return string(e) }

// metricExposeSimple is the non-test-helper variant used by ad-hoc debug
// tests; returns "NO PROVIDER" when Metric is absent.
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
