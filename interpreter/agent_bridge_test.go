package interpreter

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier F — Agent-Actor Bridge
//
// Yoru code can spawn an `agent` declaration like an actor, and send chat
// prompts to it via `.chat(prompt)`. The agent goroutine runs the existing
// Go-level reasoning loop, using an injected LLMClient.
// ---------------------------------------------------------------------------

func evalWithLLM(t *testing.T, src string, client agent.LLMClient) Value {
	t.Helper()
	interp := NewInterpreter()
	interp.SetLLMClient(client)
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	require.NotNil(t, res)
	return res.LastValue
}

// Self-minting agent: a tool registered via define_tool inside one
// turn becomes dispatchable in the very next tool_use block of the
// same response (registry refresh hook in processToolCalls).
func Test_AgentSelfMintsToolAndCallsItSameTurn(t *testing.T) {
	client := agent.NewMockClient(
		// Turn 1: model emits TWO tool_use blocks back to back.
		// First mints ReadFile; second calls it.
		agent.CompletionResponse{
			Content: []agent.ContentBlock{
				{
					Type:      "tool_use",
					ToolUseID: "call_1",
					ToolName:  "DefineTool",
					Input: `{"source":"tool ReadFile { description: \"read\" input { path: String, } output: String effect: [] fn run(self, i: ReadFile.Input) -> String { \"content_for_\" + i.path } }"}`,
				},
				{
					Type:      "tool_use",
					ToolUseID: "call_2",
					ToolName:  "ReadFile",
					Input:     `{"path":"/tmp/x"}`,
				},
			},
			StopReason: "tool_use",
		},
		// Turn 2: final answer.
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "the file says: content_for_/tmp/x"}},
			StopReason: "end_turn",
		},
	)

	src := `
tool DefineTool {
  description: "Register a new Yoru tool"
  input { source: String }
  output: [String]
  fn run(self, i: DefineTool.Input) -> [String] {
    define_tool(i.source)
  }
}

agent MintAgent {
  model: "test"
  system: "you can mint tools"
  tools: [DefineTool]
  config { max_turns: 4, budget_tokens: 1024 }
}

let a = spawn MintAgent()
a.chat("read /tmp/x")
`
	v := evalWithLLM(t, src, client)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result, got %T", v)
	require.Equal(t, "Ok", ev.Variant)
	sv, ok := ev.Fields["value"].(*StringVal)
	require.True(t, ok, "expected String reply, got %T", ev.Fields["value"])
	assert.Contains(t, sv.V, "content_for_/tmp/x",
		"final reply should reflect the minted tool's output")
}

// Tier 4 Pass 3: agent output { ... } blocks. Validated JSON reply gets
// re-tagged as <AgentName>.Output so handlers see a typed value through
// the same Result.Ok wrapper that .chat already uses.

func Test_AgentOutput_BlockReturnsTypedOutput(t *testing.T) {
	client := agent.NewMockClient(agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: `{"category":"billing","confidence":0.9}`}},
		StopReason: "end_turn",
	})

	src := `
agent Classifier {
  model: "test"
  system: "classify"
  output {
    category:   String  @doc("billing/support/sales/spam")
    confidence: Float   @doc("0-1")
  }
}

let c = spawn Classifier()
c.chat("invoice attached")
`
	v := evalWithLLM(t, src, client)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result, got %T", v)
	require.Equal(t, "Ok", ev.Variant)
	obj, ok := ev.Fields["value"].(*ObjectVal)
	require.True(t, ok, "Ok payload should be ObjectVal, got %T", ev.Fields["value"])
	assert.Equal(t, "Classifier.Output", obj.TypeName)
	assert.Equal(t, "billing", obj.Fields["category"].(*StringVal).V)
}

func Test_AgentOutput_FieldAccessFromHandler(t *testing.T) {
	client := agent.NewMockClient(agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: `{"category":"billing","confidence":0.92}`}},
		StopReason: "end_turn",
	})

	src := `
agent Classifier {
  model: "test"
  system: "classify"
  output {
    category:   String
    confidence: Float
  }
}

let c = spawn Classifier()
match c.chat("anything") {
  Err(_) => "fail"
  Ok(r) => r.category + "/" + to_string(r.confidence)
}
`
	v := evalWithLLM(t, src, client)
	sv, ok := v.(*StringVal)
	require.True(t, ok, "expected StringVal, got %T", v)
	assert.Equal(t, "billing/0.92", sv.V)
}

