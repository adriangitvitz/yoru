package interpreter

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/tool"
)

// ChatTimeout bounds how long agent_ref.chat(prompt) will wait for the
// reasoning loop to produce a reply. Distinct from AskTimeout (5s) because
// LLM calls — especially multi-turn tool-use loops — routinely exceed
// actor-message latencies by an order of magnitude. Exposed as a var so
// production code or tests can tune it.
var ChatTimeout = 120 * time.Second

// SetLLMClient injects the LLMClient used by agents spawned by this
// interpreter. Tests use this with MockLLMClient; production wires in
// an AnthropicClient.
func (interp *Interpreter) SetLLMClient(client agent.LLMClient) {
	interp.llmClient = client
}

// evalAgentChat sends a Chat message to an agent ref and blocks until the
// agent replies. Bounded by AskTimeout to prevent runaway LLM calls.
func (interp *Interpreter) evalAgentChat(ref *ActorRef, callArgs []parser.CallArg) Value {
	if len(callArgs) == 0 {
		return makeErrResult("chat_bad_args", "chat() requires a prompt argument")
	}
	val := interp.evalExpression(callArgs[0].Value)
	prompt, ok := val.(*StringVal)
	if !ok {
		return makeErrResult("chat_bad_args", "chat() prompt must be a String")
	}

	replyCh := make(chan Value, 1)
	ref.Mailbox <- ActorMessage{
		Method:  "chat",
		Args:    map[string]Value{"prompt": prompt},
		ReplyCh: replyCh,
	}
	timeout := interp.effectiveChatTimeout(ref)
	select {
	case result := <-replyCh:
		// Wrap success in Result.Ok so .chat presents the same symmetric
		// shape as .ask (Tier 2.5). If the agent itself surfaced a
		// Result (e.g. agent_error, llm_not_configured) pass it through
		// without double-wrapping.
		if ev, isResult := result.(*EnumVal); isResult && ev.TypeName == "Result" {
			return ev
		}
		return makeOkResult(result)
	case <-time.After(timeout):
		return makeErrResult("chat_timeout", "agent chat exceeded "+timeout.String())
	}
}

// effectiveChatTimeout returns the per-spawn ChatTimeout. When the
// spawn target declares an approval block (Session 31), the timeout is
// bumped by approval.TimeoutMs so a chat blocked on approval doesn't
// hit ChatTimeout before the approval channel even finishes waiting.
// Agents without approval keep the package default (120s).
func (interp *Interpreter) effectiveChatTimeout(ref *ActorRef) time.Duration {
	base := ChatTimeout
	if decl, ok := interp.agentDecls[ref.Name]; ok && decl.Approval != nil {
		return base + time.Duration(decl.Approval.TimeoutMs)*time.Millisecond
	}
	return base
}

// spawnAgent starts a goroutine that runs the agent's reasoning loop in
// response to chat messages. Returns an ActorRef that the caller can
// invoke `.chat(prompt)` on. The unsupervised form has no crash callback;
// see spawnSupervisedAgent for the supervised variant.
func (interp *Interpreter) spawnAgent(decl *parser.AgentDecl) Value {
	return interp.spawnAgentWithCrash(decl, nil)
}

// spawnSupervisedAgent is the supervised variant: panics inside the agent's
// reasoning loop trigger the onCrash callback so a Supervisor can restart.
func (interp *Interpreter) spawnSupervisedAgent(decl *parser.AgentDecl, onCrash func(ref *ActorRef, reason string)) *ActorRef {
	v := interp.spawnAgentWithCrash(decl, onCrash)
	if ref, ok := v.(*ActorRef); ok {
		return ref
	}
	return nil
}

// spawnAgentWithCrash is the common implementation behind spawnAgent and
// spawnSupervisedAgent. Returns Result.Err if no LLM client is installed.
func (interp *Interpreter) spawnAgentWithCrash(decl *parser.AgentDecl, onCrash func(ref *ActorRef, reason string)) Value {
	return interp.spawnAgentWithBudget(decl, onCrash, nil)
}

