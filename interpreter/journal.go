package interpreter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/journal"
)

type journalState struct {
	mu        sync.Mutex
	j         *journal.Journal
	replay    map[string]journal.Entry
	remaining int
	counters  map[string]int
}

func (interp *Interpreter) SetJournal(j *journal.Journal, replay []journal.Entry) {
	interp.journal = &journalState{
		j:         j,
		replay:    journal.Index(replay),
		remaining: len(replay),
		counters:  map[string]int{},
	}
}

func (interp *Interpreter) instancePath() string {
	if interp.journalPath == "" {
		return "main"
	}
	return interp.journalPath
}

func (s *journalState) spawnPath(parent, kind, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := parent + "/" + kind + ":" + name
	s.counters["spawn "+base]++
	return base + "#" + strconv.Itoa(s.counters["spawn "+base])
}

func (s *journalState) nextKey(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counters[path]++
	return path + "#" + strconv.Itoa(s.counters[path])
}

func (s *journalState) lookup(key string) (journal.Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.replay[key]
	if ok {
		delete(s.replay, key)
		s.remaining--
	}
	return e, ok
}

func (s *journalState) replaying() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remaining > 0
}

func (s *journalState) record(e journal.Entry) {
	s.j.Append(e)
}

func describeEntry(e journal.Entry) string {
	switch e.Kind {
	case "llm":
		return "an LLM completion"
	case "approval":
		return "an approval decision"
	}
	return e.NS + "." + e.Method
}