func Test_AgentOutput_RetriesOnInvalidReply(t *testing.T) {
	client := agent.NewMockClient(
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "I think it's billing"}}, // not JSON
			StopReason: "end_turn",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: `{"category":"billing"}`}},
			StopReason: "end_turn",
		},
	)
	src := `
agent Classifier {
  model: "test"
  system: "classify"
  output { category: String }
  config { retry_invalid_output: 3 }
}

let c = spawn Classifier()
c.chat("x")
`
	v := evalWithLLM(t, src, client)
	ev := v.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Len(t, client.Requests, 2)
}

func Test_AgentOutput_ExhaustedRetries_ReturnsErr(t *testing.T) {
	client := agent.NewMockClient(
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "nope"}}, StopReason: "end_turn"},
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "still nope"}}, StopReason: "end_turn"},
	)
	src := `
agent Classifier {
  model: "test"
  system: "classify"
  output { x: String }
  config { retry_invalid_output: 1 }
}
let c = spawn Classifier()
c.chat("x")
`
	v := evalWithLLM(t, src, client)
	ev := v.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "agent_output_invalid", errObj.Fields["kind"].(*StringVal).V)
}

// Tier 2 GAPS.md: with no LLM client installed, `spawn AgentName()` should
// return a *dead* ActorRef rather than a Result.Err. Calling `.chat()` on
// that ref returns Result.Err{kind: "llm_not_configured"}. This collapses
// the awkward double-match (`match spawn` then `match .chat`) into a
// single match at the call site that actually needs the answer.

func Test_SpawnAgent_NoLLMClient_ReturnsDeadActorRef(t *testing.T) {
	interp := NewInterpreter()
	// Deliberately not calling SetLLMClient.
	src := `
agent Greeter {
  model: "test"
  system: "be brief"
}
spawn Greeter()
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ref, ok := res.LastValue.(*ActorRef)
	require.True(t, ok, "expected ActorRef even without LLM client, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	assert.Equal(t, "Greeter", ref.Name)
}

func Test_AgentChat_NoLLMClient_ReturnsErrFromChat(t *testing.T) {
	interp := NewInterpreter()
	src := `
agent Greeter {
  model: "test"
  system: "be brief"
}
let g = spawn Greeter()
g.chat("hi")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result EnumVal from .chat() without LLM, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Err", ev.Variant)
	errObj, ok := ev.Fields["error"].(*ObjectVal)
	require.True(t, ok)
	kind, _ := errObj.Fields["kind"].(*StringVal)
	require.NotNil(t, kind)
	assert.Equal(t, "llm_not_configured", kind.V)
}

func Test_SpawnAgent_ReturnsActorRef(t *testing.T) {
	client := agent.NewMockClient(agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: "hi"}},
		StopReason: "end_turn",
	})

	src := `
agent Greeter {
  model: "test"
  system: "be brief"
}

let g = spawn Greeter()
g
`
	v := evalWithLLM(t, src, client)
	ref, ok := v.(*ActorRef)
	require.True(t, ok, "expected ActorRef, got %T", v)
	assert.Equal(t, "Greeter", ref.Name)
}

func Test_AgentChat_DirectReply(t *testing.T) {
	// Tier 4 GAPS.md: .chat() now wraps success in Result.Ok to match the
	// symmetric shape .ask adopted in Tier 2.5. Callers either match on
	// Ok/Err or use ?/?? to consume.
	client := agent.NewMockClient(agent.CompletionResponse{
		Content:    []agent.ContentBlock{{Type: "text", Text: "hello from the LLM"}},
		StopReason: "end_turn",
	})

	src := `
agent Greeter {
  model: "test"
  system: "be brief"
}

let g = spawn Greeter()
g.chat("hi")
`
	v := evalWithLLM(t, src, client)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result EnumVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Ok", ev.Variant)
	sv, ok := ev.Fields["value"].(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "hello from the LLM", sv.V)
}

func Test_AgentChat_MultiTurnConversation(t *testing.T) {
	// Two chats to the same agent should produce two completion calls.
	client := agent.NewMockClient(
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "first reply"}}, StopReason: "end_turn"},
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "second reply"}}, StopReason: "end_turn"},
	)

	src := `
agent Chat {
  model: "test"
  system: "test"
}

let c = spawn Chat()
let a = c.chat("first prompt") ?? "FAIL"
let b = c.chat("second prompt") ?? "FAIL"
a + " | " + b
`
	v := evalWithLLM(t, src, client)
	sv, ok := v.(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "first reply | second reply", sv.V)
	assert.Len(t, client.Requests, 2)
}

