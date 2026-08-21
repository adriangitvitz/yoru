package agent

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

// Wire dump sink: when YORU_LLM_DEBUG is set, every LLM request and response
// body is written here as JSONL (one line per direction) so a developer can
// replay or inspect exactly what the model saw and said. Opt-in via
// environment only — wire dumps are an operator concern, not program config.

var (
	wireSinkMu sync.Mutex
	wireSink   io.Writer
)

// SetWireDumpSink installs (or with nil, removes) the wire-dump sink.
// Thread-safe; used by cmd/yoru at startup and by tests.
func SetWireDumpSink(w io.Writer) {
	wireSinkMu.Lock()
	defer wireSinkMu.Unlock()
	wireSink = w
}

// WireDumpSinkFromEnv parses a YORU_LLM_DEBUG value into a sink writer.
// "stderr" selects os.Stderr; any other non-empty value is treated as a file
// path, created/truncated. Empty string returns (nil, nil) — wire dump off.
// A path that cannot be opened is a loud error, never a silent fallback.
func WireDumpSinkFromEnv(val string) (io.WriteCloser, error) {
	if val == "" {
		return nil, nil
	}
	if val == "stderr" {
		return nopCloser{os.Stderr}, nil
	}
	return os.Create(val)
}

// DumpWire writes one JSONL line {ts, direction, payload} to the installed
// sink. No-op when no sink is installed. Best-effort: write errors are
// discarded — wire logging must never break an agent run.
func DumpWire(direction string, payload []byte) {
	wireSinkMu.Lock()
	w := wireSink
	wireSinkMu.Unlock()
	if w == nil {
		return
	}

	entry, err := json.Marshal(map[string]any{
		"ts":        time.Now().UTC().Format(time.RFC3339Nano),
		"direction": direction,
		"payload":   json.RawMessage(payload),
	})
	if err != nil {
		// Payload was not valid JSON (e.g. an error body); wrap it as a string.
		entry, err = json.Marshal(map[string]any{
			"ts":        time.Now().UTC().Format(time.RFC3339Nano),
			"direction": direction,
			"payload":   string(payload),
		})
		if err != nil {
			return
		}
	}
	_, _ = w.Write(append(entry, '\n'))
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
