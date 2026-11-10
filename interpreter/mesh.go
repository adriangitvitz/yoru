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

// registerMesh exposes `<MeshName>.run(prompt)` in the interpreter's
// environment. Mirrors the Supervisor.new exposure pattern. Each call
// to .run freshly spawns the agents in the pipeline — no shared mesh
// state across runs.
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

// runMesh invokes each stage of the pipeline in order, feeding the
// prior stage's output (auto-stringified) as the next stage's chat
// prompt. Returns Result.Ok(<String>) on success or Result.Err with a
// MeshError ObjectVal carrying {stage, agent, kind, reason} on the
// first un-retryable failure.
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
		// (EvalProgram validation already confirmed agentDecl != nil)

		// Build the prompt for this stage from the prior output.
		// Auto-unwrap Degraded (circuit-breaker fallback) so downstream
		// agents see the inner reply, not the envelope. Serialize typed
		// <Agent>.Output as JSON.
		stagePrompt := meshStageInput(current)

		result := interp.runMeshStage(decl, i, agentName, agentDecl, stagePrompt, meshBudget)

		// runMeshStage returns either an Ok-result Value or a MeshError
		// wrapped in Result.Err. We distinguish by Variant.
		ev, ok := result.(*EnumVal)
		if ok && ev.Variant == "Err" {
			return result
		}
		if ok && ev.Variant == "Ok" {
			current = ev.Fields["value"]
			continue
		}
		// Any other shape is a runtime bug; surface as a mesh error.
		return makeMeshErr(i, agentName, "mesh_internal",
			"unexpected stage result shape: "+result.Type())
	}

	// Stringify final result at the mesh boundary so callers always
	// get a String (symmetric with inter-stage stringification).
	final := meshStageInput(current)
	return makeOkResult(&StringVal{V: final})
}

// runMeshStage invokes one stage's agent.chat with retry semantics.
// Returns either Result.Ok(<reply value>) or Result.Err(MeshError).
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

		// Fresh spawn per attempt. Cheap (one goroutine + 256-cap mailbox).
		refVal := interp.spawnAgentWithBudget(agentDecl, nil, meshBudget)
		ref, ok := refVal.(*ActorRef)
		if !ok {
			// spawn returned Result.Err (e.g. approval_on_tools_undeclared)
			return propagateAsMeshErr(stageIdx, agentName, refVal)
		}

		replyVal := interp.evalAgentChatRaw(ref, prompt)
		elapsed := interp.clock.Now().Sub(start)

		ev, isResult := replyVal.(*EnumVal)
		if !isResult {
			// .chat always wraps as Result; defense in depth.
			meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "ok", elapsed)
			return makeOkResult(replyVal)
		}

		if ev.Variant == "Ok" {
			meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "ok", elapsed)
			return ev
		}

		// Err — extract kind for retry-eligibility decision.
		kind := errKind(ev)
		meshTelemetry(decl.Name, stageIdx, len(decl.Pipeline), agentName, "err "+kind, elapsed)
		lastErr = ev

		if !shouldRetryMeshKind(kind) {
			// Policy decisions (approval_*, circuit_open) are NOT
			// transient — retrying would just re-trigger the same
			// human denial or breaker rejection.
			break
		}
		if attempt == maxAttempts {
			break
		}
		// Continue to next attempt.
	}

	return propagateAsMeshErr(stageIdx, agentName, lastErr)
}

// meshStageInput coerces a stage's output Value into the next stage's
// prompt String:
//
//   - Bare StringVal → .V verbatim.
//   - Degraded envelope (circuit fallback) → unwrap .reply, recurse.
//   - ObjectVal (typed Output) → JSON-serialize.
//   - Other types → Inspect() best-effort.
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
		// Typed Output — serialize to JSON for the next agent's prompt.
		g := yoruValueToGo(v)
		raw, err := json.Marshal(g)
		if err != nil {
			return v.Inspect()
		}
		return string(raw)
	}
	return v.Inspect()
}

// shouldRetryMeshKind decides whether a given Result.Err kind is
// transient enough to benefit from a mesh-level retry. Policy
// decisions (approval, circuit) are NEVER retried — they reflect
// deliberate user/breaker state and would just re-trigger the same
// denial.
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

// errKind extracts the `kind` field from a Result.Err's nested error
// ObjectVal. Returns "" if the shape is unexpected.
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

// makeMeshErr builds a Result.Err carrying a MeshError ObjectVal with
// the stage / agent / kind / reason fields so callers can pattern
// match on which stage failed and why.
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

// propagateAsMeshErr converts a Result.Err from an agent (or a
// spawn-time error) into a MeshError preserving the original kind +
// reason so users can still discriminate on `agent_error`,
// `approval_denied`, etc.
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
	// The canonical Error shape carries the explanation in "message";
	// read "reason" as a fallback for legacy shapes. (Found via the
	// agent-to-agent debugging showcase: max_turns exhaustion propagated
	// with an empty MeshError.reason because this read the wrong field.)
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

// meshTelemetry emits one line to stderr per stage transition,
// preserving the visible behavior of the hand-rolled multi_agent.yr
// pattern this feature replaces.
func meshTelemetry(meshName string, stageIdx, total int, agent, status string, elapsed time.Duration) {
	fmt.Fprintf(os.Stderr, "[mesh %s stage %d/%d %s] %s in %s\n",
		meshName, stageIdx+1, total, agent, status, elapsed)
}

// evalAgentChatRaw is a programmatic variant of evalAgentChat used by
// the mesh runtime. Sends a chat message with the given prompt string
// and waits up to ChatTimeout for the reply. Always returns a
// Result-shaped Value (Ok or Err).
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