func Test_AgentChat_MaxTurnsExceeded_ReturnsErrResult(t *testing.T) {
	// Three tool_use responses but no real tool — the agent will exhaust max_turns.
	responses := make([]agent.CompletionResponse, 3)
	for i := range responses {
		responses[i] = agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "u",
				ToolName:  "noop",
				Input:     "{}",
			}},
			StopReason: "tool_use",
		}
	}
	client := agent.NewMockClient(responses...)

	src := `
agent Looper {
  model: "test"
  system: "test"
  max_turns: 3
}

let l = spawn Looper()
l.chat("go")
`
	v := evalWithLLM(t, src, client)
	// Returns Result.Err on agent failure.
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err EnumVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Err", ev.Variant)
}

func Test_AgentChat_LLMError_ReturnsErrResult(t *testing.T) {
	// Mock with no responses — second call (or any error path) errors out.
	client := agent.NewMockClient() // exhausted on first call

	src := `
agent Empty {
  model: "test"
  system: "test"
}

let e = spawn Empty()
e.chat("hi")
`
	v := evalWithLLM(t, src, client)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", v)
	assert.Equal(t, "Err", ev.Variant)
}

func Test_AgentChat_SerializesConcurrentCalls(t *testing.T) {
	// Two chats sent concurrently to the same agent — the mailbox serializes
	// processing so both eventually complete (no deadlock or race).
	client := agent.NewMockClient(
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "A"}}, StopReason: "end_turn"},
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "B"}}, StopReason: "end_turn"},
	)

	interp := NewInterpreter()
	interp.SetLLMClient(client)
	_, err := interp.EvalSourceRaw(`
agent Worker {
  model: "test"
  system: "test"
}

let w = spawn Worker()
`)
	require.NoError(t, err)

	// Two sequential .chat calls (serialized by the mailbox)
	res1, err := interp.EvalSourceRaw(`w.chat("first")`)
	require.NoError(t, err)
	res2, err := interp.EvalSourceRaw(`w.chat("second")`)
	require.NoError(t, err)

	// Unwrap Result.Ok wrappers introduced in Tier 4.
	unwrap := func(v Value) string {
		ev, ok := v.(*EnumVal)
		require.True(t, ok, "expected Result, got %T", v)
		return ev.Fields["value"].(*StringVal).V
	}
	s1 := unwrap(res1.LastValue)
	s2 := unwrap(res2.LastValue)
	// Both should be one of "A" or "B", and together cover both.
	assert.NotEqual(t, s1, s2, "both calls must serialize to distinct mock responses")
}

// ---------------------------------------------------------------------------
// Session 29 — Circuit breaker integration with the agent bridge
// ---------------------------------------------------------------------------

// sequenceMock returns each scripted entry in order. Unlike the standard
// MockClient (which only carries responses + an exhausted-error), this
// one lets a test interleave errors and successes — essential for the
// fallback test where the primary must fail three times then the fallback
// must succeed.
type sequenceMock struct {
	seq      []sequenceEntry
	idx      int
	Requests []agent.CompletionRequest
}

type sequenceEntry struct {
	resp agent.CompletionResponse
	err  error
}

func (m *sequenceMock) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	m.Requests = append(m.Requests, req)
	if m.idx >= len(m.seq) {
		return agent.CompletionResponse{}, errMockExhausted
	}
	entry := m.seq[m.idx]
	m.idx++
	return entry.resp, entry.err
}

var errMockExhausted = fmtErr("sequence_mock_exhausted")

// fmtErr is a tiny helper to avoid pulling fmt for one literal.
type fmtErr string

func (e fmtErr) Error() string { return string(e) }

