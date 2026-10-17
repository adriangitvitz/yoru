package interpreter

import (
	"sync"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)


type panickyClient struct {
	mu          sync.Mutex
	calls       int
	panicOn     int
	okResponse  agent.CompletionResponse
}

func (c *panickyClient) Complete(req agent.CompletionRequest) (agent.CompletionResponse, error) {
	c.mu.Lock()
	c.calls++
	n := c.calls
	c.mu.Unlock()

	if n == c.panicOn {
		panic("synthetic LLM failure")
	}
	return c.okResponse, nil
}

func Test_SupervisedAgent_RestartsAfterCrash(t *testing.T) {
	interp := NewInterpreter()
	interp.SetLLMClient(&panickyClient{
		panicOn:    1,
		okResponse: agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "ok"}}, StopReason: "end_turn"},
	})

	decl := &parser.AgentDecl{
		Name:   "Panicky",
		Model:  "test",
		System: "test",
		Tools:  nil,
	}
	interp.agentDecls["Panicky"] = decl

	sup := NewSupervisor(interp, SupervisorConfig{
		Strategy:      OneForOne,
		MaxRestarts:   3,
		WindowSeconds: 60,
	}, []ChildSpec{
		{Name: "Panicky", AgentDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	originalRefs := sup.Children()
	require.Len(t, originalRefs, 1)
	originalRef := originalRefs[0]

	replyCh := make(chan Value, 1)
	originalRef.Mailbox <- ActorMessage{
		Method:  "chat",
		Args:    map[string]Value{"prompt": &StringVal{V: "crash me"}},
		ReplyCh: replyCh,
	}

	deadline := time.Now().Add(2 * time.Second)
	var restartedRef *ActorRef
	for time.Now().Before(deadline) {
		refs := sup.Children()
		if len(refs) == 1 && refs[0] != originalRef {
			restartedRef = refs[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	require.NotNil(t, restartedRef, "supervisor did not restart agent after crash within 2s")

	replyCh2 := make(chan Value, 1)
	restartedRef.Mailbox <- ActorMessage{
		Method:  "chat",
		Args:    map[string]Value{"prompt": &StringVal{V: "again"}},
		ReplyCh: replyCh2,
	}
	select {
	case result := <-replyCh2:
		sv, ok := result.(*StringVal)
		require.True(t, ok, "expected StringVal from restarted agent, got %T (%s)", result, result.Inspect())
		assert.Equal(t, "ok", sv.V)
	case <-time.After(2 * time.Second):
		t.Fatal("restarted agent did not reply within 2s")
	}
}

func Test_SuperviseAgents_Builtin_ReturnsMap(t *testing.T) {
	interp := NewInterpreter()
	mock := agent.NewMockClient(
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "alpha-reply"}}, StopReason: "end_turn"},
		agent.CompletionResponse{Content: []agent.ContentBlock{{Type: "text", Text: "beta-reply"}}, StopReason: "end_turn"},
	)
	interp.SetLLMClient(mock)

	src := `
agent Alpha { model: "test" system: "alpha specialist" }
agent Beta  { model: "test" system: "beta specialist" }

let team = supervise_agents(["Alpha", "Beta"], "one_for_one", 3, 60)
let a = team.get("Alpha").chat("hi") ?? "FAIL"
let b = team.get("Beta").chat("hi") ?? "FAIL"
a + "|" + b
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	sv, ok := res.LastValue.(*StringVal)
	require.True(t, ok, "expected StringVal, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	assert.Equal(t, "alpha-reply|beta-reply", sv.V)
}

func Test_SuperviseAgents_UnknownAgent_ReturnsErr(t *testing.T) {
	interp := NewInterpreter()
	interp.SetLLMClient(agent.NewMockClient())
	res, err := interp.EvalSourceRaw(`supervise_agents(["DoesNotExist"], "one_for_one", 3, 60)`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", res.LastValue)
	assert.Equal(t, "Err", ev.Variant)
}