func (interp *Interpreter) spawnAgentWithBudget(decl *parser.AgentDecl, onCrash func(ref *ActorRef, reason string), meshBudget *agent.Budget) Value {
	// Spawn-time validation: approval.on_tools must reference tools
	// the agent actually declared. Typos here would silently disable
	// the gate; surface immediately as a Result.Err. (Session 31)
	if decl.Approval != nil {
		declared := make(map[string]struct{}, len(decl.Tools))
		for _, t := range decl.Tools {
			declared[t] = struct{}{}
		}
		for _, t := range decl.Approval.OnTools {
			if _, ok := declared[t]; !ok {
				return makeErrResult("approval_on_tools_undeclared",
					"agent "+decl.Name+": approval on_tools references undeclared tool "+t)
			}
		}
	}

	if decl.Budget != nil && decl.Budget.USD > 0 {
		if _, _, ok := lookupPrice(decl.Model); !ok {
			return makeErrResult("budget_price_unknown", "no price for model '"+decl.Model+"' (set YORU_PRICES)")
		}
	}

	if interp.llmClient == nil {
		// No LLM client installed. Return a dead-config ActorRef whose
		// .chat() always replies Result.Err{llm_not_configured}. This lets
		// callers write `let g = spawn X(); g.chat(...)` uniformly and
		// only match on the chat result, without an outer match on spawn.
		return spawnDeadAgent(decl.Name)
	}

	base := interp.inheritingChild(interp.env)
	ag, flowCtx := base.buildAgentForDecl(decl)
	ag.Config.MeshBudget = meshBudget

	// Look up (or lazily create) the breaker for this declaration. State
	// is shared across every spawn of the same decl.
	var breaker *circuitBreaker
	if decl.Circuit != nil {
		breaker = interp.getOrCreateBreaker(decl)
	}

	mailbox := make(chan ActorMessage, 256)
	done := make(chan struct{})

	ref := &ActorRef{
		Name:    decl.Name,
		Mailbox: mailbox,
		Done:    done,
	}

	// Carry the output-schema metadata onto the ref so runAgent can wrap
	// the validated JSON reply as a typed <AgentName>.Output ObjectVal.
	go runAgent(ag, flowCtx, ref, mailbox, done, onCrash, decl.Name, decl.Outputs, breaker, base)
	return ref
}

// buildAgentForDecl materializes an agent.Agent from a declaration. Used
// by spawnAgentWithCrash (for the long-lived spawn loop) and by the
// breaker fallback path (for a synchronous depth-1 chat that bypasses
// the fallback's own breaker by construction).
func (interp *Interpreter) buildAgentForDecl(decl *parser.AgentDecl) (*agent.Agent, *agentFlowContext) {
	invoker := interp.agentToolInvoker(decl)
	flowCtx := &agentFlowContext{journalPath: invoker.instancePath()}
	// Build a tool registry from the agent's declared tool references.
	reg := tool.NewRegistry()
	for _, toolName := range decl.Tools {
		schema := interp.GetToolSchema(toolName)
		if schema == nil {
			continue
		}
		name := toolName // capture for closure
		_ = reg.Register(schema, func(args json.RawMessage) (string, error) {
			return flowCtx.invoke(invoker, name, args)
		})
	}

	// Convert AST tool refs to their schemas for the LLM request.
	toolSchemas := make([]*tool.ToolSchema, 0, len(decl.Tools))
	for _, toolName := range decl.Tools {
		if schema := interp.GetToolSchema(toolName); schema != nil {
			toolSchemas = append(toolSchemas, schema)
		}
	}

	// Translate the agent's output block (if any) into the JSON-schema
	// shape the loop validates against.
	var outputSchema *agent.OutputSchema
	if len(decl.Outputs) > 0 {
		props := make(map[string]agent.OutputProperty, len(decl.Outputs))
		var required []string
		for _, f := range decl.Outputs {
			prop := agent.OutputProperty{Type: yoruTypeToJSONType(f.TypeExpr)}
			if f.Annotation != nil && f.Annotation.Name == "doc" && len(f.Annotation.Args) > 0 {
				if sl, ok := f.Annotation.Args[0].(*parser.StringLiteral); ok {
					prop.Description = sl.Value
				}
			}
			props[f.Name] = prop
			required = append(required, f.Name)
		}
		outputSchema = &agent.OutputSchema{
			Type:       "object",
			Properties: props,
			Required:   required,
		}
	}

	declaredSet := make(map[string]struct{}, len(decl.Tools))
	for _, name := range decl.Tools {
		declaredSet[name] = struct{}{}
	}

	refresh := func() []*tool.ToolSchema {
		out := make([]*tool.ToolSchema, 0, len(decl.Tools))
		for _, name := range decl.Tools {
			if s := interp.GetToolSchema(name); s != nil {
				out = append(out, s)
			}
		}
		for name := range interp.toolDecls {
			if _, declared := declaredSet[name]; declared {
				continue
			}
			s := interp.GetToolSchema(name)
			if s == nil {
				continue
			}
			out = append(out, s)
			capturedName := name
			_ = reg.Register(s, func(args json.RawMessage) (string, error) {
				return flowCtx.invoke(invoker, capturedName, args)
			})
		}
		return out
	}

	cfg := agent.AgentConfig{
		Model:              decl.Model,
		System:             decl.System,
		Tools:              toolSchemas,
		MaxTurns:           decl.MaxTurns,
		MaxTokens:          decl.MaxTokens,
		Temperature:        decl.Temperature,
		OutputSchema:       outputSchema,
		RetryInvalidOutput: decl.RetryInvalidOutput,
		RefreshTools:       refresh,
		OnToolEvent: func(kind, toolName string) {
			switch kind {
			case "tool_call":
				interp.metricCounterInc("yoru_agent_tool_calls_total", "tool", toolName)
			case "tool_denied":
				interp.metricCounterInc("yoru_agent_tool_denials_total", "reason", "approval_denied")
			case "tool_error":
				interp.metricCounterInc("yoru_agent_tool_errors_total", "tool", toolName)
			}
		},
	}
	if decl.Approval != nil {
		cfg.ApprovalGate = interp.buildApprovalGateFor(decl, flowCtx)
	}
	if b := decl.Budget; b != nil {
		in, out, _ := lookupPrice(decl.Model)
		cfg.Budget = &agent.Budget{
			Tokens: b.Tokens, USD: b.USD, ToolCalls: b.ToolCalls,
			Wall: time.Duration(b.WallMs) * time.Millisecond, RepeatLimit: b.RepeatLimit,
			Scope: b.Scope, PriceInput: in, PriceOutput: out, Clock: interp.clock.Now,
		}
	}
	var client agent.LLMClient = interp.llmClient
	if interp.journal != nil {
		client = &journalingClient{inner: client, js: interp.journal, path: invoker.instancePath()}
	}
	ag := agent.NewAgent(cfg, client, reg)
	if os.Getenv("YORU_AGENT_DEBUG") != "" {
		ag.Debug = true
	}
	return ag, flowCtx
}

