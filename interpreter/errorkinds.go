package interpreter

// ErrorKind is one entry in the agent-bridge error-kind registry — the
// single source of truth for the documented taxonomy (agent-observability,
// D5 / spec error-context-and-docs). The book's debugging chapter table is
// kept in sync with this registry.
type ErrorKind struct {
	// Kind is the exact string Yoru code matches on (e.kind).
	Kind string
	// Site is where the kind is produced.
	Site string
	// RetryableByMesh reports whether mesh .retry(max: N) retries a stage
	// that fails with this kind. Policy kinds (approvals, breaker state,
	// missing config) are never retried.
	RetryableByMesh bool
	// Description is the one-line developer-facing explanation.
	Description string
}

var AgentBridgeErrorKinds = []ErrorKind{
	{"agent_crashed", "agent_bridge.runAgent (recovered panic)", true,
		"The agent goroutine panicked mid-chat, e.g. a tool hard-faulted on a manifest ceiling violation; the pending chat gets this instead of waiting for chat_timeout."},
	{"agent_error", "agent_bridge.runAgent (ag.Run failure)", true,
		"Generic agent failure: LLM transport error, max_turns exhausted, provider 4xx/5xx."},
	{"agent_output_invalid", "agent_bridge.runAgent (schema validation)", false,
		"The agent's reply did not match its declared output { ... } schema after retries exhausted."},
	{"approval_channel_not_configured", "agent_bridge.buildApprovalGate", false,
		"An approval { channel: .program } gate found no handler registered via set_approval_handler(fn)."},
	{"approval_on_tools_undeclared", "spawnAgent validation", false,
		"approval { on_tools: [...] } names a tool the agent does not declare."},
	{"approval_predicate_non_bool", "agent_bridge.buildApprovalGate", false,
		"The approval when: fn returned a non-Bool value."},
	{"approval_predicate_not_function", "agent_bridge.buildApprovalGate", false,
		"The approval when: field is not a function."},
	{"budget_exceeded", "agent_bridge.runAgent (agent budget)", false,
		"An agent's budget { } cap (tokens, usd, tool_calls or wall) was crossed; the chat ended. Fields: dimension, limit, spent."},
	{"budget_price_unknown", "spawnAgent validation", false,
		"An agent declares budget { usd: ... } but YORU_PRICES has no price for its model."},
	{"capability_bad_args", "interpreter.with_capability", false,
		"with_capability(name, fn) called with wrong argument count or types."},
	{"capability_denied", "interpreter.checkToolCapability", false,
		"A tool's declared permission capability was not granted via with_capability at the call site."},
	{"capability_undeclared", "interpreter.with_capability", false,
		"with_capability named a capability with no `capability <Name> { ... }` declaration (fail closed)."},
	{"chat_bad_args", "agent_bridge chat dispatch", false,
		"agent.chat(...) received malformed arguments."},
	{"chat_timeout", "agent_bridge chat dispatch", false,
		"The agent did not finish within the configured chat timeout."},
	{"circuit_open", "agent_bridge.runAgent (breaker reject/fallback failure)", false,
		"The agent's circuit breaker is open and no fallback produced a reply."},
	{"flow_denied", "interpreter.checkSink (effect sink in a governed construct)", false,
		"An untrusted value reached a write/egress sink, or a private value reached an egress sink, inside a governed construct; the provider was not called."},
	{"label_reason_required", "interpreter.labelProvider (Label.endorse / Label.declassify)", false,
		"Label.endorse or Label.declassify was called without a non-empty String reason; the label was not removed."},
	{"llm_not_configured", "spawnDeadAgent", false,
		"No LLM client installed: set OPENROUTER_API_KEY or ANTHROPIC_API_KEY (embedders: Interpreter.SetLLMClient)."},
	{"loop_detected", "agent_bridge.runAgent (agent budget repeat_limit)", false,
		"The same tool was requested with identical arguments repeat_limit times in one chat; the repeated call did not run."},
	{"mcp_import_failed", "interpreter/mcp_import.go (connect)", false,
		"An mcp_import server could not be started, reached, initialized or listed; no tool from it is exposed."},
	{"mcp_tool_error", "interpreter/mcp_import.go (invokeImported)", true,
		"An imported MCP tool returned isError: true; the message is the server's text."},
	{"mcp_tool_missing", "interpreter/mcp_import.go (connect)", false,
		"A tool declared in mcp_import is not advertised by the server; the whole server is refused."},
	{"mcp_tool_pin_mismatch", "interpreter/mcp_import.go (connect)", false,
		"A declared tool's name, description or input schema no longer matches its pin; the whole server is refused (review with yoru mcp lock --update)."},
	{"mcp_tool_unpinned", "interpreter/mcp_import.go (connect)", false,
		"A declared tool has no pin in yoru.mcp.lock or the signed manifest; run yoru mcp lock."},
	{"mesh_bad_args", "interpreter/mesh.go", false,
		"<Mesh>.run called with wrong arguments."},
	{"mesh_internal", "interpreter/mesh.go", true,
		"A mesh stage failed for a reason not classified as policy; eligible for retry."},
}

// ErrorKindLookup finds a registry entry by kind string.
func ErrorKindLookup(kind string) (ErrorKind, bool) {
	for _, k := range AgentBridgeErrorKinds {
		if k.Kind == kind {
			return k, true
		}
	}
	return ErrorKind{}, false
}
