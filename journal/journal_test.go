package journal

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sample() *Journal {
	j := New()
	j.Append(Entry{Key: "main#1", Kind: "effect", NS: "HTTP", Method: "get", ArgsSHA: "a1", Result: []byte(`{"t":"String","val":"page"}`)})
	j.Append(Entry{Key: "main/agent:R#1#1", Kind: "llm", Result: []byte(`{"content":[]}`)})
	return j
}

func TestJournal_AppendChainsEntries(t *testing.T) {
	j := sample()
	entries := j.Entries()

	require.Len(t, entries, 2)
	assert.Equal(t, 0, entries[0].Seq)
	assert.Equal(t, "", entries[0].PrevHash)
	assert.Equal(t, entries[0].Hash, entries[1].PrevHash)
	assert.Equal(t, -1, Verify(entries))
}

func TestJournal_EditingAResultBreaksVerification(t *testing.T) {
	entries := sample().Entries()
	entries[0].Result = []byte(`{"t":"String","val":"tampered"}`)

	assert.Equal(t, 0, Verify(entries))
}

func TestJournal_SinkWritesJSONLThatLoadsBack(t *testing.T) {
	var buf bytes.Buffer
	j := New().WithSink(&buf)
	j.Append(Entry{Key: "main#1", Kind: "effect", NS: "DB", Method: "exec", ArgsSHA: "b2", Result: []byte(`{"t":"Int","val":1}`)})

	path := filepath.Join(t.TempDir(), "run.journal")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o644))
	loaded, err := Load(path)

	require.NoError(t, err)
	require.Len(t, loaded, 1)
	assert.Equal(t, "DB", loaded[0].NS)
	assert.JSONEq(t, `{"t":"Int","val":1}`, string(loaded[0].Result))
	assert.Equal(t, -1, Verify(loaded))
}

func TestJournal_IndexByKey(t *testing.T) {
	idx := Index(sample().Entries())
	e, ok := idx["main/agent:R#1#1"]
	require.True(t, ok)
	assert.Equal(t, "llm", e.Kind)
}