func hashArgs(args []Value) string {
	plain := make([]any, len(args))
	for i, a := range args {
		plain[i] = yoruValueToGo(a)
	}
	raw, _ := json.Marshal(plain)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func holdsCallback(args []Value) bool {
	for _, a := range args {
		switch a.(type) {
		case *FunctionVal, *BuiltinVal:
			return true
		}
	}
	return false
}

func holdsSecret(v Value) bool {
	switch x := v.(type) {
	case *TokenVal, *SecretVal:
		return true
	case *ListVal:
		for _, e := range x.Elements {
			if holdsSecret(e) {
				return true
			}
		}
	case *ObjectVal:
		for _, f := range x.Fields {
			if holdsSecret(f) {
				return true
			}
		}
	case *EnumVal:
		for _, f := range x.Fields {
			if holdsSecret(f) {
				return true
			}
		}
	case *MapVal:
		for _, e := range x.Entries {
			if holdsSecret(e) {
				return true
			}
		}
	}
	return false
}

func (interp *Interpreter) journaledEffect(ns, method string, args []Value, live func() (Value, error)) (Value, error) {
	js := interp.journal
	if js == nil || holdsCallback(args) {
		return live()
	}
	key := js.nextKey(interp.instancePath())
	sha := hashArgs(args)
	if e, ok := js.lookup(key); ok {
		want := ns + "." + method
		if e.Kind != "effect" && e.Kind != "live" || e.NS+"."+e.Method != want {
			panic(fmt.Sprintf("runtime error: replay_divergence at %s: journal has %s, program asked for %s", key, describeEntry(e), want))
		}
		if e.ArgsSHA != sha {
			panic(fmt.Sprintf("runtime error: replay_divergence at %s: arguments of %s differ from the journal", key, want))
		}
		if e.Kind == "live" {
			return live()
		}
		v, err := RestoreValue(e.Result)
		if err != nil {
			panic(fmt.Sprintf("runtime error: replay at %s: %s", key, err))
		}
		return v, nil
	}
	res, err := live()
	if err != nil {
		return res, err
	}
	if holdsSecret(res) {
		panic("runtime error: journal: cannot record a Token or Secret result")
	}
	entry := journal.Entry{Key: key, Kind: "effect", NS: ns, Method: method, ArgsSHA: sha}
	if snap, serr := SnapshotValue(res); serr == nil {
		entry.Result = snap
	} else {
		entry.Kind = "live"
		entry.Result = json.RawMessage("null")
	}
	js.record(entry)
	return res, nil
}

type journalingClient struct {
	inner agent.LLMClient
	js    *journalState
	path  string
}

func (c *journalingClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	key := c.js.nextKey(c.path)
	if e, ok := c.js.lookup(key); ok {
		if e.Kind != "llm" {
			panic(fmt.Sprintf("runtime error: replay_divergence at %s: journal has %s, program asked for an LLM completion", key, describeEntry(e)))
		}
		var resp agent.CompletionResponse
		if err := json.Unmarshal(e.Result, &resp); err != nil {
			panic(fmt.Sprintf("runtime error: replay at %s: %s", key, err))
		}
		return resp, nil
	}
	resp, err := c.inner.Complete(req)
	if err != nil {
		return resp, err
	}
	raw, _ := json.Marshal(resp)
	c.js.record(journal.Entry{Key: key, Kind: "llm", Result: raw})
	return resp, nil
}

func (interp *Interpreter) journaledApproval(path string, ask func() (agent.ApprovalDecision, bool)) (agent.ApprovalDecision, bool, bool) {
	js := interp.journal
	if js == nil {
		d, human := ask()
		return d, human, false
	}
	key := js.nextKey(path)
	if e, ok := js.lookup(key); ok {
		if e.Kind != "approval" {
			panic(fmt.Sprintf("runtime error: replay_divergence at %s: journal has %s, program asked for an approval decision", key, describeEntry(e)))
		}
		var rec struct {
			Allow  bool   `json:"allow"`
			Reason string `json:"reason"`
			Human  bool   `json:"human"`
		}
		if err := json.Unmarshal(e.Result, &rec); err != nil {
			panic(fmt.Sprintf("runtime error: replay at %s: %s", key, err))
		}
		return agent.ApprovalDecision{Allow: rec.Allow, Reason: rec.Reason}, rec.Human, true
	}
	d, human := ask()
	raw, _ := json.Marshal(map[string]any{"allow": d.Allow, "reason": d.Reason, "human": human})
	js.record(journal.Entry{Key: key, Kind: "approval", Result: raw})
	return d, human, false
}

func (interp *Interpreter) appendTrail(e audit.Entry) {
	if interp.auditTrail == nil {
		return
	}
	if interp.journal != nil && interp.journal.replaying() {
		e.Replayed = true
	}
	interp.auditTrail.AppendAndFlush(e)
}

func (interp *Interpreter) actorInterp(name string) *Interpreter {
	child := interp.inheritingChild(interp.env)
	if interp.journal != nil {
		child.journalPath = interp.journal.spawnPath(interp.instancePath(), "actor", name)
	}
	return child
}

func (interp *Interpreter) JournalFromEnv() (func(), error) {
	record, replay := os.Getenv("YORU_JOURNAL"), os.Getenv("YORU_REPLAY")
	switch {
	case record != "" && replay != "":
		return func() {}, errors.New("set YORU_JOURNAL or YORU_REPLAY, not both")
	case record != "":
		f, err := os.Create(record)
		if err != nil {
			return func() {}, fmt.Errorf("YORU_JOURNAL: %w", err)
		}
		interp.SetJournal(journal.New().WithSink(f), nil)
		return func() { _ = f.Sync(); _ = f.Close() }, nil
	case replay != "":
		prior, err := journal.Load(replay)
		if err != nil {
			return func() {}, fmt.Errorf("YORU_REPLAY: %w", err)
		}
		if broken := journal.Verify(prior); broken != -1 {
			return func() {}, fmt.Errorf("YORU_REPLAY: journal is broken at entry %d", broken)
		}
		f, err := os.OpenFile(replay, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return func() {}, fmt.Errorf("YORU_REPLAY: %w", err)
		}
		interp.SetJournal(journal.Resume(prior).WithSink(f), prior)
		return func() { _ = f.Sync(); _ = f.Close() }, nil
	}
	return func() {}, nil
}
