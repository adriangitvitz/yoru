package audit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

func LoadTrailFile(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("audit: read trail: %w", err)
	}
	return ParseTrail(data)
}

func ParseTrail(data []byte) ([]Entry, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}

	if trimmed[0] == '[' {
		var entries []Entry
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, fmt.Errorf("audit: parse legacy array: %w", err)
		}
		return entries, nil
	}

	var entries []Entry
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("audit: parse line %d: %w", lineNo, err)
		}
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("audit: scan trail: %w", err)
	}
	return entries, nil
}

func VerifyEntries(entries []Entry) int {
	prev := ""
	for i, e := range entries {
		if e.Seq != i || e.PrevHash != prev {
			return i
		}
		if e.Hash != hashEntry(e) {
			return i
		}
		prev = e.Hash
	}
	return -1
}

func VerifyFile(path string) (int, error) {
	entries, err := LoadTrailFile(path)
	if err != nil {
		return -1, err
	}
	return VerifyEntries(entries), nil
}

func OpenFile(path, correlationID string) (*Trail, *os.File, error) {
	var prior []Entry
	data, err := os.ReadFile(path)
	switch {
	case err == nil && len(bytes.TrimSpace(data)) > 0:
		if bytes.TrimSpace(data)[0] == '[' {
			return nil, nil, fmt.Errorf("%s holds a legacy JSON-array trail; refusing to append JSONL to it", path)
		}
		if prior, err = ParseTrail(data); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		if seq := VerifyEntries(prior); seq != -1 {
			return nil, nil, fmt.Errorf("%s: existing chain is broken at seq %d; refusing to extend it", path, seq)
		}
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return nil, nil, err
	}
	trail, _ := Resume(correlationID, prior)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, err
	}
	trail.WithSink(f)
	return trail, f, nil
}