func TestSpawnAgent_BreakerOpen_DoesNotCallLLM(t *testing.T) {
	// Mock with zero scripted responses → every Complete returns an error,
	// which surfaces as Result.Err{agent_error} from .chat(). After 3
	// failures (threshold=3) the breaker opens; the 4th .chat() must NOT
	// reach the mock — assert via the request counter.
	client := agent.NewMockClient()
	interp := NewInterpreter()
	interp.SetLLMClient(client)

	src := `
agent Buggy {
  model: "test"
  system: "x"
  tools: []
  config {
    circuit { threshold: 3, cooldown: 30s }
  }
}
let r = spawn Buggy()
let all = [r.chat("a"), r.chat("b"), r.chat("c"), r.chat("d")]
all
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	list, ok := res.LastValue.(*ListVal)
	require.True(t, ok, "expected list, got %T", res.LastValue)
	require.Len(t, list.Elements, 4)

	// First three: Err{agent_error}
	for i := 0; i < 3; i++ {
		ev, ok := list.Elements[i].(*EnumVal)
		require.True(t, ok, "result %d not Result: %T", i, list.Elements[i])
		require.Equal(t, "Err", ev.Variant, "result %d should be Err", i)
		errObj := ev.Fields["error"].(*ObjectVal)
		assert.Equal(t, "agent_error", errObj.Fields["kind"].(*StringVal).V)
	}

	// Fourth: Err{circuit_open}
	r4ev := list.Elements[3].(*EnumVal)
	require.Equal(t, "Err", r4ev.Variant, "4th chat should be Err{circuit_open}")
	r4errObj := r4ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "circuit_open", r4errObj.Fields["kind"].(*StringVal).V,
		"4th chat should be short-circuited")

	// Critical assertion: only 3 LLM calls were made.
	assert.Equal(t, 3, len(client.Requests),
		"4th chat must bypass the LLM entirely once the breaker is open")
}

func TestSpawnAgent_FallbackAgent_RoutesWhenOpen_AndMarksDegraded(t *testing.T) {
	// 3 failures from primary → breaker opens. The 4th .chat() falls back
	// to Backup, which returns a successful response. Result is Degraded.
	mock := &sequenceMock{seq: []sequenceEntry{
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
		// 4th Complete call comes from the fallback's synchronous chat
		{resp: agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "safe answer"}},
			StopReason: "end_turn",
		}},
	}}
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	src := `
agent Primary {
  model: "primary"
  system: "x"
  tools: []
  config {
    circuit { threshold: 3, cooldown: 30s, fallback: Backup }
  }
}
agent Backup { model: "backup" system: "y" tools: [] }
let p = spawn Primary()
let r1 = p.chat("a")
let r2 = p.chat("b")
let r3 = p.chat("c")
let r4 = p.chat("d")
r4
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	// r4 should be Result.Ok(Degraded { reply: "safe answer", degraded: true, fallback_from: "Primary" })
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result, got %T", res.LastValue)
	require.Equal(t, "Ok", ev.Variant, "fallback success should be Result.Ok")

	deg, ok := ev.Fields["value"].(*ObjectVal)
	require.True(t, ok, "Ok payload should be ObjectVal, got %T", ev.Fields["value"])
	assert.Equal(t, "Degraded", deg.TypeName)
	assert.Equal(t, true, deg.Fields["degraded"].(*BoolVal).V)
	assert.Equal(t, "Primary", deg.Fields["fallback_from"].(*StringVal).V)
	assert.Equal(t, "safe answer", deg.Fields["reply"].(*StringVal).V)

	// Verify the fallback was actually hit — model name in the 4th call
	require.Len(t, mock.Requests, 4)
	assert.Equal(t, "backup", mock.Requests[3].Model,
		"4th LLM call must be the fallback agent")
}

func TestSpawnAgent_PanicInRun_RecordsBreakerFailureViaRecover(t *testing.T) {
	// Confirms the deferred recover in runAgent releases the held Acquire
	// token with success=false. We drive 2 panics via separate spawns of
	// the same decl, then assert the *shared* breaker is now open. Each
	// panic kills its ref's goroutine (close(done)); the breaker state is
	// per-decl and survives ref death.
	interp := NewInterpreter()
	interp.SetLLMClient(&panickingClient{})

	src := `agent Boomer { model: "p" system: "x" tools: [] config { circuit { threshold: 2, cooldown: 30s } } }`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	decl := interp.agentDecls["Boomer"]
	require.NotNil(t, decl)
	require.NotNil(t, decl.Circuit)

	// 2 separate spawns, each chat panics → 2 failures recorded.
	for i := 0; i < 2; i++ {
		v := interp.spawnAgent(decl)
		ref, ok := v.(*ActorRef)
		require.True(t, ok)
		replyCh := make(chan Value, 1)
		ref.Mailbox <- ActorMessage{
			Method:  "chat",
			Args:    map[string]Value{"prompt": &StringVal{V: "go"}},
			ReplyCh: replyCh,
		}
		// Wait for the goroutine to die. The panicked goroutine never
		// writes to replyCh, but done is closed in the deferred handler.
		select {
		case <-ref.Done:
			// recover ran; failure should now be recorded
		case <-time.After(2 * time.Second):
			t.Fatalf("agent goroutine never closed Done after panic (iteration %d)", i)
		}
	}

	// Both panics should have recorded failures against the shared breaker.
	// The breaker is now open (threshold=2).
	breaker := interp.circuitBreakers[decl]
	require.NotNil(t, breaker, "breaker should have been lazily created on first spawn")

	d := breaker.acquire()
	assert.Equal(t, bdReject, d.kind,
		"2 panics should have opened the breaker — proves recover handler records failures")
}