type agentFlowContext struct {
	labels      Label
	endorsed    string
	journalPath string
}

func (c *agentFlowContext) invoke(invoker *Interpreter, name string, args json.RawMessage) (string, error) {
	in := c.labels
	if c.endorsed == name {
		in = 0
		c.endorsed = ""
	}
	out, result, err := invoker.InvokeToolJSONLabelled(name, args, in)
	c.labels |= result
	return out, err
}

func (interp *Interpreter) agentToolInvoker(decl *parser.AgentDecl) *Interpreter {
	invoker := interp.inheritingChild(interp.env)
	invoker.agentName = decl.Name
	if interp.journal != nil {
		invoker.journalPath = interp.journal.spawnPath(interp.instancePath(), "agent", decl.Name)
	}
	if !interp.enforceManifest || len(decl.Effects) == 0 {
		return invoker
	}
	allowed, ok := interp.manifestEffects[decl.Name]
	if !ok {
		allowed = map[string]bool{}
	}
	invoker.constructScope = append(invoker.constructScope, constructFrame{kind: "agent", name: decl.Name, allowedEffects: allowed})
	return invoker
}

// buildApprovalGate constructs the ApprovalGate callback for an agent
// declaration that has an `approval { ... }` block. The gate races the
// configured channel's response against the approval timeout; on
// timeout it applies the declared on_timeout policy (deny | approve).
// Transport errors from the webhook channel are also treated as
// timeouts so the policy fires.
func (interp *Interpreter) buildApprovalGate(decl *parser.AgentDecl) func(req agent.ApprovalRequest) agent.ApprovalDecision {
	return interp.buildApprovalGateFor(decl, nil)
}

