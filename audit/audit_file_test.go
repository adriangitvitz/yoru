package audit

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleEntry(tool string) Entry {
	return Entry{
		Tool:           tool,
		AvailableTools: []string{tool},
		Effects:        []string{"FS"},
		Decision:       Allowed,
		Context:        Context{Agent: "cli"},
	}
}

// --- ts field ---

func TestAppend_EntryCarriesRFC3339Timestamp(t *testing.T) {
	tr := New("corr")
	before := time.Now()
	e := tr.Append(sampleEntry("T"))
	after := time.Now()

	require.NotEmpty(t, e.TS)
	ts, err := time.Parse(time.RFC3339Nano, e.TS)
	require.NoError(t, err, "TS must parse as RFC3339")
	assert.False(t, ts.Before(before.Add(-time.Second)))
	assert.False(t, ts.After(after.Add(time.Second)))
}

func TestAppend_TimestampSurvivesJSONRoundTrip(t *testing.T) {
	tr := New("corr")
	e := tr.Append(sampleEntry("T"))
	data, err := json.Marshal(e)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"ts":`)
}

// --- AppendAndFlush (streaming writer) ---

func TestAppendAndFlush_WritesJSONLPerEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trail.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)

	tr := New("corr").WithSink(f)
	tr.AppendAndFlush(sampleEntry("A"))
	tr.AppendAndFlush(sampleEntry("B"))
	require.NoError(t, f.Close())

	entries, err := LoadTrailFile(path)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, "A", entries[0].Tool)
	assert.Equal(t, "B", entries[1].Tool)
	assert.Equal(t, 0, entries[0].Seq)
	assert.Equal(t, 1, entries[1].Seq)
	assert.Equal(t, entries[0].Hash, entries[1].PrevHash, "chain links across flushed entries")
}

func TestAppendAndFlush_SurvivesCrashBeforeExit(t *testing.T) {
	// Simulate a crashed run: entries flushed to the file, process never
	// reaches the exit-time writer. The file must contain complete JSONL.
	path := filepath.Join(t.TempDir(), "trail.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)

	tr := New("crash").WithSink(f)
	for i := 0; i < 3; i++ {
		tr.AppendAndFlush(sampleEntry("T"))
	}
	require.NoError(t, f.Sync())
	// No Close, no exit-time write — the process "dies" here. We read the
	// file from another handle to simulate post-crash inspection.
	require.NoError(t, f.Close())

	entries, err := LoadTrailFile(path)
	require.NoError(t, err)
	assert.Len(t, entries, 3)
	assert.Equal(t, -1, VerifyEntries(entries))
}

func TestTrailWithoutSink_AppendAndFlushStillRecordsInMemory(t *testing.T) {
	tr := New("corr")
	e := tr.AppendAndFlush(sampleEntry("T"))
	assert.Equal(t, 1, tr.Len())
	assert.NotEmpty(t, e.Hash)
}

// --- VerifyFile / LoadTrailFile ---

func TestVerifyFile_IntactTrail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trail.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	tr := New("corr").WithSink(f)
	tr.AppendAndFlush(sampleEntry("A"))
	tr.AppendAndFlush(sampleEntry("B"))
	require.NoError(t, f.Close())

	broken, err := VerifyFile(path)
	require.NoError(t, err)
	assert.Equal(t, -1, broken)
}

func TestVerifyFile_TamperedEntryReportsFirstBadSeq(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trail.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	tr := New("corr").WithSink(f)
	tr.AppendAndFlush(sampleEntry("A"))
	tr.AppendAndFlush(sampleEntry("B"))
	tr.AppendAndFlush(sampleEntry("C"))
	require.NoError(t, f.Close())

	// Tamper with entry 1's tool name in the raw file.
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	tampered := strings.Replace(string(data), `"tool":"B"`, `"tool":"EVIL"`, 1)
	require.NotEqual(t, string(data), tampered)
	require.NoError(t, os.WriteFile(path, []byte(tampered), 0o644))

	broken, err := VerifyFile(path)
	require.NoError(t, err)
	assert.Equal(t, 1, broken, "first sequence number whose hash no longer matches")
}

func TestVerifyFile_LegacyJSONArrayAccepted(t *testing.T) {
	// The pre-streaming format: a pretty-printed JSON array written by the
	// exit-time writer.
	tr := New("legacy")
	tr.Append(sampleEntry("A"))
	tr.Append(sampleEntry("B"))
	data, err := json.MarshalIndent(tr.Entries(), "", "  ")
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "legacy.json")
	require.NoError(t, os.WriteFile(path, data, 0o644))

	broken, err := VerifyFile(path)
	require.NoError(t, err)
	assert.Equal(t, -1, broken, "legacy array with intact chain verifies")
}

func TestLoadTrailFile_MalformedLineReportsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.jsonl")
	require.NoError(t, os.WriteFile(path, []byte("{not json}\n"), 0o644))
	_, err := LoadTrailFile(path)
	require.Error(t, err)
}

func TestLoadTrailFile_EmptyFileVerifies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.jsonl")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	broken, err := VerifyFile(path)
	require.NoError(t, err)
	assert.Equal(t, -1, broken)
}

// --- VerifyEntries reports the first broken seq ---

func TestVerifyEntries_ReorderedEntryBreaksChain(t *testing.T) {
	tr := New("corr")
	e0 := tr.Append(sampleEntry("A"))
	e1 := tr.Append(sampleEntry("B"))
	// Swap order.
	broken := VerifyEntries([]Entry{e1, e0})
	assert.Equal(t, 0, broken)
}

// --- helpers used by the CLI ---

func TestLoadTrailFile_ReaderScansLongLines(t *testing.T) {
	// available_tools can be large; ensure the scanner buffer handles it.
	big := make([]string, 5000)
	for i := range big {
		big[i] = "tool-with-a-reasonably-long-name"
	}
	e := sampleEntry("T")
	e.AvailableTools = big

	path := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	tr := New("corr").WithSink(f)
	tr.AppendAndFlush(e)
	require.NoError(t, f.Close())

	entries, err := LoadTrailFile(path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Len(t, entries[0].AvailableTools, 5000)
}

func TestJSONLOneEntryPerLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shape.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	tr := New("corr").WithSink(f)
	tr.AppendAndFlush(sampleEntry("A"))
	tr.AppendAndFlush(sampleEntry("B"))
	require.NoError(t, f.Close())

	file, err := os.Open(path)
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	sc := bufio.NewScanner(file)
	var lines int
	for sc.Scan() {
		lines++
		var m map[string]any
		require.NoError(t, json.Unmarshal(sc.Bytes(), &m))
	}
	require.NoError(t, sc.Err())
	assert.Equal(t, 2, lines)
}
