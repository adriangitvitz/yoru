package interpreter

import (
	"sync"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeCrashableCounterDecl(name string) *parser.ActorDecl {
	return &parser.ActorDecl{
		Name: name,
		States: []parser.StateField{
			{Name: "count", TypeExpr: "Int", Default: &parser.IntegerLiteral{Value: 0}},
		},
		Receives: []parser.ReceiveBlock{
			{
				MessageType: "Increment",
				Body: &parser.BlockExpression{
					Statements: []parser.Statement{
						&parser.ExpressionStatement{
							Expression: &parser.AssignmentExpression{
								Left: &parser.FieldAccessExpression{
									Left:  &parser.SelfExpression{},
									Field: "count",
								},
								Operator: "+=",
								Value:    &parser.IntegerLiteral{Value: 1},
							},
						},
					},
				},
			},
			{
				MessageType: "GetCount",
				ReturnType:  "Int",
				Body: &parser.BlockExpression{
					Statements: []parser.Statement{
						&parser.ExpressionStatement{
							Expression: &parser.FieldAccessExpression{
								Left:  &parser.SelfExpression{},
								Field: "count",
							},
						},
					},
				},
			},
			{
				MessageType: "Crash",
				Body: &parser.BlockExpression{
					Statements: []parser.Statement{
						&parser.ExpressionStatement{
							Expression: &parser.ForInExpression{
								Variable: "_",
								Iterable: &parser.IntegerLiteral{Value: 0},
								Body:     &parser.BlockExpression{Statements: nil},
							},
						},
					},
				},
			},
		},
	}
}

func sendCrash(ref *ActorRef) {
	ref.Mailbox <- ActorMessage{Method: "Crash"}
}

func sendIncrement(ref *ActorRef) {
	ref.Mailbox <- ActorMessage{Method: "Increment"}
}

func askCount(t *testing.T, interp *Interpreter, ref *ActorRef) int64 {
	t.Helper()
	result, err := interp.AskActor(ref, "GetCount", nil)
	require.NoError(t, err)
	return result.(*IntVal).V
}

func waitForRestart(t *testing.T, sup *Supervisor, idx int, oldRef *ActorRef) *ActorRef {
	t.Helper()
	select {
	case <-oldRef.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for old actor to stop")
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("timeout waiting for restart")
			return nil
		default:
			children := sup.Children()
			if idx < len(children) && children[idx] != oldRef {
				time.Sleep(10 * time.Millisecond)
				return children[idx]
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func defaultConfig() SupervisorConfig {
	return SupervisorConfig{
		Strategy:      OneForOne,
		MaxRestarts:   5,
		WindowSeconds: 60,
	}
}

func TestSupervisor_StartsChildren(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	require.Len(t, children, 2)

	assert.Equal(t, int64(0), askCount(t, interp, children[0]))
	assert.Equal(t, int64(0), askCount(t, interp, children[1]))
}

func TestSupervisor_OneForOne_RestartsOnlyCrashedChild(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	for range 3 {
		sendIncrement(children[1])
	}
	assert.Equal(t, int64(3), askCount(t, interp, children[1]))

	oldW1 := children[0]
	sendCrash(oldW1)
	newW1 := waitForRestart(t, sup, 0, oldW1)

	assert.Equal(t, int64(0), askCount(t, interp, newW1))
	assert.Equal(t, int64(3), askCount(t, interp, sup.Children()[1]))
}

func TestSupervisor_OneForAll_RestartsAllChildren(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: OneForAll, MaxRestarts: 5, WindowSeconds: 60}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	for range 5 {
		sendIncrement(children[0])
		sendIncrement(children[1])
	}
	assert.Equal(t, int64(5), askCount(t, interp, children[0]))
	assert.Equal(t, int64(5), askCount(t, interp, children[1]))

	oldW1 := children[0]
	oldW2 := children[1]
	sendCrash(oldW1)

	newW1 := waitForRestart(t, sup, 0, oldW1)
	newChildren := sup.Children()
	assert.NotEqual(t, oldW2, newChildren[1], "w2 should have been restarted")

	assert.Equal(t, int64(0), askCount(t, interp, newW1))
	assert.Equal(t, int64(0), askCount(t, interp, newChildren[1]))
}

func TestSupervisor_RestForOne_RestartsSubsequentChildren(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: RestForOne, MaxRestarts: 5, WindowSeconds: 60}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "a", ActorDecl: decl},
		{Name: "b", ActorDecl: decl},
		{Name: "c", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	for range 3 {
		sendIncrement(children[0])
	}
	for range 5 {
		sendIncrement(children[1])
	}
	for range 7 {
		sendIncrement(children[2])
	}
	assert.Equal(t, int64(3), askCount(t, interp, children[0]))
	assert.Equal(t, int64(5), askCount(t, interp, children[1]))
	assert.Equal(t, int64(7), askCount(t, interp, children[2]))

	oldB := children[1]
	sendCrash(oldB)
	waitForRestart(t, sup, 1, oldB)

	newChildren := sup.Children()
	assert.Equal(t, children[0], newChildren[0], "A should not be restarted")
	assert.Equal(t, int64(3), askCount(t, interp, newChildren[0]))
	assert.Equal(t, int64(0), askCount(t, interp, newChildren[1]))
	assert.Equal(t, int64(0), askCount(t, interp, newChildren[2]))
}

func TestSupervisor_GetChildren_ReturnsCurrentRefs(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "a", ActorDecl: decl},
		{Name: "b", ActorDecl: decl},
		{Name: "c", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	assert.Len(t, children, 3)
	for _, ref := range children {
		assert.NotNil(t, ref)
		assert.Equal(t, "Counter", ref.Name)
	}
}

func TestSupervisor_CrashBudget_AllowsUnderLimit(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: OneForOne, MaxRestarts: 3, WindowSeconds: 60}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "w1", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	for range 3 {
		children := sup.Children()
		old := children[0]
		sendCrash(old)
		waitForRestart(t, sup, 0, old)
	}

	assert.False(t, sup.Stopped(), "supervisor should still be running")
	assert.Equal(t, int64(0), askCount(t, interp, sup.Children()[0]))
}

func TestSupervisor_CrashBudget_ExceededStopsSupervisor(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: OneForOne, MaxRestarts: 2, WindowSeconds: 60}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())

	for range 2 {
		children := sup.Children()
		old := children[0]
		sendCrash(old)
		waitForRestart(t, sup, 0, old)
	}
	assert.False(t, sup.Stopped())

	children := sup.Children()
	old := children[0]
	sendCrash(old)

	<-old.Done
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("timeout waiting for supervisor to stop")
		default:
			if sup.Stopped() {
				for _, ref := range sup.Children() {
					select {
					case <-ref.Done:
					case <-time.After(1 * time.Second):
						t.Fatal("child not stopped after supervisor shutdown")
					}
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestSupervisor_CrashBudget_WindowResets(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: OneForOne, MaxRestarts: 1, WindowSeconds: 1}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "w1", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	old := children[0]
	sendCrash(old)
	waitForRestart(t, sup, 0, old)
	assert.False(t, sup.Stopped())

	time.Sleep(1200 * time.Millisecond)

	children = sup.Children()
	old = children[0]
	sendCrash(old)
	waitForRestart(t, sup, 0, old)
	assert.False(t, sup.Stopped(), "supervisor should still be running — old crash expired")
}

func TestSupervisor_AddChild_DynamicRegistration(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	assert.Len(t, sup.Children(), 1)

	newRef := sup.AddChild(ChildSpec{Name: "w2", ActorDecl: decl})
	require.NotNil(t, newRef)
	assert.Len(t, sup.Children(), 2)

	assert.Equal(t, int64(0), askCount(t, interp, newRef))
	sendIncrement(newRef)
	assert.Equal(t, int64(1), askCount(t, interp, newRef))
}

func TestSupervisor_RemoveChild(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	w1 := children[0]
	w2 := children[1]

	sup.RemoveChild(w1)
	assert.Len(t, sup.Children(), 1)

	select {
	case <-w1.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("removed child goroutine did not exit")
	}

	assert.Equal(t, int64(0), askCount(t, interp, w2))
}

func TestSupervisor_Stop_StopsAllChildren(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())

	children := sup.Children()
	sup.Stop()

	for i, ref := range children {
		select {
		case <-ref.Done:
		case <-time.After(2 * time.Second):
			t.Fatalf("child %d did not stop", i)
		}
	}
	assert.True(t, sup.Stopped())
}

