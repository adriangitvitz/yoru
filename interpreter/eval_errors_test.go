package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const lookupAgent = `
tool Lookup {
  description: "lookup"
  input { id: String }
  output: String
  effect: []
  fn run(self, i: Lookup.Input) -> String { "customer " + i.id }
}
agent Support {
  model: "m"
  system: "s"
  tools: [Lookup]
}
`

func TestEval_ChatFailureFailsEvalWithoutReplyExpectation(t *testing.T) {
	results := runEvals(t, lookupAgent+`
eval RunsOut {
  agent: Support
  prompt: "p"
  script: [ call(Lookup, id: "1") ]
  expect { calls: [Lookup] }
}`)
	out := results["RunsOut"]
	assert.False(t, out.Passed)
	assert.Equal(t, []string{"chat failed: agent_error: LLM error on turn 1: script exhausted after 1 steps"}, out.Failures)
}

func TestEval_ErrorExpectation_PassesOnMatchingKind(t *testing.T) {
	results := runEvals(t, lookupAgent+`
eval RunsOut {
  agent: Support
  prompt: "p"
  script: [ call(Lookup, id: "1") ]
  expect {
    calls: [Lookup]
    error: "agent_error"
  }
}`)
	out := results["RunsOut"]
	assert.True(t, out.Passed, "failures: %v", out.Failures)
}

func TestEval_ErrorExpectation_FailsWhenChatSucceeds(t *testing.T) {
	results := runEvals(t, lookupAgent+`
eval Fine {
  agent: Support
  prompt: "p"
  script: [ reply("ok") ]
  expect { error: "agent_error" }
}`)
	assert.Equal(t, []string{`expected the chat to fail with "agent_error"; it succeeded`}, results["Fine"].Failures)
}

func TestEval_ChatFailureReportedOnceWithReplyExpectation(t *testing.T) {
	results := runEvals(t, lookupAgent+`
eval RunsOut {
  agent: Support
  prompt: "p"
  script: [ call(Lookup, id: "1") ]
  expect { reply: contains("x") }
}`)
	assert.Equal(t, []string{"chat failed: agent_error: LLM error on turn 1: script exhausted after 1 steps"}, results["RunsOut"].Failures)
}

func TestAgent_OutputInvalid_MessageHasNoRepeatedKind(t *testing.T) {
	results := runEvals(t, `
agent Classifier {
  model: "m"
  system: "s"
  output { category: String, confidence: Float }
  config { retry_invalid_output: 1 }
}
eval Invalid {
  agent: Classifier
  prompt: "p"
  script: [ reply("{\"category\": \"billing\"}"), reply("{\"category\": \"billing\"}") ]
  expect { reply: contains("billing") }
}`)
	assert.Equal(t, []string{`chat failed: agent_output_invalid: missing required field "confidence"`}, results["Invalid"].Failures)
}
