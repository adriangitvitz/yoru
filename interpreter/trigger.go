package interpreter

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/parser"
)

// triggerRuntime owns a single declared `trigger` decl's goroutine,
// mailbox, and (optional) debounce state. One instance per
// *parser.TriggerDecl, lazily constructed by interp.StartTriggers.
//
// Triggers are language-level event channels — emit fires them
// in-process; if the same name appears in an MCPDecl's notifications
// list, the same emit ALSO publishes outbound to the MCP client.
// Cross-wiring lives at the call site (EmitStatement evaluation).
//
// The on_event FunctionVal is resolved EAGERLY at startup so each
// invocation reuses the same captured-closure value without touching
// interp.env from the trigger goroutine — touching the parent env's
// scope stack from off-goroutine produces races with concurrent
// EvalSourceRaw callers (the same isolation problem actors solve by
// running each receive on a child interpreter).
type triggerRuntime struct {
	decl    *parser.TriggerDecl
	interp  *Interpreter
	handler *FunctionVal // resolved once at startup
	mailbox chan Value
	stopCh  chan struct{}
	once    sync.Once
}

const triggerMailboxCap = 256

// newTriggerRuntime spawns the goroutine and returns the runtime
// handle. The on_event lambda is resolved eagerly on the caller's
// goroutine (StartTriggers holds the parent env stable) so the
// trigger goroutine never touches interp.env, only the captured
// closure's own env.
func newTriggerRuntime(decl *parser.TriggerDecl, interp *Interpreter) *triggerRuntime {
	handlerVal := interp.evalExpression(decl.OnEvent)
	handler, _ := handlerVal.(*FunctionVal)
	tr := &triggerRuntime{
		decl:    decl,
		interp:  interp,
		handler: handler,
		mailbox: make(chan Value, triggerMailboxCap),
		stopCh:  make(chan struct{}),
	}
	go tr.run()
	return tr
}

// enqueue offers a payload to the mailbox. Drops if the mailbox is
// full (256 in-flight events for one trigger is already pathological;
// dropping is safer than blocking the emit site for unbounded time
// and surfacing as a deadlock).
func (tr *triggerRuntime) enqueue(payload Value) error {
	select {
	case tr.mailbox <- payload:
		return nil
	default:
		return fmt.Errorf("trigger_mailbox_full: %s", tr.decl.Name)
	}
}

// stop signals the goroutine to exit and (idempotently) closes the
// mailbox after the goroutine finishes draining.
func (tr *triggerRuntime) stop() {
	tr.once.Do(func() {
		close(tr.stopCh)
	})
}

// run is the trigger's drain loop. With no debounce: each payload
// runs the handler synchronously, preserving ordering. With debounce:
// trailing-edge — replace pending payload on each emit, reset timer,
// fire once when timer elapses.
//
// Handler panics are recovered with a stderr log + continue (matches
// unsupervised actor semantics at actor.go:85-95). No supervisor
// integration in v1.
func (tr *triggerRuntime) run() {
	if tr.decl.DebounceMs <= 0 {
		tr.runImmediate()
		return
	}
	tr.runDebounced()
}

func (tr *triggerRuntime) runImmediate() {
	for {
		select {
		case payload := <-tr.mailbox:
			tr.invokeHandler(payload)
		case <-tr.stopCh:
			return
		}
	}
}

func (tr *triggerRuntime) runDebounced() {
	window := time.Duration(tr.decl.DebounceMs) * time.Millisecond
	var pending Value
	var hasPending bool
	var timer *time.Timer
	var timerC <-chan time.Time

	resetTimer := func() {
		if timer == nil {
			timer = time.NewTimer(window)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(window)
		}
		timerC = timer.C
	}

	for {
		select {
		case payload := <-tr.mailbox:
			pending = payload
			hasPending = true
			resetTimer()
		case <-timerC:
			timerC = nil
			if hasPending {
				p := pending
				pending = nil
				hasPending = false
				tr.invokeHandler(p)
			}
		case <-tr.stopCh:
			if timer != nil {
				timer.Stop()
			}
			return
		}
	}
}

func (tr *triggerRuntime) invokeHandler(payload Value) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "[trigger %s] handler panicked: %v\n", tr.decl.Name, r)
		}
	}()
	if tr.handler == nil {
		return // on_event didn't resolve to a function — log already happened at startup
	}
	// Build a child interpreter rooted at the handler's captured env so
	// scope changes during evaluation don't race the parent goroutine's
	// env access. Mirrors the actor receive child-interp pattern.
	child := tr.interp.cloneForChild(NewEnclosedEnvironment(tr.handler.Env))
	if len(tr.handler.Params) > 0 {
		child.env.Set(tr.handler.Params[0].Name, payload)
	}
	result := child.evalBlock(tr.handler.Body)
	if rs, ok := result.(*ReturnSignal); ok {
		_ = rs
	}
}

// StartTriggers spins up one goroutine per declared trigger. Idempotent:
// repeated calls do not restart already-running triggers. Called from
// `cmd/yoru/run.go` (after EvalProgram, before service auto-start) AND
// from the generated MCP main (before ServeStdio).
func (interp *Interpreter) StartTriggers() {
	interp.triggerMu.Lock()
	defer interp.triggerMu.Unlock()
	for name, decl := range interp.triggerDecls {
		if _, running := interp.activeTriggers[name]; running {
			continue
		}
		interp.activeTriggers[name] = newTriggerRuntime(decl, interp)
	}
}

