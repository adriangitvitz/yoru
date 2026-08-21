package interpreter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Breaker stderr event lines (design D4): the default emitter installed by
// the agent bridge prints `[breaker] <agent> from→to` per transition. The
// hook itself is unit-tested in circuit_breaker_events_test.go; here we
// verify the bridge installs it and the trip path emits.

func TestBreakerEmitter_InstalledByBridge(t *testing.T) {
	interp := NewInterpreter()
	installMetricOnly(interp)
	interp.SetLLMClient(failingClient{})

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
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	// The breaker for Flaky must carry a non-nil onTransition (the stderr
	// emitter) and its name.
	interp.circuitMu.Lock()
	var b *circuitBreaker
	for _, cb := range interp.circuitBreakers {
		b = cb
	}
	interp.circuitMu.Unlock()
	require.NotNil(t, b, "breaker must exist for the declared agent")
	assert.Equal(t, "Flaky", b.name)
	assert.NotNil(t, b.onTransition, "bridge must install the transition emitter")
}

func TestBreakerEmitter_TripIncrementsCounter(t *testing.T) {
	interp := NewInterpreter()
	installMetricOnly(interp)
	interp.SetLLMClient(failingClient{})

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
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	// Poll briefly for the breaker goroutine to process the release.
	exposed := ""
	for i := 0; i < 50; i++ {
		exposed = metricExpose(t, interp)
		if contains(exposed, "yoru_agent_breaker_trips_total") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	assert.Contains(t, exposed, "yoru_agent_breaker_trips_total")
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
