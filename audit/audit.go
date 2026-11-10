// Package audit implements the runtime decision trail: an append-only,
// hash-chained, tamper-evident record of every governed action (governance
// Item 4).
//
// Each entry records WHAT happened and under WHAT AUTHORITY — the tool
// chosen, the tools available at that point, the effect performed, the
// permission capability used or denied, and the human-approval outcome. It
// deliberately records NOTHING about why the underlying model chose the
// action: there is no field for prompt, reasoning, or model internals.
// Model interpretability is out of scope by construction.
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// Decision is the gate outcome for a governed action.
type Decision string

const (
	Allowed Decision = "allowed"
	Denied  Decision = "denied"
)

// ApprovalOutcome is the result of a human-in-the-loop approval gate, when
// one applied to the action.
type ApprovalOutcome string

const (
	ApprovalApproved ApprovalOutcome = "approved"
	ApprovalDenied   ApprovalOutcome = "denied"
	ApprovalTimedOut ApprovalOutcome = "timed_out"
)

// Context is the factual scope an action ran in — under what authority and
// state, NOT why. There is intentionally no prompt/reasoning/logits field.
type Context struct {
	Agent       string   `json:"agent,omitempty"`
	GrantedCaps []string `json:"granted_capabilities,omitempty"`
}

type Endorsement struct {
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

// Entry is one governed action in the trail.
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

// Trail is an append-only, hash-chained sequence of entries. Safe for
// concurrent use — agents run on separate goroutines and share one trail.
// With an optional sink installed (WithSink), every AppendAndFlush also
// writes the finalized entry as one JSONL line and fsyncs, so a crashed or
// killed process leaves a verifiable trail up to its last recorded action.
type Trail struct {
	mu            sync.Mutex
	entries       []Entry
	correlationID string
	sink          io.Writer
}

// New returns an empty trail stamped with a correlation id carried onto
// every entry that does not set its own (e.g. an HTTP request id, or a
// per-run id for CLI/MCP invocations that have no request context).
func New(correlationID string) *Trail {
	return &Trail{correlationID: correlationID}
}

// WithSink installs a streaming JSONL sink (e.g. the YORU_AUDIT_FILE handle)
// and returns the trail for chaining. Each AppendAndFlush writes one line to
// it; write errors are discarded — durability failures must never break a
// governed action mid-flight (the in-memory trail remains authoritative).
func (t *Trail) WithSink(w io.Writer) *Trail {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sink = w
	return t
}

// Append finalizes an entry (assigning seq, correlation id, timestamp, prev
// hash, and this entry's hash) and appends it. Returns the finalized entry.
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

// AppendAndFlush is Append plus, when a sink is installed, a JSONL line
// write + Sync (when the sink supports it) before returning. The entry is
// recorded in memory regardless.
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

// hashEntry computes the SHA-256 over the entry's canonical bytes (with the
// Hash field itself excluded). Seq and PrevHash are part of the body, so the
// hash commits to the entry's position and its predecessor — a chain.
func hashEntry(e Entry) string {
	e.Hash = ""
	body, _ := json.Marshal(e)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Entries returns a copy of the trail.
func (t *Trail) Entries() []Entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Entry, len(t.entries))
	copy(out, t.entries)
	return out
}

// Len returns the number of entries.
func (t *Trail) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

// Verify recomputes the hash chain and reports whether it is intact: every
// entry's seq, prev-hash link, and hash must match. Any post-hoc edit,
// reorder, or drop breaks it.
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

// Resume returns a trail seeded with a previously persisted chain, so a new
// process continues the same chain instead of starting a fresh one at seq 0.
// The prior entries are adopted verbatim — their hashes are not recomputed —
// because a resumed chain must stay byte-identical to what was already
// written and verified; the next Append links to the last adopted hash.
//
// It reports whether the adopted chain verifies. A caller that resumes an
// already-broken chain would otherwise extend it and make the break look
// like it happened later than it did, so the bool is deliberately not an
// error to swallow: callers decide whether to refuse or to fork a new trail.
func Resume(correlationID string, prior []Entry) (*Trail, bool) {
	t := &Trail{correlationID: correlationID}
	if len(prior) == 0 {
		return t, true
	}
	t.entries = append(t.entries, prior...)
	return t, VerifyEntries(prior) == -1
}
