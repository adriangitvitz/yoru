package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Agent metric counters surface on /metrics (agent-observability, D4):
// a service-hosted program that performs capability-denied tool calls
// exposes yoru_agent_tool_denials_total through the auto endpoint.

func TestMetricsEndpoint_ExposesAgentDenialCounters(t *testing.T) {
	ts, _ := metricsTestServer(t, `
capability gated {}

tool Secret {
  description: "s"
  input { x: String }
  output: String
  capability: [.gated]
  effect: []
  fn run(self, i: Secret.Input) -> String { i.x }
}

fn root(req: Request) -> String {
  let denied = Secret.run(x: "nope")
  "ok"
}

service API {
  GET "/" -> root
  transport: .http(port: 8080)
}
`)
	// Trigger the handler (one denied tool call inside it).
	status, _, _ := get(t, ts.URL+"/")
	assert.Equal(t, 200, status)

	_, body, _ := get(t, ts.URL+"/metrics")
	require.Contains(t, body, "yoru_agent_tool_denials_total",
		"denial counter must be exposed on /metrics; got:\n%s", body)
	assert.Contains(t, body, `reason="capability_denied"`)
}

func TestMetricsEndpoint_ExposesToolCallCounters(t *testing.T) {
	ts, _ := metricsTestServer(t, `
tool Echo {
  description: "e"
  input { text: String }
  output: String
  effect: []
  fn run(self, i: Echo.Input) -> String { i.text }
}

fn root(req: Request) -> String {
  let a = Echo.run(text: "one")
  let b = Echo.run(text: "two")
  "ok"
}

service API {
  GET "/" -> root
  transport: .http(port: 8080)
}
`)
	status, _, _ := get(t, ts.URL+"/")
	assert.Equal(t, 200, status)

	_, body, _ := get(t, ts.URL+"/metrics")
	require.Contains(t, body, "yoru_agent_tool_calls_total")
	assert.Contains(t, body, `tool="Echo"`)
	// Two calls → value 2 on the same series.
	lines := strings.Split(body, "\n")
	for _, ln := range lines {
		if strings.HasPrefix(ln, "yoru_agent_tool_calls_total{tool=\"Echo\"}") {
			assert.Contains(t, ln, " 2", "two Echo.run calls must count 2: %s", ln)
		}
	}
}
