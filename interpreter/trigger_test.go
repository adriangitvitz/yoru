package interpreter

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakePublisher captures published frames in-memory so tests can assert
// what would have been written to the MCP transport without actually
// touching stdout.
type fakePublisher struct {
	mu     sync.Mutex
	frames []capturedFrame
}

type capturedFrame struct {
	Method string
	Params json.RawMessage
}

func (f *fakePublisher) Publish(method string, params json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames = append(f.frames, capturedFrame{Method: method, Params: params})
	return nil
}

func (f *fakePublisher) Frames() []capturedFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]capturedFrame, len(f.frames))
	copy(out, f.frames)
	return out
}

func TestTrigger_Emit_FiresHandler(t *testing.T) {
	// Cross-goroutine assertion uses an actor (mailbox-synchronized)
	// rather than a Yoru `mut` variable — the env isn't thread-safe by
	// design (matches the actor isolation model).
	interp := NewInterpreter()
	src := `
actor Recorder {
  state value: String = ""
  receive Mark(v: String) { self.value = v }
  receive Get -> String { self.value }
}
let recorder = spawn Recorder()

trigger OnEvent {
  payload: { msg: String }
  on_event: fn(e) => { recorder <- Mark(v: e.msg) }
}
`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	interp.StartTriggers()
	defer interp.StopTriggers()

	_, err = interp.EvalSourceRaw(`emit OnEvent({ msg: "hello" })`)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		r, err := interp.EvalSourceRaw(`recorder.ask(Get)`)
		if err != nil {
			return false
		}
		ev, ok := r.LastValue.(*EnumVal)
		if !ok || ev.Variant != "Ok" {
			return false
		}
		s, ok := ev.Fields["value"].(*StringVal)
		return ok && s.V == "hello"
	}, 1*time.Second, 10*time.Millisecond, "handler should mark recorder via actor")
}

func TestTrigger_EmitPayloadMismatch_ReturnsErr(t *testing.T) {
	interp := NewInterpreter()
	src := `
trigger OnEvent {
  payload: { count: Int }
  on_event: fn(e) => e.count
}
`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	interp.StartTriggers()
	defer interp.StopTriggers()

	// Missing field — use a non-empty object that lacks `count`.
	// (An empty `{ }` parses as a BlockExpression, not an ObjectLiteral,
	// so that path surfaces payload_must_be_object instead.)
	res, err := interp.EvalSourceRaw(`emit OnEvent({ other: 5 })`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok)
	require.Equal(t, "Err", ev.Variant)
	errKind := ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V
	assert.Contains(t, errKind, "missing_field",
		"missing required field should surface as emit_payload_missing_field; got %s", errKind)

	// Wrong type
	res, err = interp.EvalSourceRaw(`emit OnEvent({ count: "not an int" })`)
	require.NoError(t, err)
	ev = res.LastValue.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	errKind = ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V
	assert.Contains(t, errKind, "type_mismatch",
		"wrong type should surface as emit_payload_type_mismatch; got %s", errKind)
}

func TestMCPNotify_NoPublisher_ReturnsErr(t *testing.T) {
	interp := NewInterpreter()
	src := `
mcp Server {
  transport: .stdio
  notifications: [Foo(x: String)]
}
let r = mcp_notify("Foo", { x: "hi" })
r
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok)
	require.Equal(t, "Err", ev.Variant)
	kind := ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V
	assert.Equal(t, "no_mcp_transport", kind)
}

func TestMCPNotify_WritesThroughPublisher(t *testing.T) {
	interp := NewInterpreter()
	fake := &fakePublisher{}
	interp.SetMCPPublisher(fake)

	src := `
mcp Server {
  transport: .stdio
  notifications: [SourceUpdated(path: String)]
}
let r = mcp_notify("SourceUpdated", { path: "/x.json" })
r
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)

	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Ok", ev.Variant)

	frames := fake.Frames()
	require.Len(t, frames, 1)
	assert.Equal(t, "SourceUpdated", frames[0].Method)
	assert.JSONEq(t, `{"path":"/x.json"}`, string(frames[0].Params))
}

func TestMCPNotify_UnknownMethod_ReturnsErr(t *testing.T) {
	interp := NewInterpreter()
	fake := &fakePublisher{}
	interp.SetMCPPublisher(fake)

	src := `
mcp Server {
  transport: .stdio
  notifications: [Foo(x: String)]
}
mcp_notify("WrongName", { x: "hi" })
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev := res.LastValue.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	kind := ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V
	assert.Contains(t, kind, "mcp_notify_unknown_method")
}

func TestEmit_CrossWiresByName_BothHandlerAndPublisher(t *testing.T) {
	interp := NewInterpreter()
	fake := &fakePublisher{}
	interp.SetMCPPublisher(fake)

	src := `
mcp Server {
  transport: .stdio
  notifications: [SourceUpdated(path: String)]
}
actor Recorder {
  state value: String = ""
  receive Mark(v: String) { self.value = v }
  receive Get -> String { self.value }
}
let recorder = spawn Recorder()

trigger SourceUpdated {
  payload: { path: String }
  on_event: fn(e) => { recorder <- Mark(v: e.path) }
}
`
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	interp.StartTriggers()
	defer interp.StopTriggers()

	_, err = interp.EvalSourceRaw(`emit SourceUpdated({ path: "/y.json" })`)
	require.NoError(t, err)

	// In-process handler observed the emit (via actor mailbox sync).
	require.Eventually(t, func() bool {
		r, err := interp.EvalSourceRaw(`recorder.ask(Get)`)
		if err != nil {
			return false
		}
		ev, ok := r.LastValue.(*EnumVal)
		if !ok || ev.Variant != "Ok" {
			return false
		}
		s, ok := ev.Fields["value"].(*StringVal)
		return ok && s.V == "/y.json"
	}, 1*time.Second, 10*time.Millisecond, "trigger handler should fire from same emit")

	// Publisher saw the outbound frame.
	frames := fake.Frames()
	require.Len(t, frames, 1, "MCP notification should publish from same emit")
	assert.Equal(t, "SourceUpdated", frames[0].Method)
	assert.JSONEq(t, `{"path":"/y.json"}`, string(frames[0].Params))
}
