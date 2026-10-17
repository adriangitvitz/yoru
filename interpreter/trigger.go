package interpreter

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/parser"
)

type triggerRuntime struct {
	decl    *parser.TriggerDecl
	interp  *Interpreter
	handler *FunctionVal
	mailbox chan Value
	stopCh  chan struct{}
	once    sync.Once
}

const triggerMailboxCap = 256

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

func (tr *triggerRuntime) enqueue(payload Value) error {
	select {
	case tr.mailbox <- payload:
		return nil
	default:
		return fmt.Errorf("trigger_mailbox_full: %s", tr.decl.Name)
	}
}

func (tr *triggerRuntime) stop() {
	tr.once.Do(func() {
		close(tr.stopCh)
	})
}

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
		return
	}
	child := tr.interp.cloneForChild(NewEnclosedEnvironment(tr.handler.Env))
	if len(tr.handler.Params) > 0 {
		child.env.Set(tr.handler.Params[0].Name, payload)
	}
	result := child.evalBlock(tr.handler.Body)
	if rs, ok := result.(*ReturnSignal); ok {
		_ = rs
	}
}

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

func (interp *Interpreter) StopTriggers() {
	interp.triggerMu.Lock()
	defer interp.triggerMu.Unlock()
	for _, tr := range interp.activeTriggers {
		tr.stop()
	}
	interp.activeTriggers = make(map[string]*triggerRuntime)
}

func (interp *Interpreter) emitToTrigger(name string, payload Value) error {
	interp.triggerMu.Lock()
	tr, ok := interp.activeTriggers[name]
	interp.triggerMu.Unlock()
	if !ok {
		return nil
	}
	if err := validatePayloadShape(tr.decl.PayloadFields, payload); err != nil {
		return err
	}
	return tr.enqueue(payload)
}

func (interp *Interpreter) emitToMCP(name string, payload Value) error {
	if interp.mcpPublisher == nil {
		return fmt.Errorf("no_mcp_transport")
	}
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
		return fmt.Errorf("mcp_notify_%s", err.Error())
	}
	raw, err := yoruValueToJSON(payload)
	if err != nil {
		return fmt.Errorf("mcp_notify_marshal: %w", err)
	}
	return interp.mcpPublisher.Publish(name, raw)
}

func yoruValueToJSON(v Value) (json.RawMessage, error) {
	g := yoruValueToGo(v)
	return json.Marshal(g)
}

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
			return makeErrResult(err.Error(), err.Error())
		}
	}

	return makeOkResult(&NilVal{})
}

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