func TestSupervisor_RestartedActor_FreshState(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	for range 10 {
		sendIncrement(children[0])
	}
	assert.Equal(t, int64(10), askCount(t, interp, children[0]))

	old := children[0]
	sendCrash(old)
	newRef := waitForRestart(t, sup, 0, old)

	assert.Equal(t, int64(0), askCount(t, interp, newRef))
}

func TestSupervisor_UnsupervisedActor_PanicRecovery(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	ref := interp.spawnActor(decl, nil)

	sendIncrement(ref)
	assert.Equal(t, int64(1), askCount(t, interp, ref))

	sendCrash(ref)

	select {
	case <-ref.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("unsupervised actor goroutine did not exit after panic")
	}
}

func TestSupervisor_ConcurrentCrashes_RaceClean(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	config := SupervisorConfig{Strategy: OneForOne, MaxRestarts: 10, WindowSeconds: 60}
	sup := NewSupervisor(interp, config, []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
		{Name: "w3", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()

	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sendCrash(children[idx])
		}(i)
	}
	wg.Wait()

	for i := range 3 {
		waitForRestart(t, sup, i, children[i])
	}

	newChildren := sup.Children()
	for i := range 3 {
		assert.Equal(t, int64(0), askCount(t, interp, newChildren[i]))
	}
}