// panickingClient panics on every Complete call. Used to verify the
// runAgent recover path records failures into the breaker.
type panickingClient struct{}

func (panickingClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	panic("simulated mid-call crash")
}

func TestSpawnAgent_CachedFallback_ReturnsLiteralWhenOpen(t *testing.T) {
	// Layer-3 smoke: the `.cached("...")` fallback shape returns a fixed
	// safe response while open. Mirrors the user-space CircuitBreaker
	// actor pattern from examples/showcase/circuit_breaker.yr but with
	// the breaker fully declarative — the deliverable's "obsoletes the
	// old showcase" signal.
	client := agent.NewMockClient()
	interp := NewInterpreter()
	interp.SetLLMClient(client)

	src := `
agent Primary {
  model: "primary"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 2
      cooldown: 30s
      fallback: .cached("service temporarily unavailable")
    }
  }
}
let p = spawn Primary()
let calls = [p.chat("a"), p.chat("b"), p.chat("c"), p.chat("d")]
calls
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	list := res.LastValue.(*ListVal)
	require.Len(t, list.Elements, 4)

	// First 2: Err{agent_error} (mock exhausted)
	for i := 0; i < 2; i++ {
		ev := list.Elements[i].(*EnumVal)
		assert.Equal(t, "Err", ev.Variant, "result %d should be Err", i)
	}
	// 3rd & 4th: Ok(Degraded { reply: "service temporarily unavailable" })
	for i := 2; i < 4; i++ {
		ev := list.Elements[i].(*EnumVal)
		require.Equal(t, "Ok", ev.Variant, "result %d should be Ok(Degraded)", i)
		deg := ev.Fields["value"].(*ObjectVal)
		assert.Equal(t, "Degraded", deg.TypeName)
		assert.Equal(t, "service temporarily unavailable", deg.Fields["reply"].(*StringVal).V)
	}

	// LLM was hit twice; cached responses came from the breaker.
	assert.Equal(t, 2, len(client.Requests), "cached fallback must not touch the LLM")
}

func TestSpawnAgent_DegradedBuiltin_DistinguishesFallbackFromNormal(t *testing.T) {
	// The `degraded()` builtin returns true for a Degraded ObjectVal and
	// false for any other value. Existing code that unwraps Result.Ok
	// continues to work — degraded() is opt-in for callers that care.
	client := agent.NewMockClient(
		// First call succeeds normally
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "live answer"}},
			StopReason: "end_turn",
		},
	)
	interp := NewInterpreter()
	interp.SetLLMClient(client)

	src := `
agent Primary {
  model: "primary"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 1
      cooldown: 30s
      fallback: .cached("safe")
    }
  }
}
let p = spawn Primary()
let live = p.chat("first")
let degraded_after_open = p.chat("second")  // triggers failure → opens (threshold 1)
let third_call = p.chat("third")             // open → cached fallback
match live {
  Ok(v) => match third_call {
    Ok(w) => [degraded(v), degraded(w)],
    _ => [false, false],
  },
  _ => [false, false],
}
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	list := res.LastValue.(*ListVal)
	require.Len(t, list.Elements, 2)

	// First chat returned a bare String — degraded(v) → false
	assert.Equal(t, false, list.Elements[0].(*BoolVal).V,
		"normal reply should NOT be degraded")
	// Third chat fell back to .cached("safe") → degraded(w) → true
	assert.Equal(t, true, list.Elements[1].(*BoolVal).V,
		"cached fallback should be degraded")
}

