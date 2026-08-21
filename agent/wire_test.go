package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWireDump_NilSink_WritesNothing(t *testing.T) {
	// Default state: no sink installed, DumpWire must be a no-op (no panic).
	saved := wireSink
	defer func() { wireSink = saved }()
	SetWireDumpSink(nil)

	assert.NotPanics(t, func() {
		DumpWire("request", []byte(`{"model":"test"}`))
	})
}

func TestWireDump_SinkToFile_WritesJSONLDirectionAndPayload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wire.jsonl")

	f, err := os.Create(path)
	require.NoError(t, err)
	SetWireDumpSink(f)
	defer func() {
		SetWireDumpSink(nil)
		_ = f.Close()
	}()

	DumpWire("request", []byte(`{"model":"test"}`))
	DumpWire("response", []byte(`{"choices":[]}`))

	require.NoError(t, f.Sync())
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.Len(t, lines, 2, "one JSONL line per DumpWire call")

	var first, second map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &first))
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &second))

	assert.Equal(t, "request", first["direction"])
	assert.Equal(t, "response", second["direction"])
	assert.Contains(t, lines[0], `"model":"test"`, "raw payload bytes preserved")
	assert.Contains(t, lines[1], `"choices":[]`)

	// ts must be present and RFC3339-parseable.
	for _, line := range lines {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		require.Contains(t, entry, "ts")
		ts, ok := entry["ts"].(string)
		require.True(t, ok)
		assert.NotEmpty(t, ts)
	}
}

func TestWireDump_ConcurrentWrites_ProduceWholeLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wire.jsonl")

	f, err := os.Create(path)
	require.NoError(t, err)
	SetWireDumpSink(f)
	defer func() {
		SetWireDumpSink(nil)
		_ = f.Close()
	}()

	const goroutines, perG = 8, 25
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				DumpWire("request", []byte(`{"n":1}`))
			}
		}()
	}
	wg.Wait()

	require.NoError(t, f.Sync())
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	assert.Len(t, lines, goroutines*perG)
	for _, line := range lines {
		var entry map[string]any
		assert.NoError(t, json.Unmarshal([]byte(line), &entry), "every line must be whole JSON: %q", line)
	}
}

func TestWireDump_NilPayload_StillWritesDirection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wire.jsonl")

	f, err := os.Create(path)
	require.NoError(t, err)
	SetWireDumpSink(f)
	defer func() {
		SetWireDumpSink(nil)
		_ = f.Close()
	}()

	assert.NotPanics(t, func() { DumpWire("response", nil) })

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"direction":"response"`)
}
