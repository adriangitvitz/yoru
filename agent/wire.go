package agent

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

var (
	wireSinkMu sync.Mutex
	wireSink   io.Writer
)

func SetWireDumpSink(w io.Writer) {
	wireSinkMu.Lock()
	defer wireSinkMu.Unlock()
	wireSink = w
}

func WireDumpSinkFromEnv(val string) (io.WriteCloser, error) {
	if val == "" {
		return nil, nil
	}
	if val == "stderr" {
		return nopCloser{os.Stderr}, nil
	}
	return os.Create(val)
}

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