func (interp *Interpreter) buildApprovalGateFor(decl *parser.AgentDecl, flowCtx *agentFlowContext) func(req agent.ApprovalRequest) agent.ApprovalDecision {
	ap := decl.Approval
	gatedTools := make(map[string]struct{}, len(ap.OnTools))
	for _, t := range ap.OnTools {
		gatedTools[t] = struct{}{}
	}

	// Construct the channel adapter once per spawn.
	var ch approvalChannel
	switch ap.Channel {
	case "cli":
		ch = newCLIApprovalChannel(interp.approvalIOReader, interp.approvalIOWriter, interp.approvalCLIMu)
	case "program":
		ch = newProgramApprovalChannel(interp)
	case "webhook":
		ch = newWebhookApprovalChannel(ap.WebhookURL, time.Duration(ap.TimeoutMs)*time.Millisecond)
	}

	timeout := time.Duration(ap.TimeoutMs) * time.Millisecond
	policy := ap.OnTimeoutPolicy
	whenFn := ap.WhenFn

	return func(req agent.ApprovalRequest) agent.ApprovalDecision {
		if flowCtx != nil {
			flowCtx.endorsed = ""
			req.Labels = flowCtx.labels.Names()
		}
		// Tool not in on_tools → skip the gate entirely.
		if _, gated := gatedTools[req.ToolName]; !gated {
			return agent.ApprovalDecision{Allow: true}
		}

		// Optional predicate. If present and returns false → skip gate.
		// Non-Bool return → deny with reason (matches with_capability
		// runtime arg-validation pattern).
		if whenFn != nil {
			argsVal := jsonRawToValue(req.Args)
			pred := interp.evalExpression(whenFn)
			fn, ok := pred.(*FunctionVal)
			if !ok {
				return agent.ApprovalDecision{Allow: false, Reason: "approval_predicate_not_function"}
			}
			child := interp.cloneForChild(NewEnclosedEnvironment(fn.Env))
			if len(fn.Params) > 0 {
				child.env.Set(fn.Params[0].Name, argsVal)
			}
			result := child.evalBlock(fn.Body)
			if rs, ok := result.(*ReturnSignal); ok {
				result = rs.Value
			}
			b, isBool := result.(*BoolVal)
			if !isBool {
				return agent.ApprovalDecision{Allow: false, Reason: "approval_predicate_non_bool"}
			}
			if !b.V {
				return agent.ApprovalDecision{Allow: true}
			}
		}

		if ch == nil {
			return interp.recordApproval(decl.Name, req.ToolName,
				agent.ApprovalDecision{Allow: false, Reason: "approval_channel_not_configured"}, false)
		}

		ask := func() (agent.ApprovalDecision, bool) {
			resultCh := make(chan agent.ApprovalDecision, 1)
			go func() {
				resultCh <- ch.request(req)
			}()
			select {
			case d := <-resultCh:
				if !d.Allow && strings.HasPrefix(d.Reason, "approval_transport_error") {
					return applyTimeoutPolicy(policy, d.Reason), false
				}
				return d, true
			case <-interp.clock.After(timeout):
				return applyTimeoutPolicy(policy, "approval_timeout"), false
			}
		}
		path := ""
		if flowCtx != nil {
			path = flowCtx.journalPath
		}
		d, human, replayed := interp.journaledApproval(path, ask)
		d = interp.recordApprovalEntry(decl.Name, req.ToolName, d, !human, replayed)
		if human && d.Allow && flowCtx != nil {
			flowCtx.endorsed = req.ToolName
		}
		return d
	}
}

// recordApproval appends the outcome of a human-in-the-loop approval gate to
// the audit trail (Item 4) and returns the decision unchanged. Only real
// approval decisions reach here — predicate-skipped and non-gated tools
// return earlier without a recorded outcome.
func (interp *Interpreter) recordApproval(agentName, toolName string, d agent.ApprovalDecision, timedOut bool) agent.ApprovalDecision {
	return interp.recordApprovalEntry(agentName, toolName, d, timedOut, false)
}

func (interp *Interpreter) recordApprovalEntry(agentName, toolName string, d agent.ApprovalDecision, timedOut, replayed bool) agent.ApprovalDecision {
	if interp.auditTrail == nil {
		return d
	}
	outcome := audit.ApprovalApproved
	decision := audit.Allowed
	switch {
	case timedOut:
		outcome = audit.ApprovalTimedOut
	case !d.Allow:
		outcome = audit.ApprovalDenied
	}
	if !d.Allow {
		decision = audit.Denied
	}
	interp.appendTrail(audit.Entry{
		Tool:     toolName,
		Decision: decision,
		Approval: outcome,
		Replayed: replayed,
		Context:  audit.Context{Agent: agentName, GrantedCaps: append([]string(nil), interp.capabilityStack...)},
	})
	return d
}