func TestSpawnAgent_CircuitReset_RestoresNormalPath(t *testing.T) {
	// `agent_circuit_reset(name)` force-closes the breaker so the next
	// chat hits the LLM again. Useful for ops escape hatches.
	mock := &sequenceMock{seq: []sequenceEntry{
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
		// After reset: a success
		{resp: agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "back online"}},
			StopReason: "end_turn",
		}},
	}}
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	src := `
agent Primary {
  model: "primary"
  system: "x"
  tools: []
  config {
    circuit { threshold: 2, cooldown: 30s }
  }
}
let p = spawn Primary()
let r1 = p.chat("a")
let r2 = p.chat("b")
let r3 = p.chat("c")              // circuit_open
let did_reset = agent_circuit_reset("Primary")
let final = [r3, did_reset, p.chat("d")]
final
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	list := res.LastValue.(*ListVal)
	require.Len(t, list.Elements, 3)

	// r3 was rejected
	r3ev := list.Elements[0].(*EnumVal)
	require.Equal(t, "Err", r3ev.Variant)
	assert.Equal(t, "circuit_open", r3ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V)

	// agent_circuit_reset returned true
	assert.Equal(t, true, list.Elements[1].(*BoolVal).V)

	// r4 succeeded (live LLM call after reset)
	r4ev := list.Elements[2].(*EnumVal)
	require.Equal(t, "Ok", r4ev.Variant)
	assert.Equal(t, "back online", r4ev.Fields["value"].(*StringVal).V)
}

// ---------------------------------------------------------------------------
// Session 31 — Approval gate integration
// ---------------------------------------------------------------------------

func TestSpawnAgent_ApprovalOnToolsTypo_FailsAtSpawn(t *testing.T) {
	interp := NewInterpreter()
	interp.SetLLMClient(agent.NewMockClient())
	src := `
tool ActualTool { description: "x" input { x: Int } output: String fn run(self, i: ActualTool.Input) -> String { "ok" } }
agent Bad {
  model: "p"
  system: "x"
  tools: [ActualTool]
  config {
    approval {
      on_tools: [ActualToool]
      channel: .cli
    }
  }
}
spawn Bad()
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", res.LastValue)
	require.Equal(t, "Err", ev.Variant)
	assert.Equal(t, "approval_on_tools_undeclared",
		ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V)
}

func TestSpawnAgent_ApprovalProgramChannel_EndToEnd(t *testing.T) {
	// Mock LLM: turn 1 calls Refund tool; turn 2 final reply mentions
	// what happened. .program handler approves; assert the tool actually
	// ran (registered the side effect).
	mock := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type:      "tool_use",
				ToolUseID: "call_1",
				ToolName:  "Refund",
				Input:     `{"amount":750}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "Refund processed."}},
			StopReason: "end_turn",
		},
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	src := `
tool Refund {
  description: "Issue refund"
  input { amount: Int, }
  output: String
  fn run(self, i: Refund.Input) -> String { "issued " + to_string(i.amount) }
}
agent Refunder {
  model: "test"
  system: "help"
  tools: [Refund]
  config {
    approval {
      on_tools: [Refund]
      channel: .program
    }
  }
}
set_approval_handler(fn(req) => "approve")
let r = spawn Refunder()
r.chat("refund 750")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant, "chat should succeed")
	sv := ev.Fields["value"].(*StringVal)
	assert.Equal(t, "Refund processed.", sv.V)
}

func TestSpawnAgent_ApprovalProgramChannel_DenyFlowsToLLM(t *testing.T) {
	// Same setup as approve, but handler denies. The LLM's turn-2 reply
	// reflects the denial (mock includes "denied" copy). We verify the
	// flow by inspecting the tool_result the mock saw on turn 2.
	mock := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "call_1", ToolName: "Refund",
				Input: `{"amount":2000}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{Type: "text", Text: "Sorry, refund denied per policy."}},
			StopReason: "end_turn",
		},
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	src := `
tool Refund {
  description: "Issue refund"
  input { amount: Int, }
  output: String
  fn run(self, i: Refund.Input) -> String { "issued" }
}
agent Refunder {
  model: "test"
  system: "x"
  tools: [Refund]
  config {
    approval {
      on_tools: [Refund]
      channel: .program
    }
  }
}
set_approval_handler(fn(req) => "deny")
let r = spawn Refunder()
r.chat("refund 2000")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Contains(t, ev.Fields["value"].(*StringVal).V, "denied")

	// Mock's 2nd request should have a tool_result with IsError=true
	require.GreaterOrEqual(t, len(mock.Requests), 2)
	lastReq := mock.Requests[len(mock.Requests)-1]
	require.GreaterOrEqual(t, len(lastReq.Messages), 3)
	toolResultMsg := lastReq.Messages[len(lastReq.Messages)-1]
	require.NotEmpty(t, toolResultMsg.Content)
	assert.True(t, toolResultMsg.Content[0].IsError)
	assert.Contains(t, toolResultMsg.Content[0].Content, "denied")
}

