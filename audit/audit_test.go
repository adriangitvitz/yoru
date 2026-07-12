package audit

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrail_AppendChainsAndStamps(t *testing.T) {
	tr := New("corr-1")
	a := tr.Append(Entry{Tool: "A", Decision: Allowed})
	b := tr.Append(Entry{Tool: "B", Decision: Allowed})

	assert.Equal(t, 0, a.Seq)
	assert.Equal(t, 1, b.Seq)
	assert.Equal(t, "corr-1", a.CorrelationID)
	assert.Empty(t, a.PrevHash, "first entry has no predecessor")
	assert.Equal(t, a.Hash, b.PrevHash, "each entry links to its predecessor")
	assert.NotEmpty(t, b.Hash)
}

func TestTrail_VerifyIntact(t *testing.T) {
	tr := New("c")
	tr.Append(Entry{Tool: "A", Decision: Allowed})
	tr.Append(Entry{Tool: "B", Decision: Denied, DeniedCap: "x"})
	assert.True(t, tr.Verify())
}

func TestTrail_TamperBreaksChain(t *testing.T) {
	tr := New("c")
	tr.Append(Entry{Tool: "A", Decision: Allowed})
	tr.Append(Entry{Tool: "B", Decision: Allowed})
	require.True(t, tr.Verify())

	// Edit a stored entry in place (simulating post-hoc tampering).
	tr.entries[0].Tool = "EVIL"
	assert.False(t, tr.Verify(), "editing a recorded entry must break the chain")
}

func TestTrail_ReorderBreaksChain(t *testing.T) {
	tr := New("c")
	tr.Append(Entry{Tool: "A", Decision: Allowed})
	tr.Append(Entry{Tool: "B", Decision: Allowed})
	require.True(t, tr.Verify())

	tr.entries[0], tr.entries[1] = tr.entries[1], tr.entries[0]
	assert.False(t, tr.Verify(), "reordering entries must break the chain")
}

func TestTrail_DoesNotRecordInterpretability(t *testing.T) {
	tr := New("c")
	e := tr.Append(Entry{
		Tool:     "Fetch",
		Decision: Allowed,
		Context:  Context{Agent: "Runner", GrantedCaps: []string{"Web"}},
	})
	raw, err := json.Marshal(e)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))

	// Positively records authority/decision...
	assert.Contains(t, m, "decision")
	assert.Contains(t, m, "tool")
	assert.Contains(t, m, "context")
	// ...and NEVER model interpretability.
	for _, banned := range []string{"prompt", "reasoning", "rationale", "logits", "messages", "why"} {
		assert.NotContains(t, m, banned, "trail must not record model interpretability")
	}
	ctx := m["context"].(map[string]any)
	for _, banned := range []string{"prompt", "reasoning", "rationale"} {
		assert.NotContains(t, ctx, banned)
	}
}

func TestTrail_ConcurrentAppendsAreChained(t *testing.T) {
	tr := New("c")
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); tr.Append(Entry{Tool: "T", Decision: Allowed}) }()
	}
	wg.Wait()
	assert.Equal(t, 50, tr.Len())
	assert.True(t, tr.Verify(), "chain must be intact after concurrent appends")
}
