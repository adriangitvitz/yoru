package journal

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sync"
)

type Entry struct {
	Seq      int             `json:"seq"`
	Key      string          `json:"key"`
	Kind     string          `json:"kind"`
	NS       string          `json:"ns,omitempty"`
	Method   string          `json:"method,omitempty"`
	ArgsSHA  string          `json:"args_sha256,omitempty"`
	Result   json.RawMessage `json:"result"`
	PrevHash string          `json:"prev_hash"`
	Hash     string          `json:"hash"`
}

type Journal struct {
	mu      sync.Mutex
	entries []Entry
	sink    io.Writer
}

func New() *Journal { return &Journal{} }

func Resume(prior []Entry) *Journal {
	return &Journal{entries: append([]Entry(nil), prior...)}
}

func (j *Journal) WithSink(w io.Writer) *Journal {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.sink = w
	return j
}

func (j *Journal) Append(e Entry) Entry {
	j.mu.Lock()
	defer j.mu.Unlock()
	e.Seq = len(j.entries)
	if len(j.entries) > 0 {
		e.PrevHash = j.entries[len(j.entries)-1].Hash
	}
	e.Hash = hashEntry(e)
	j.entries = append(j.entries, e)
	if j.sink != nil {
		if line, err := json.Marshal(e); err == nil {
			_, _ = j.sink.Write(append(line, '\n'))
			if s, ok := j.sink.(interface{ Sync() error }); ok {
				_ = s.Sync()
			}
		}
	}
	return e
}

func (j *Journal) Entries() []Entry {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]Entry(nil), j.entries...)
}

func hashEntry(e Entry) string {
	e.Hash = ""
	body, _ := json.Marshal(e)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func Verify(entries []Entry) int {
	prev := ""
	for i, e := range entries {
		if e.Seq != i || e.PrevHash != prev || e.Hash != hashEntry(e) {
			return i
		}
		prev = e.Hash
	}
	return -1
}

func Load(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

func Index(entries []Entry) map[string]Entry {
	idx := make(map[string]Entry, len(entries))
	for _, e := range entries {
		idx[e.Key] = e
	}
	return idx
}