func applyTimeoutPolicy(policy, reason string) agent.ApprovalDecision {
	if policy == "approve" {
		return agent.ApprovalDecision{Allow: true, Reason: "auto-approved: " + reason}
	}
	return agent.ApprovalDecision{Allow: false, Reason: reason}
}

// getOrCreateBreaker returns the breaker for decl, lazily constructing
// it on first request. Safe for concurrent spawn calls.
func (interp *Interpreter) getOrCreateBreaker(decl *parser.AgentDecl) *circuitBreaker {
	interp.circuitMu.Lock()
	defer interp.circuitMu.Unlock()
	if b, ok := interp.circuitBreakers[decl]; ok {
		return b
	}
	cfg := breakerCfg{
		threshold:      decl.Circuit.Threshold,
		cooldown:       time.Duration(decl.Circuit.CooldownMs) * time.Millisecond,
		fallbackAgent:  decl.Circuit.FallbackAgent,
		fallbackCached: decl.Circuit.FallbackCached,
	}
	b := newCircuitBreaker(cfg, interp.clock)
	interp.installBreakerEmitter(b, decl.Name)
	interp.circuitBreakers[decl] = b
	return b
}

// yoruTypeToJSONType maps a Yoru type expression to a JSON Schema type
// string. Best-effort — falls back to "string" for unknown shapes since
// the LLM treats descriptions as primary signal anyway.
func yoruTypeToJSONType(yoruType string) string {
	switch yoruType {
	case "Int":
		return "integer"
	case "Float":
		return "number"
	case "Bool":
		return "boolean"
	case "String":
		return "string"
	}
	return "string"
}

// spawnDeadAgent returns an ActorRef whose goroutine replies with
// Result.Err{llm_not_configured} to every chat message. The mailbox stays
// open until the interpreter is torn down, mirroring a normal agent's
// lifecycle. This is the fallback when SetLLMClient hasn't been called.
func spawnDeadAgent(name string) *ActorRef {
	mailbox := make(chan ActorMessage, 64)
	done := make(chan struct{})
	ref := &ActorRef{Name: name, Mailbox: mailbox, Done: done}

	go func() {
		defer close(done)
		for msg := range mailbox {
			if msg.ReplyCh == nil {
				continue
			}
			msg.ReplyCh <- makeErrResult("llm_not_configured",
				"no LLM client configured: set OPENROUTER_API_KEY or ANTHROPIC_API_KEY (embedders: Interpreter.SetLLMClient)")
		}
	}()

	return ref
}

