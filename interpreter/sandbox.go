package interpreter

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"

	"github.com/adriangitvitz/yoru/audit"
)

type EffectBroker struct {
	interp    *Interpreter
	construct string
	allowed   map[string]bool
}

func NewEffectBroker(interp *Interpreter, construct string, effects []string) *EffectBroker {
	allowed := make(map[string]bool, len(effects))
	for _, e := range effects {
		allowed[e] = true
	}
	return &EffectBroker{interp: interp, construct: construct, allowed: allowed}
}

func (b *EffectBroker) Request(effect, method string, args []Value) (Value, bool) {
	if !b.allowed[effect] {
		b.record(effect, audit.Denied)
		return MakeErrResult("effect_denied",
			fmt.Sprintf("SDK tool '%s' attempted effect '%s' not in its declared set", b.construct, effect)), false
	}

	provider, found := b.interp.ResolveEffectProvider(effect)
	if !found {
		return MakeErrResult("effect_no_handler",
			fmt.Sprintf("effect '%s' has no handler installed", effect)), false
	}
	obj, ok := provider.(*ObjectVal)
	if !ok {
		return MakeErrResult("effect_no_handler", fmt.Sprintf("effect '%s' provider is not callable", effect)), false
	}
	m, ok := obj.Fields[method]
	if !ok {
		return MakeErrResult("effect_unknown_method",
			fmt.Sprintf("effect '%s' has no method '%s'", effect, method)), false
	}
	fn, ok := m.(*BuiltinVal)
	if !ok {
		return MakeErrResult("effect_unknown_method", fmt.Sprintf("%s.%s is not callable", effect, method)), false
	}

	result, err := fn.Fn(args)
	if err != nil {
		return MakeErrResult("effect_failed", err.Error()), false
	}
	b.record(effect, audit.Allowed)
	if result == nil {
		result = &NilVal{}
	}
	return result, true
}

func (b *EffectBroker) record(effect string, decision audit.Decision) {
	if b.interp.auditTrail == nil {
		return
	}
	b.interp.appendTrail(audit.Entry{
		Tool:     b.construct,
		Decision: decision,
		Effects:  []string{effect},
		Context:  audit.Context{Agent: "sdk", GrantedCaps: append([]string(nil), b.interp.capabilityStack...)},
	})
}

type sandboxGuestMsg struct {
	Type   string            `json:"type"`
	Effect string            `json:"effect,omitempty"`
	Method string            `json:"method,omitempty"`
	Args   []json.RawMessage `json:"args,omitempty"`
	Value  json.RawMessage   `json:"value,omitempty"`
}

type sandboxHostReply struct {
	Type  string          `json:"type"`
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

func (interp *Interpreter) RunSandboxedTool(command []string, env []string, construct string, effects []string, input Value) (Value, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("sandbox: empty command")
	}
	broker := NewEffectBroker(interp, construct, effects)

	home, err := os.MkdirTemp("", "yoru-sandbox-home-")
	if err != nil {
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	defer os.RemoveAll(home)

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = sandboxEnv(home, env)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))

	inputJSON, _ := json.Marshal(yoruValueToGo(input))
	if err := enc.Encode(map[string]any{"type": "invoke", "input": json.RawMessage(inputJSON)}); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("sandbox: %w", err)
	}

	for {
		var msg sandboxGuestMsg
		if err := dec.Decode(&msg); err != nil {
			_ = cmd.Wait()
			return nil, fmt.Errorf("sandbox protocol error: %w", err)
		}
		switch msg.Type {
		case "effect":
			args := make([]Value, len(msg.Args))
			for i, a := range msg.Args {
				args[i] = jsonRawToValue(a)
			}
			result, ok := broker.Request(msg.Effect, msg.Method, args)
			reply := sandboxHostReply{Type: "effect_result", OK: ok}
			if ok {
				v, _ := json.Marshal(yoruValueToGo(result))
				reply.Value = v
			} else {
				reply.Error = "effect denied"
			}
			if err := enc.Encode(reply); err != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				return nil, fmt.Errorf("sandbox: %w", err)
			}
		case "result":
			_ = stdin.Close()
			_ = cmd.Wait()
			return jsonRawToValue(msg.Value), nil
		default:
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("sandbox: unexpected message type %q", msg.Type)
		}
	}
}

var sandboxEnvAllowList = []string{"PATH", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "TMPDIR"}

func sandboxEnv(home string, explicit []string) []string {
	out := make([]string, 0, len(sandboxEnvAllowList)+len(explicit)+1)
	for _, k := range sandboxEnvAllowList {
		if v, ok := os.LookupEnv(k); ok {
			out = append(out, k+"="+v)
		}
	}
	out = append(out, "HOME="+home)
	return append(out, explicit...)
}
