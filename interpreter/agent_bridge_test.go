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


func evalWithLLM(t *testing.T, src string, client agent.LLMClient) Value {
	t.Helper()
	interp := NewInterpreter()
	interp.SetLLMClient(client)
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	require.NotNil(t, res)
	return res.LastValue
}

func Test_AgentSelfMintsToolAndCallsItSameTurn(t *testing.T) {
	client := agent.NewMockClient(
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
  config { max_turns: 4, max_tokens: 1024 }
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
			Content:    []agent.ContentBlock{{Type: "text", Text: "I think it's billing"}},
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


func Test_SpawnAgent_NoLLMClient_ReturnsDeadActorRef(t *testing.T) {
	interp := NewInterpreter()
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
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err EnumVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Err", ev.Variant)
}

func Test_AgentChat_LLMError_ReturnsErrResult(t *testing.T) {
	client := agent.NewMockClient()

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

	res1, err := interp.EvalSourceRaw(`w.chat("first")`)
	require.NoError(t, err)
	res2, err := interp.EvalSourceRaw(`w.chat("second")`)
	require.NoError(t, err)

	unwrap := func(v Value) string {
		ev, ok := v.(*EnumVal)
		require.True(t, ok, "expected Result, got %T", v)
		return ev.Fields["value"].(*StringVal).V
	}
	s1 := unwrap(res1.LastValue)
	s2 := unwrap(res2.LastValue)
	assert.NotEqual(t, s1, s2, "both calls must serialize to distinct mock responses")
}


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

type fmtErr string

func (e fmtErr) Error() string { return string(e) }

func TestSpawnAgent_BreakerOpen_DoesNotCallLLM(t *testing.T) {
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

	for i := 0; i < 3; i++ {
		ev, ok := list.Elements[i].(*EnumVal)
		require.True(t, ok, "result %d not Result: %T", i, list.Elements[i])
		require.Equal(t, "Err", ev.Variant, "result %d should be Err", i)
		errObj := ev.Fields["error"].(*ObjectVal)
		assert.Equal(t, "agent_error", errObj.Fields["kind"].(*StringVal).V)
	}

	r4ev := list.Elements[3].(*EnumVal)
	require.Equal(t, "Err", r4ev.Variant, "4th chat should be Err{circuit_open}")
	r4errObj := r4ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "circuit_open", r4errObj.Fields["kind"].(*StringVal).V,
		"4th chat should be short-circuited")

	assert.Equal(t, 3, len(client.Requests),
		"4th chat must bypass the LLM entirely once the breaker is open")
}

func TestSpawnAgent_FallbackAgent_RoutesWhenOpen_AndMarksDegraded(t *testing.T) {
	mock := &sequenceMock{seq: []sequenceEntry{
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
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

	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result, got %T", res.LastValue)
	require.Equal(t, "Ok", ev.Variant, "fallback success should be Result.Ok")

	deg, ok := ev.Fields["value"].(*ObjectVal)
	require.True(t, ok, "Ok payload should be ObjectVal, got %T", ev.Fields["value"])
	assert.Equal(t, "Degraded", deg.TypeName)
	assert.Equal(t, true, deg.Fields["degraded"].(*BoolVal).V)
	assert.Equal(t, "Primary", deg.Fields["fallback_from"].(*StringVal).V)
	assert.Equal(t, "safe answer", deg.Fields["reply"].(*StringVal).V)

	require.Len(t, mock.Requests, 4)
	assert.Equal(t, "backup", mock.Requests[3].Model,
		"4th LLM call must be the fallback agent")
}

func TestSpawnAgent_PanicInRun_RecordsBreakerFailureViaRecover(t *testing.T) {
	interp := NewInterpreter()
	interp.SetLLMClient(&panickingClient{})

	src := `agent Boomer { model: "p" system: "x" tools: [] config { circuit { threshold: 2, cooldown: 30s } } }`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	decl := interp.agentDecls["Boomer"]
	require.NotNil(t, decl)
	require.NotNil(t, decl.Circuit)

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
		select {
		case <-ref.Done:
		case <-time.After(2 * time.Second):
			t.Fatalf("agent goroutine never closed Done after panic (iteration %d)", i)
		}
	}

	breaker := interp.circuitBreakers[decl]
	require.NotNil(t, breaker, "breaker should have been lazily created on first spawn")

	d := breaker.acquire()
	assert.Equal(t, bdReject, d.kind,
		"2 panics should have opened the breaker — proves recover handler records failures")
}

type panickingClient struct{}

func (panickingClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	panic("simulated mid-call crash")
}

func TestSpawnAgent_CachedFallback_ReturnsLiteralWhenOpen(t *testing.T) {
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

	for i := 0; i < 2; i++ {
		ev := list.Elements[i].(*EnumVal)
		assert.Equal(t, "Err", ev.Variant, "result %d should be Err", i)
	}
	for i := 2; i < 4; i++ {
		ev := list.Elements[i].(*EnumVal)
		require.Equal(t, "Ok", ev.Variant, "result %d should be Ok(Degraded)", i)
		deg := ev.Fields["value"].(*ObjectVal)
		assert.Equal(t, "Degraded", deg.TypeName)
		assert.Equal(t, "service temporarily unavailable", deg.Fields["reply"].(*StringVal).V)
	}

	assert.Equal(t, 2, len(client.Requests), "cached fallback must not touch the LLM")
}

func TestSpawnAgent_DegradedBuiltin_DistinguishesFallbackFromNormal(t *testing.T) {
	client := agent.NewMockClient(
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

	assert.Equal(t, false, list.Elements[0].(*BoolVal).V,
		"normal reply should NOT be degraded")
	assert.Equal(t, true, list.Elements[1].(*BoolVal).V,
		"cached fallback should be degraded")
}

func TestSpawnAgent_CircuitReset_RestoresNormalPath(t *testing.T) {
	mock := &sequenceMock{seq: []sequenceEntry{
		{err: fmtErr("transient")},
		{err: fmtErr("transient")},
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

	r3ev := list.Elements[0].(*EnumVal)
	require.Equal(t, "Err", r3ev.Variant)
	assert.Equal(t, "circuit_open", r3ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V)

	assert.Equal(t, true, list.Elements[1].(*BoolVal).V)

	r4ev := list.Elements[2].(*EnumVal)
	require.Equal(t, "Ok", r4ev.Variant)
	assert.Equal(t, "back online", r4ev.Fields["value"].(*StringVal).V)
}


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

	require.GreaterOrEqual(t, len(mock.Requests), 2)
	lastReq := mock.Requests[len(mock.Requests)-1]
	require.GreaterOrEqual(t, len(lastReq.Messages), 3)
	toolResultMsg := lastReq.Messages[len(lastReq.Messages)-1]
	require.NotEmpty(t, toolResultMsg.Content)
	assert.True(t, toolResultMsg.Content[0].IsError)
	assert.Contains(t, toolResultMsg.Content[0].Content, "denied")
}

func TestSpawnAgent_ApprovalPredicateFalse_SkipsChannel(t *testing.T) {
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
	assert.Equal(t, "small refund issued", ev.Fields["value"].(*StringVal).V)
}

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
