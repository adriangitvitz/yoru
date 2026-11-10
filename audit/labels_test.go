package audit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudit_TrailWrittenBeforeLabels_StillVerifies(t *testing.T) {
	broken, err := VerifyFile("testdata/pre_labels_trail.jsonl")
	require.NoError(t, err)
	assert.Equal(t, -1, broken)
}

func TestAudit_FlowFields_OmittedWhenEmpty(t *testing.T) {
	raw, err := json.Marshal(New("c").Append(Entry{Tool: "T", Decision: Allowed}))
	require.NoError(t, err)
	for _, key := range []string{"arg_labels", "denied_flow", "endorsement"} {
		assert.NotContains(t, string(raw), `"`+key+`"`)
	}
}

func TestAudit_FlowFields_AreSerialized(t *testing.T) {
	e := New("c").Append(Entry{
		Tool: "Relay", Decision: Denied,
		ArgLabels:   []string{"untrusted"},
		DeniedFlow:  "untrusted to HTTP.post",
		Endorsement: &Endorsement{Label: "untrusted", Reason: "validated"},
	})
	raw, err := json.Marshal(e)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"arg_labels":["untrusted"]`)
	assert.Contains(t, string(raw), `"denied_flow":"untrusted to HTTP.post"`)
	assert.Contains(t, string(raw), `"endorsement":{"label":"untrusted","reason":"validated"}`)
}

func TestAudit_FlowFields_AreCoveredByTheHashChain(t *testing.T) {
	tr := New("c")
	tr.Append(Entry{Tool: "Send", Decision: Allowed, ArgLabels: []string{"untrusted"}})
	entries := tr.Entries()
	entries[0].ArgLabels = nil

	assert.Equal(t, 0, VerifyEntries(entries), "dropping a recorded label must break the chain")
}