// runAgent is the goroutine driving an agent. It pulls chat messages off
// the mailbox, runs the LLM loop, and replies via the message's ReplyCh.
// The mailbox is ActorMessage (same as actors); we encode chat by setting
// Method="chat" and using Args["prompt"] for the user text.
//
// Panics during Run() (e.g. an unexpected tool crash) are recovered so the
// supervisor — when one is attached via onCrash — can decide whether to
// restart. Without a supervisor the goroutine exits cleanly on panic.
//
// When breaker != nil, every chat is wrapped in an Acquire / Release pair
// so the orchestrator can short-circuit calls when the agent has been
// failing repeatedly. The Release lives both on the success path and in
// the deferred recover so a tool panic still counts as a failure.
func runAgent(
	ag *agent.Agent,
	flowCtx *agentFlowContext,
	ref *ActorRef,
	mailbox chan ActorMessage,
	done chan struct{},
	onCrash func(*ActorRef, string),
	agentName string,
	outputs []parser.Field,
	breaker *circuitBreaker,
	interp *Interpreter,
) {
	// inflight tracks an Acquire token that hasn't been Released yet.
	// The defer reads it so a mid-call panic still records a failure
	// against the breaker.
	var inflight struct {
		held    bool
		isProbe bool
	}
	releaseFailure := func() {
		if breaker != nil && inflight.held {
			breaker.release(inflight.isProbe, false)
			inflight.held = false
		}
	}

	var pending chan Value
	defer func() {
		r := recover()
		releaseFailure() // panic counts as a failure
		if r != nil && pending != nil {
			select {
			case pending <- makeErrResult("agent_crashed", fmt.Sprintf("%v", r)):
			default:
			}
		}
		close(done)
		if r != nil && onCrash != nil {
			go onCrash(ref, fmt.Sprintf("%v", r))
		}
	}()

	for msg := range mailbox {
		if msg.Method != "chat" || msg.ReplyCh == nil {
			continue
		}
		pending = msg.ReplyCh
		prompt, _ := msg.Args["prompt"].(*StringVal)
		var promptStr string
		var promptLabels Label
		if prompt != nil {
			promptStr = prompt.V
			promptLabels = labelsOf(prompt)
		}
		flowCtx.labels = promptLabels

		// Breaker check: if open (or probe in flight), short-circuit or
		// degrade to fallback before touching the LLM.
		if breaker != nil {
			decision := breaker.acquire()
			switch decision.kind {
			case bdReject:
				msg.ReplyCh <- makeErrResult("circuit_open",
					"agent "+agentName+" circuit is open")
				continue
			case bdCached:
				msg.ReplyCh <- makeDegradedValue(&StringVal{V: decision.cached}, agentName)
				continue
			case bdFallback:
				fbDecl, ok := interp.agentDecls[decision.fallback]
				if !ok {
					msg.ReplyCh <- makeErrResult("circuit_open",
						"agent "+agentName+" circuit open; fallback "+decision.fallback+" not declared")
					continue
				}
				// Run fallback synchronously — depth-1 cap is by construction
				// (we bypass the fallback's own breaker / actor machinery).
				fbAgent, fbCtx := interp.buildAgentForDecl(fbDecl)
				fbCtx.labels = promptLabels
				fbReply, fbErr := fbAgent.Run(promptStr)
				if fbErr != nil {
					msg.ReplyCh <- makeErrResult("circuit_open",
						"agent "+agentName+" circuit open; fallback "+decision.fallback+" also failed: "+fbErr.Error())
					continue
				}
				var fbVal Value = &StringVal{V: fbReply}
				if len(fbDecl.Outputs) > 0 {
					if obj, parseErr := jsonToOutputObject(fbReply, fbDecl.Name, fbDecl.Outputs); parseErr == nil {
						fbVal = obj
					}
				}
				msg.ReplyCh <- makeDegradedValue(deepLabel(fbVal, fbCtx.labels), agentName)
				continue
			case bdProceed:
				inflight.held = true
				inflight.isProbe = decision.isProbe
			}
		}

		reply, err := ag.Run(promptStr)
		if handled := interp.budgetOutcome(err, agentName, promptStr, promptLabels); handled != nil {
			releaseFailure()
			msg.ReplyCh <- handled
			continue
		}
		if err != nil {
			// agent_output_invalid surfaces with its own kind so callers can
			// distinguish "agent didn't conform to the schema" from generic
			// agent_error (LLM failure, max-turns exhausted, etc.).
			releaseFailure()
			if strings.Contains(err.Error(), "agent_output_invalid") {
				msg.ReplyCh <- makeErrResult("agent_output_invalid", err.Error())
			} else {
				msg.ReplyCh <- makeErrResult("agent_error", err.Error())
			}
			continue
		}

		// Successful call → record success against the breaker before
		// returning the reply.
		if breaker != nil && inflight.held {
			breaker.release(inflight.isProbe, true)
			inflight.held = false
		}

		// With an output block declared, the validated JSON reply gets
		// re-tagged as <AgentName>.Output so handlers see a typed value.
		// Without one, the bare text is returned (existing behavior).
		if len(outputs) > 0 {
			obj, parseErr := jsonToOutputObject(reply, agentName, outputs)
			if parseErr != nil {
				msg.ReplyCh <- makeErrResult("agent_output_invalid",
					"agent reply could not be re-tagged as "+agentName+".Output: "+parseErr.Error())
				continue
			}
			msg.ReplyCh <- deepLabel(obj, flowCtx.labels)
			continue
		}
		msg.ReplyCh <- withLabels(&StringVal{V: reply}, flowCtx.labels)
	}
}

// makeDegradedValue wraps a successful fallback reply in a Degraded
// ObjectVal so callers can detect they're on the safe path via the
// `degraded(value)` builtin. fromAgent is the *primary* agent name —
// the one whose breaker was open.
func makeDegradedValue(reply Value, fromAgent string) Value {
	return makeOkResult(&ObjectVal{
		TypeName: "Degraded",
		Fields: map[string]Value{
			"reply":         reply,
			"degraded":      &BoolVal{V: true},
			"fallback_from": &StringVal{V: fromAgent},
		},
	})
}

