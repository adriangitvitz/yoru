package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"
	"time"
)

type Decision string

const (
	Allowed Decision = "allowed"
	Denied  Decision = "denied"
)

type ApprovalOutcome string

const (
	ApprovalApproved ApprovalOutcome = "approved"
	ApprovalDenied   ApprovalOutcome = "denied"
	ApprovalTimedOut ApprovalOutcome = "timed_out"
)

type Context struct {
	Agent       string   `json:"agent,omitempty"`
	GrantedCaps []string `json:"granted_capabilities,omitempty"`
}

type Endorsement struct {
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

type Entry struct {
	Seq            int             `json:"seq"`
	CorrelationID  string          `json:"correlation_id,omitempty"`
	TS             string          `json:"ts,omitempty"`
	Tool           string          `json:"tool"`
	AvailableTools []string        `json:"available_tools"`
	Effects        []string        `json:"effects,omitempty"`
	Capabilities   []string        `json:"required_capabilities,omitempty"`
	Decision       Decision        `json:"decision"`
	DeniedCap      string          `json:"denied_capability,omitempty"`
	Approval       ApprovalOutcome `json:"approval,omitempty"`
	ArgLabels      []string        `json:"arg_labels,omitempty"`
	DeniedFlow     string          `json:"denied_flow,omitempty"`
	Endorsement    *Endorsement    `json:"endorsement,omitempty"`
	Budget         string          `json:"budget,omitempty"`
	Replayed       bool            `json:"replayed,omitempty"`
	Context        Context         `json:"context"`
	PrevHash       string          `json:"prev_hash"`
	Hash           string          `json:"hash"`
}

type Trail struct {
	mu            sync.Mutex
	entries       []Entry
	correlationID string
	sink          io.Writer
}

func New(correlationID string) *Trail {
	return &Trail{correlationID: correlationID}
}

func (t *Trail) WithSink(w io.Writer) *Trail {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sink = w
	return t
}

func (t *Trail) Append(e Entry) Entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	e.Seq = len(t.entries)
	if e.CorrelationID == "" {
		e.CorrelationID = t.correlationID
	}
	if e.TS == "" {
		e.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if len(t.entries) > 0 {
		e.PrevHash = t.entries[len(t.entries)-1].Hash
	}
	e.Hash = hashEntry(e)
	t.entries = append(t.entries, e)
	return e
}

func (t *Trail) AppendAndFlush(e Entry) Entry {
	finalized := t.Append(e)

	t.mu.Lock()
	sink := t.sink
	t.mu.Unlock()
	if sink == nil {
		return finalized
	}
	line, err := json.Marshal(finalized)
	if err != nil {
		return finalized
	}
	_, _ = sink.Write(append(line, '\n'))
	if s, ok := sink.(interface{ Sync() error }); ok {
		_ = s.Sync()
	}
	return finalized
}

func hashEntry(e Entry) string {
	e.Hash = ""
	body, _ := json.Marshal(e)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func (t *Trail) Entries() []Entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Entry, len(t.entries))
	copy(out, t.entries)
	return out
}

func (t *Trail) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

func (t *Trail) Verify() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := ""
	for i, e := range t.entries {
		if e.Seq != i || e.PrevHash != prev {
			return false
		}
		if e.Hash != hashEntry(e) {
			return false
		}
		prev = e.Hash
	}
	return true
}

func Resume(correlationID string, prior []Entry) (*Trail, bool) {
	t := &Trail{correlationID: correlationID}
	if len(prior) == 0 {
		return t, true
	}
	t.entries = append(t.entries, prior...)
	return t, VerifyEntries(prior) == -1
}