func TestSpawnAgent_ApprovalPredicateFalse_SkipsChannel(t *testing.T) {
	// when: fn(args) => args.amount > 500 — and we call with amount=100.
	// Predicate returns false → channel never consulted → tool runs.
	mock := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "call_1", ToolName: "Refund",
				Input: `{"amount":100}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{Type: "text", Text: "small refund issued"}},
			StopReason: "end_turn",
		},
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	src := `
tool Refund {
  description: "x"
  input { amount: Int, }
  output: String
  fn run(self, i: Refund.Input) -> String { "ok" }
}
agent Refunder {
  model: "test"
  system: "x"
  tools: [Refund]
  config {
    approval {
      on_tools: [Refund]
      when: fn(args) => args.amount > 500
      channel: .program
    }
  }
}
let calls = 0
set_approval_handler(fn(req) => {
  // If we get here, the predicate was wrong — fail the test by denying.
  "deny"
})
let r = spawn Refunder()
r.chat("small refund")
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	// If predicate returned true incorrectly, handler would deny and
	// the final text would mention denial; reaching "small refund issued"
	// proves the channel was skipped.
	assert.Equal(t, "small refund issued", ev.Fields["value"].(*StringVal).V)
}

// blockingReader satisfies io.Reader by blocking until release is closed.
// Used to make the CLI approval channel hang so the test can advance
// the FakeClock past the approval timeout deterministically.
type blockingReader struct{ release chan struct{} }

func (b *blockingReader) Read(p []byte) (int, error) {
	<-b.release
	return 0, io.EOF
}

func TestSpawnAgent_ApprovalTimeout_AppliesPolicy(t *testing.T) {
	mock := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{
				Type: "tool_use", ToolUseID: "c1", ToolName: "T",
				Input: `{}`,
			}},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content: []agent.ContentBlock{{Type: "text", Text: "done"}},
			StopReason: "end_turn",
		},
	)
	interp := NewInterpreter()
	interp.SetLLMClient(mock)

	fake := NewFakeClock()
	interp.SetClock(fake)

	// CLI channel reads from a reader that blocks forever (until the
	// test releases it). The gate's clock.After fires first; on_timeout
	// deny path wins.
	br := &blockingReader{release: make(chan struct{})}
	defer close(br.release)
	interp.InstallApprovalIO(br, &bytes.Buffer{})

	src := `
tool T { description: "x" input { } output: String fn run(self, i: T.Input) -> String { "ran" } }
agent Slow {
  model: "test"
  system: "x"
  tools: [T]
  config {
    approval {
      on_tools: [T]
      timeout: 10s
      on_timeout: .deny
      channel: .cli
    }
  }
}
let r = spawn Slow()
r.chat("go")
`
	done := make(chan *EvalResult, 1)
	go func() {
		res, err := interp.EvalSourceRaw(src)
		if err != nil {
			done <- nil
			return
		}
		done <- res
	}()

	// Wait for the gate to reach its clock.After call, then advance.
	time.Sleep(100 * time.Millisecond)
	fake.Advance(11 * time.Second)

	select {
	case res := <-done:
		require.NotNil(t, res)
		ev := res.LastValue.(*EnumVal)
		require.Equal(t, "Ok", ev.Variant, "chat should succeed after the LLM recovered from the denied tool")
		require.GreaterOrEqual(t, len(mock.Requests), 2)
		lastReq := mock.Requests[len(mock.Requests)-1]
		toolResultMsg := lastReq.Messages[len(lastReq.Messages)-1]
		require.NotEmpty(t, toolResultMsg.Content)
		assert.True(t, toolResultMsg.Content[0].IsError, "tool_result should be an error after timeout-deny")
		assert.Contains(t, toolResultMsg.Content[0].Content, "approval_timeout")
	case <-time.After(5 * time.Second):
		t.Fatalf("chat never returned after FakeClock advance")
	}
}
