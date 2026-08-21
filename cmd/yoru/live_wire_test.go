package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Live wire-dump test: runs a real agent turn against OpenRouter and asserts
// the YORU_LLM_DEBUG file contains parseable request/response JSONL entries.
// Gated on YORU_LIVE_OPENROUTER (value = model, e.g. "stealth/ox-alpha") and
// OPENROUTER_API_KEY; skipped by default so the suite stays hermetic.
func TestLiveRun_WireDebug_CapturesRequestAndResponse(t *testing.T) {
	model := os.Getenv("YORU_LIVE_OPENROUTER")
	if model == "" || os.Getenv("OPENROUTER_API_KEY") == "" {
		t.Skip("set YORU_LIVE_OPENROUTER=<model> and OPENROUTER_API_KEY to run")
	}

	src := "agent Echo {\n" +
		"  model:  \"" + model + "\"\n" +
		"  system: \"Echo the user's word back verbatim. Reply with only that word.\"\n" +
		"}\n" +
		"let e = spawn Echo()\n" +
		"match e.chat(\"banana\") {\n" +
		"  Err(err) => { println(\"FAIL: \" + err.kind); forbidden() }\n" +
		"  Ok(reply) => println(\"OK: \" + reply)\n" +
		"}\n"

	dir := t.TempDir()
	script := filepath.Join(dir, "live_wire.yr")
	require.NoError(t, os.WriteFile(script, []byte(src), 0o644))
	wirePath := filepath.Join(dir, "wire.jsonl")
	t.Setenv("YORU_LLM_DEBUG", wirePath)

	res := runYoru(t, []string{"run", script}, "")
	out := res.stdout + res.stderr
	assert.Equal(t, 0, res.exitCode, "stdout/stderr: %s", out)
	assert.Contains(t, out, "OK:")

	f, err := os.Open(wirePath)
	require.NoError(t, err, "wire dump file must exist")
	defer func() { _ = f.Close() }()

	var sawRequest, sawResponse bool
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		var entry struct {
			Direction string          `json:"direction"`
			Payload   json.RawMessage `json:"payload"`
		}
		require.NoError(t, json.Unmarshal(sc.Bytes(), &entry), "line: %s", sc.Text())
		require.NotEmpty(t, entry.Direction)
		require.True(t, json.Valid(entry.Payload), "payload must be valid JSON")

		var payload struct {
			Model string `json:"model"`
		}
		require.NoError(t, json.Unmarshal(entry.Payload, &payload))
		assert.Equal(t, model, payload.Model)

		switch entry.Direction {
		case "request":
			sawRequest = true
		case "response":
			sawResponse = true
		}
	}
	require.NoError(t, sc.Err())
	assert.True(t, sawRequest, "wire dump must contain a request entry")
	assert.True(t, sawResponse, "wire dump must contain a response entry")
}