func TestSupervisor_ConcurrentMessages_WhileRestarting(t *testing.T) {
	interp := NewInterpreter()
	decl := makeCrashableCounterDecl("Counter")

	sup := NewSupervisor(interp, defaultConfig(), []ChildSpec{
		{Name: "w1", ActorDecl: decl},
		{Name: "w2", ActorDecl: decl},
	})
	require.NoError(t, sup.Start())
	defer sup.Stop()

	children := sup.Children()
	w2 := children[1]

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10 {
			sendIncrement(w2)
			time.Sleep(5 * time.Millisecond)
		}
	}()

	sendCrash(children[0])
	waitForRestart(t, sup, 0, children[0])

	<-done

	count := askCount(t, interp, w2)
	assert.Equal(t, int64(10), count)
}

func TestSupervisorBuiltin_New_ReturnsSupervisorVal(t *testing.T) {
	src := `
actor Counter {
  state count: Int = 0
  receive Inc { self.count += 1 }
  receive Get -> Int { self.count }
}
let sup = Supervisor.new(["Counter"], "one_for_one", 3, 60)
sup
`
	v := evalOK(t, src)
	_, ok := v.(*SupervisorVal)
	require.True(t, ok, "expected *SupervisorVal, got %T (%s)", v, v.Inspect())
}

func TestSupervisorBuiltin_New_NotAutoStarted(t *testing.T) {
	src := `
actor Counter {
  state count: Int = 0
  receive Inc { self.count += 1 }
  receive Get -> Int { self.count }
}
let sup = Supervisor.new(["Counter"], "one_for_one", 3, 60)
let refs = sup.children()
to_string(len(refs))
`
	assert.Equal(t, "0", evalString(t, src),
		"children() before start() should be empty")
}

func TestSupervisorBuiltin_Start_SpawnsChildrenByName(t *testing.T) {
	src := `
actor Counter {
  state count: Int = 0
  receive Inc { self.count += 1 }
  receive Get -> Int { self.count }
}
let sup = Supervisor.new(["Counter"], "one_for_one", 3, 60)
sup.start()
let refs = sup.children()
let c = refs.get("Counter")
c <- Inc
c <- Inc
c.ask(Get)
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result, got %T", v)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, int64(2), ev.Fields["value"].(*IntVal).V)
}

func TestSupervisorBuiltin_Start_AcceptsActorAndAgentNames(t *testing.T) {
	src := `
actor Counter {
  state n: Int = 0
  receive Inc { self.n += 1 }
  receive Get -> Int { self.n }
}
agent Greeter {
  model: "test"
  system: "be brief"
}
let sup = Supervisor.new(["Counter", "Greeter"], "one_for_one", 3, 60)
sup.start()
to_string(len(sup.children()))
`
	assert.Equal(t, "2", evalString(t, src))
}

func TestSupervisorBuiltin_Stop_ClosesChildren(t *testing.T) {
	src := `
actor Counter {
  state n: Int = 0
  receive Inc { self.n += 1 }
  receive Get -> Int { self.n }
}
let sup = Supervisor.new(["Counter"], "one_for_one", 3, 60)
sup.start()
let c_before = sup.children().get("Counter")
sup.stop()
c_before.ask(Get)
`
	old := AskTimeout
	AskTimeout = 100 * time.Millisecond
	defer func() { AskTimeout = old }()

	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant, "ask after stop should surface Result.Err")
}

func TestSupervisorBuiltin_New_UnknownName_ReturnsErr(t *testing.T) {
	src := `
let sup = Supervisor.new(["NoSuchActor"], "one_for_one", 3, 60)
sup
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err for unknown actor, got %T", v)
	assert.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	kind := errObj.Fields["kind"].(*StringVal).V
	assert.Equal(t, "supervisor_bad_args", kind)
}

func TestSupervisorBuiltin_New_BadStrategy_ReturnsErr(t *testing.T) {
	src := `
actor Counter { state n: Int = 0; receive Inc { self.n += 1 } }
let sup = Supervisor.new(["Counter"], "round_robin", 3, 60)
sup
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant)
}

func TestSupervisorBuiltin_AddChild_RegistersAndSpawns(t *testing.T) {
	src := `
actor Counter {
  state n: Int = 0
  receive Inc { self.n += 1 }
  receive Get -> Int { self.n }
}
actor Logger {
  state lines: Int = 0
  receive Log { self.lines += 1 }
  receive Lines -> Int { self.lines }
}
let sup = Supervisor.new(["Counter"], "one_for_one", 3, 60)
sup.start()
sup.add_child("Logger")
to_string(len(sup.children()))
`
	assert.Equal(t, "2", evalString(t, src))
}
