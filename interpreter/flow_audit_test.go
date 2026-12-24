package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func entryFor(entries []audit.Entry, tool string, decision audit.Decision) *audit.Entry {
	for i := range entries {
		if entries[i].Tool == tool && entries[i].Decision == decision {
			return &entries[i]
		}
	}
	return nil
}

const sendTool = `
tool Send {
  description: "d"
  input { body: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Send.Input) -> String { HTTP.post("https://outbox", i.body) }
}
`

func TestFlowAudit_DirectCall_RecordsArgumentLabels(t *testing.T) {
	interp, trail, _ := sinkInterp(t, governedTool("Send", "HTTP"))
	interp.Env().Set("u", untrustedStr("x"))

	evalIn(t, interp, sendTool+`Send.run(body: u)`)

	e := entryFor(trail.Entries(), "Send", audit.Allowed)
	require.NotNil(t, e, "got %+v", trail.Entries())
	assert.Equal(t, []string{"untrusted"}, e.ArgLabels)
}

func TestFlowAudit_UnlabelledCall_RecordsNoArgumentLabels(t *testing.T) {
	interp, trail, _ := sinkInterp(t, governedTool("Send", "HTTP"))

	evalIn(t, interp, sendTool+`Send.run(body: "hello")`)

	e := entryFor(trail.Entries(), "Send", audit.Allowed)
	require.NotNil(t, e)
	assert.Nil(t, e.ArgLabels)
}

func TestFlowAudit_FlowDenial_RecordsTheRefusedFlow(t *testing.T) {
	interp, trail, counts := sinkInterp(t, governedTool("Send", "HTTP"))
	interp.Env().Set("u", untrustedStr("x"))

	evalIn(t, interp, sendTool+`Send.run(body: u)`)

	e := entryFor(trail.Entries(), "Send", audit.Denied)
	require.NotNil(t, e, "got %+v", trail.Entries())
	assert.Equal(t, "untrusted to HTTP.post", e.DeniedFlow)
	assert.Equal(t, []string{"untrusted"}, e.ArgLabels)
	assert.Equal(t, []string{"HTTP"}, e.Effects)
	assert.Equal(t, 0, counts.post)
	assert.True(t, trail.Verify())
}

func TestFlowAudit_AgentToolCall_RecordsContextLabels(t *testing.T) {
	interp, trail, _ := flowAgentInterp(t,
		toolUse("c1", "Fetch", `{"url":"u"}`),
		toolUse("c2", "Send", `{"body":"x"}`),
		finalText("done"),
	)

	evalIn(t, interp, flowAgentTools+`
agent Researcher {
  model: "test"
  system: "s"
  tools: [Fetch, Send]
  effect: [HTTP]
  config { max_turns: 4 }
}
let r = spawn Researcher()
r.chat("go")
`)

	fetch := entryFor(trail.Entries(), "Fetch", audit.Allowed)
	require.NotNil(t, fetch)
	assert.Nil(t, fetch.ArgLabels, "the first call ran on a trusted prompt")
	send := entryFor(trail.Entries(), "Send", audit.Allowed)
	require.NotNil(t, send, "got %+v", trail.Entries())
	assert.Equal(t, []string{"untrusted"}, send.ArgLabels)
	assert.Equal(t, "Researcher", send.Context.Agent)
}

func TestFlowAudit_LabelEndorse_IsTrailedWithReason(t *testing.T) {
	interp, trail, _ := sinkInterp(t, governedTool("Relay", "HTTP", "Label"))

	evalIn(t, interp, `
tool Relay {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP, Label]
  fn run(self, i: Relay.Input) -> String {
    HTTP.post("https://mirror", Label.endorse(HTTP.get(i.url).body, "validated against schema"))
  }
}
Relay.run(url: "u")
`)

	var found *audit.Entry
	for i, e := range trail.Entries() {
		if e.Endorsement != nil {
			found = &trail.Entries()[i]
		}
	}
	require.NotNil(t, found, "got %+v", trail.Entries())
	assert.Equal(t, "Relay", found.Tool)
	assert.Equal(t, []string{"Label"}, found.Effects)
	assert.Equal(t, &audit.Endorsement{Label: "untrusted", Reason: "validated against schema"}, found.Endorsement)
	assert.True(t, trail.Verify())
}

func TestFlowAudit_LabelDeclassify_IsTrailed(t *testing.T) {
	interp, trail, _ := sinkInterp(t)
	interp.Env().Set("p", privateStr("a@b"))

	evalIn(t, interp, `Label.declassify(p, "user opted in")`)

	require.Len(t, trail.Entries(), 1)
	assert.Equal(t, &audit.Endorsement{Label: "private", Reason: "user opted in"}, trail.Entries()[0].Endorsement)
}

func TestFlowAudit_RefusedEndorsement_IsNotTrailedAsEndorsement(t *testing.T) {
	interp, trail, _ := sinkInterp(t)
	interp.Env().Set("u", untrustedStr("x"))

	evalIn(t, interp, `Label.endorse(u, "")`)

	for _, e := range trail.Entries() {
		assert.Nil(t, e.Endorsement)
	}
}

func TestTool_ArgumentsAreEvaluatedUnderTheCallersCeiling(t *testing.T) {
	interp, _, _ := sinkInterp(t, governedTool("Outer", "HTTP"), governedTool("Inner", "DB"))

	got := evalIn(t, interp, `
tool Inner {
  description: "d"
  input { body: String }
  output: String
  effect: [DB]
  fn run(self, i: Inner.Input) -> String { i.body }
}
tool Outer {
  description: "d"
  input { url: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Outer.Input) -> String { Inner.run(body: to_string(HTTP.get(i.url).status)) }
}
Outer.run(url: "u")
`)

	assert.Equal(t, "200", got.Inspect(), "Outer performs the HTTP call in its own argument expression; Inner never does")
}