// StopTriggers shuts down all running triggers. Called by Reset() and
// during test teardown to avoid goroutine leaks.
func (interp *Interpreter) StopTriggers() {
	interp.triggerMu.Lock()
	defer interp.triggerMu.Unlock()
	for _, tr := range interp.activeTriggers {
		tr.stop()
	}
	interp.activeTriggers = make(map[string]*triggerRuntime)
}

// emitToTrigger validates payload and enqueues onto the matching
// trigger's mailbox. Returns nil if no trigger by that name exists
// (the cross-wire path is fine with name-only-matching a notification).
// Validation errors surface as typed kinds so callers can match on
// kind without parsing the message.
func (interp *Interpreter) emitToTrigger(name string, payload Value) error {
	interp.triggerMu.Lock()
	tr, ok := interp.activeTriggers[name]
	interp.triggerMu.Unlock()
	if !ok {
		return nil // no in-process trigger for this name — that's OK
	}
	if err := validatePayloadShape(tr.decl.PayloadFields, payload); err != nil {
		return err
	}
	return tr.enqueue(payload)
}

// emitToMCP serializes the payload to JSON and publishes via the
// configured MCPPublisher. Validates against the declared
// notification's param shape first. Returns Result.Err-style kinds.
func (interp *Interpreter) emitToMCP(name string, payload Value) error {
	if interp.mcpPublisher == nil {
		return fmt.Errorf("no_mcp_transport")
	}
	// Find a declared notification by this name across all mcpDecls.
	var notif *parser.MCPNotificationDecl
	for _, d := range interp.mcpDecls {
		for i := range d.Notifications {
			if d.Notifications[i].Name == name {
				notif = &d.Notifications[i]
				break
			}
		}
		if notif != nil {
			break
		}
	}
	if notif == nil {
		return fmt.Errorf("mcp_notify_unknown_method: %s", name)
	}
	if err := validatePayloadShape(notif.Params, payload); err != nil {
		// Re-tag emit_* kinds as mcp_notify_* so callers can distinguish
		// in-process vs outbound failure points.
		return fmt.Errorf("mcp_notify_%s", err.Error())
	}
	// Marshal the payload value to JSON for the wire.
	raw, err := yoruValueToJSON(payload)
	if err != nil {
		return fmt.Errorf("mcp_notify_marshal: %w", err)
	}
	return interp.mcpPublisher.Publish(name, raw)
}

// yoruValueToJSON converts an interpreter Value (ObjectVal, primitive
// values) into a JSON-encoded byte slice for the wire.
func yoruValueToJSON(v Value) (json.RawMessage, error) {
	g := yoruValueToGo(v)
	return json.Marshal(g)
}

// evalEmitStatement is the runtime entry point for `emit Name({...})`.
// Cross-wires the call: an in-process trigger fires if a TriggerDecl
// of that name is registered; an outbound MCP notification fires if a
// declared notification of that name exists. Both can fire from a
// single emit call (name-match cross-wire).
//
// Returns nil on success or a Result.Err on validation / publish
// failure. When BOTH paths are configured, an error on either is
// surfaced — the in-process path is checked first so users see the
// in-process problem before the MCP delivery problem.
func (interp *Interpreter) evalEmitStatement(stmt *parser.EmitStatement) Value {
	payload := interp.evalExpression(stmt.Payload)

	hasTrigger := false
	interp.triggerMu.Lock()
	_, hasTrigger = interp.activeTriggers[stmt.Name]
	interp.triggerMu.Unlock()

	hasNotif := false
	for _, d := range interp.mcpDecls {
		for _, n := range d.Notifications {
			if n.Name == stmt.Name {
				hasNotif = true
				break
			}
		}
		if hasNotif {
			break
		}
	}

	if !hasTrigger && !hasNotif {
		return makeErrResult("emit_unknown_name",
			"no trigger or MCP notification named "+stmt.Name)
	}

	if hasTrigger {
		if err := interp.emitToTrigger(stmt.Name, payload); err != nil {
			return makeErrResult("emit_"+err.Error(), err.Error())
		}
	}

	if hasNotif {
		if err := interp.emitToMCP(stmt.Name, payload); err != nil {
			// emitToMCP already prefixes mcp_notify_ for payload errors
			// and returns bare kinds for transport-level errors.
			return makeErrResult(err.Error(), err.Error())
		}
	}

	return makeOkResult(&NilVal{})
}

// yoruValueToGo lowers an interpreter Value into a generic Go value
// that the standard json package knows how to marshal.
func yoruValueToGo(v Value) any {
	switch x := v.(type) {
	case *StringVal:
		return x.V
	case *IntVal:
		return x.V
	case *FloatVal:
		return x.V
	case *BoolVal:
		return x.V
	case *NilVal:
		return nil
	case *ListVal:
		out := make([]any, len(x.Elements))
		for i, e := range x.Elements {
			out[i] = yoruValueToGo(e)
		}
		return out
	case *ObjectVal:
		out := make(map[string]any, len(x.Fields))
		for k, val := range x.Fields {
			out[k] = yoruValueToGo(val)
		}
		return out
	}
	return nil
}
