package interpreter

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/parser"
)

func (interp *Interpreter) registerMesh(decl *parser.MeshDecl) {
	ns := &ObjectVal{TypeName: decl.Name, Fields: map[string]Value{}}
	ns.Fields["run"] = &BuiltinVal{
		Name: decl.Name + ".run",
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return makeMeshErr(0, "", "mesh_bad_args",
					fmt.Sprintf("%s.run(prompt) takes 1 argument, got %d", decl.Name, len(args))), nil
			}
			return interp.runMesh(decl, args[0]), nil
		},
	}
	interp.env.Set(decl.Name, ns)
}

func (interp *Interpreter) runMesh(decl *parser.MeshDecl, prompt Value) Value {
	current := prompt
	var meshBudget *agent.Budget
	if b := decl.Budget; b != nil {
		meshBudget = &agent.Budget{
			Tokens: b.Tokens, USD: b.USD, ToolCalls: b.ToolCalls,
			Wall: time.Duration(b.WallMs) * time.Millisecond, RepeatLimit: b.RepeatLimit,
			Scope: "instance", Clock: interp.clock.Now, Usage: &agent.BudgetUsage{},
		}
	}

	for i, agentName := range decl.Pipeline {
		agentDecl := interp.agentDecls[agentName]

		stagePrompt := meshStageInput(current)

		result := interp.runMeshStage(decl, i, agentName, agentDecl, stagePrompt, meshBudget)

		ev, ok := result.(*EnumVal)
		if ok && ev.Variant == "Err" {
			return result
		}
		if ok && ev.Variant == "Ok" {
			current = ev.Fields["value"]
			continue
		}
		return makeMeshErr(i, agentName, "mesh_internal",
			"unexpected stage result shape: "+result.Type())
	}

	final := meshStageInput(current)
	return makeOkResult(&StringVal{V: final})
}

func (interp *Interpreter) runMeshStage(
	decl *parser.MeshDecl,
	stageIdx int,
	agentName string,
	agentDecl *parser.AgentDecl,
	prompt string,
	meshBudget *agent.Budget,
) Value {
	maxAttempts := 1
	if decl.OnErrorPolicy == "retry" {
		maxAttempts = 1 + decl.OnErrorMaxRetries
	}

	var lastErr *EnumVal
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		start := interp.clock.Now()

		refVal := interp.spawnAgentWithBudget(agentDecl, nil, meshBudget)
		ref, ok := refVal.(*ActorRef)
		if !ok {
			return propagateAsMeshErr(stageIdx, agentName, refVal)
		}

		replyVal := interp.evalAgentChatRaw(ref, prompt)
		elapsed := interp.clock.Now().Sub(start)

		ev, isResult := replyVal.(*EnumVal)
		if !isResult {
			meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "ok", elapsed)
			return makeOkResult(replyVal)
		}

		if ev.Variant == "Ok" {
			meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "ok", elapsed)
			return ev
		}

		kind := errKind(ev)
		meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "err "+kind, elapsed)
		lastErr = ev

		if !shouldRetryMeshKind(kind) {
			break
		}
		if attempt == maxAttempts {
			break
		}
	}

	return propagateAsMeshErr(stageIdx, agentName, lastErr)
}

func meshStageInput(v Value) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(*StringVal); ok {
		return s.V
	}
	if obj, ok := v.(*ObjectVal); ok {
		if obj.TypeName == "Degraded" {
			if reply, ok := obj.Fields["reply"]; ok {
				return meshStageInput(reply)
			}
			return v.Inspect()
		}
		g := yoruValueToGo(v)
		raw, err := json.Marshal(g)
		if err != nil {
			return v.Inspect()
		}
		return string(raw)
	}
	return v.Inspect()
}

func shouldRetryMeshKind(kind string) bool {
	if strings.HasPrefix(kind, "approval_") {
		return false
	}
	switch kind {
	case "circuit_open", "llm_not_configured", "flow_denied", "budget_exceeded", "loop_detected", "budget_price_unknown":
		return false
	}
	return true
}

func errKind(ev *EnumVal) string {
	errObj, ok := ev.Fields["error"].(*ObjectVal)
	if !ok {
		return ""
	}
	kind, ok := errObj.Fields["kind"].(*StringVal)
	if !ok {
		return ""
	}
	return kind.V
}

func makeMeshErr(stage int, agent, kind, reason string) Value {
	return &EnumVal{
		TypeName: "Result",
		Variant:  "Err",
		Fields: map[string]Value{
			"error": &ObjectVal{
				TypeName: "MeshError",
				Fields: map[string]Value{
					"stage":  &IntVal{V: int64(stage)},
					"agent":  &StringVal{V: agent},
					"kind":   &StringVal{V: kind},
					"reason": &StringVal{V: reason},
				},
			},
		},
	}
}

func propagateAsMeshErr(stage int, agentName string, errVal Value) Value {
	ev, ok := errVal.(*EnumVal)
	if !ok {
		return makeMeshErr(stage, agentName, "mesh_internal", "stage produced non-Result error")
	}
	errObj, ok := ev.Fields["error"].(*ObjectVal)
	if !ok {
		return makeMeshErr(stage, agentName, "mesh_internal", "stage Err missing error field")
	}
	kind, _ := errObj.Fields["kind"].(*StringVal)
	reason, _ := errObj.Fields["message"].(*StringVal)
	if reason == nil || reason.V == "" {
		reason, _ = errObj.Fields["reason"].(*StringVal)
	}
	kindStr := ""
	reasonStr := ""
	if kind != nil {
		kindStr = kind.V
	}
	if reason != nil {
		reasonStr = reason.V
	}
	return makeMeshErr(stage, agentName, kindStr, reasonStr)
}

func meshTelemetry(meshName string, stageIdx, total int, agent, status string, elapsed time.Duration) {
	fmt.Fprintf(os.Stderr, "[mesh %s stage %d/%d %s] %s in %s\n",
		meshName, stageIdx+1, total, agent, status, elapsed)
}

func (interp *Interpreter) evalAgentChatRaw(ref *ActorRef, prompt string) Value {
	replyCh := make(chan Value, 1)
	ref.Mailbox <- ActorMessage{
		Method:  "chat",
		Args:    map[string]Value{"prompt": &StringVal{V: prompt}},
		ReplyCh: replyCh,
	}
	timeout := interp.effectiveChatTimeout(ref)
	select {
	case result := <-replyCh:
		if ev, isResult := result.(*EnumVal); isResult && ev.TypeName == "Result" {
			return ev
		}
		return makeOkResult(result)
	case <-time.After(timeout):
		return makeErrResult("chat_timeout", "agent chat exceeded "+timeout.String())
	}
}