// jsonToOutputObject parses validated agent JSON into a typed ObjectVal
// (TypeName = "<AgentName>.Output") so handlers can `r.field` directly
// without a JSON.decode dance. Fields not declared in the output block
// are still carried through — the validator enforced required ones,
// extras are best-effort metadata.
func jsonToOutputObject(jsonText, agentName string, outputs []parser.Field) (*ObjectVal, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(jsonText), &raw); err != nil {
		return nil, err
	}
	fields := make(map[string]Value, len(raw))
	for k, v := range raw {
		fields[k] = jsonValueToYoruValue(v)
	}
	return &ObjectVal{TypeName: agentName + ".Output", Fields: fields}, nil
}

// jsonValueToYoruValue maps a parsed JSON value into the closest Yoru Value.
func jsonValueToYoruValue(v any) Value {
	switch x := v.(type) {
	case string:
		return &StringVal{V: x}
	case float64:
		if x == float64(int64(x)) {
			return &IntVal{V: int64(x)}
		}
		return &FloatVal{V: x}
	case bool:
		return &BoolVal{V: x}
	case nil:
		return &NilVal{}
	case []any:
		elems := make([]Value, len(x))
		for i, e := range x {
			elems[i] = jsonValueToYoruValue(e)
		}
		return &ListVal{Elements: elems}
	case map[string]any:
		f := make(map[string]Value, len(x))
		for k, v := range x {
			f[k] = jsonValueToYoruValue(v)
		}
		return &ObjectVal{TypeName: "Object", Fields: f}
	}
	return &NilVal{}
}

func lookupPrice(model string) (float64, float64, bool) {
	path := os.Getenv("YORU_PRICES")
	if path == "" {
		return 0, 0, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	var table map[string]struct {
		InputPerMTok  float64 `json:"input_per_mtok"`
		OutputPerMTok float64 `json:"output_per_mtok"`
	}
	if json.Unmarshal(raw, &table) != nil {
		return 0, 0, false
	}
	p, ok := table[model]
	if !ok {
		return 0, 0, false
	}
	return p.InputPerMTok / 1e6, p.OutputPerMTok / 1e6, true
}

func (interp *Interpreter) budgetOutcome(err error, agentName, prompt string, promptLabels Label) Value {
	var loop *agent.LoopDetectedError
	if errors.As(err, &loop) {
		interp.metricCounterInc("yoru_agent_budget_exceeded_total", "dimension", "repeat")
		interp.recordBudget(agentName, "repeat "+loop.Tool)
		return makeErrResultWithFields("loop_detected", loop.Error(),
			errField{"tool", &StringVal{V: loop.Tool}}, errField{"count", &IntVal{V: int64(loop.Count)}})
	}
	var be *agent.BudgetExceededError
	if !errors.As(err, &be) {
		return nil
	}
	interp.metricCounterInc("yoru_agent_budget_exceeded_total", "dimension", be.Dimension)
	interp.recordBudget(agentName, be.Dimension+" "+formatSpent(be))
	if decl, ok := interp.agentDecls[agentName]; ok && decl.Budget != nil && decl.Budget.FallbackAgent != "" {
		if fbDecl, ok := interp.agentDecls[decl.Budget.FallbackAgent]; ok {
			fbAgent, fbCtx := interp.buildAgentForDecl(fbDecl)
			fbCtx.labels = promptLabels
			if fbReply, fbErr := fbAgent.Run(prompt); fbErr == nil {
				return makeDegradedValue(withLabels(&StringVal{V: fbReply}, fbCtx.labels), agentName)
			}
		}
	}
	return makeErrResultWithFields("budget_exceeded", be.Error(),
		errField{"dimension", &StringVal{V: be.Dimension}},
		errField{"limit", &FloatVal{V: be.Limit}},
		errField{"spent", &FloatVal{V: be.Spent}})
}

func formatSpent(be *agent.BudgetExceededError) string {
	msg := be.Error()
	return strings.TrimPrefix(msg, "budget exceeded: "+be.Dimension+" spent ")
}

func (interp *Interpreter) recordBudget(agentName, detail string) {
	if interp.auditTrail == nil {
		return
	}
	interp.appendTrail(audit.Entry{
		Tool:     agentName,
		Decision: audit.Denied,
		Budget:   detail,
		Context:  audit.Context{Agent: agentName},
	})
}
