# Debugging agents

Yoru's thesis is *decision-level audit + governance enforced by the
substrate*. This chapter is the practical companion: every knob that shows
you **what an agent actually did**, where a failure happened, and under
what authority it ran.

All debug surface is opt-in via environment variables or the `yoru audit`
subcommand — a production binary with none of them set behaves identically
to one without this chapter.

## The debug environment variables

| Variable | Effect |
|---|---|
| `YORU_AGENT_DEBUG=1` | Per-turn token usage and per-tool-call traces (truncated to 200 chars) on stderr. |
| `YORU_LLM_DEBUG=<file\|stderr>` | **Full wire dump**: every LLM request and response body as JSONL — system prompt, messages, tool definitions, the model's raw reply, usage. |
| `YORU_MCP_DEBUG=1` | Logs every outbound JSON-RPC frame (`[mcp >]`) when running as an MCP server. |
| `YORU_AUDIT=<id>` | Records a hash-chained governance trail for the run (`1`/`true` → correlation id `cli`). |
| `YORU_AUDIT_FILE=<path>` | Streams the trail to a file as JSONL (fsync per entry — a crashed run keeps its trail). An existing trail is continued, so runs that share the file form one chain. Without it, a summary goes to stderr at exit. |

### LLM wire dump

`YORU_LLM_DEBUG` is the answer to "what did the model actually see and
say?" — the hardest class of agent bug (bad prompt, wrong schema, tool
misfire):

```console
$ YORU_LLM_DEBUG=/tmp/wire.jsonl yoru run agent_script.yr
$ jq -r 'select(.direction=="request") | .payload.messages[-1].content' /tmp/wire.jsonl
```

Each line is `{"ts": ..., "direction": "request"|"response", "payload": {...}}`
with the exact bytes sent to (and received from) the provider, including
tool definitions and `tool_use` blocks. **Warning:** wire dumps contain the
full prompts — point the path at a location you control and delete when
done.

### Agent debug traces

`YORU_AGENT_DEBUG=1` is the lighter-weight view: one line per turn (token
usage) and per tool call (name, truncated input, truncated result):

```text
[agent] turn=1 in=275 out=13 cumulative_in=275 cumulative_out=45
[agent] tool=GetWeather input={"city":"Tokyo"}
[agent] result(isError=false)=sunny, 22C
```

Mesh pipelines always emit per-stage telemetry (`[mesh <name> stage i/N
<agent>] ok|err <kind> in <dur>`); a circuit breaker emits
`[breaker] <agent> closed→open` on every state transition.

## Runtime error locations

A runtime panic renders `file:line:col` with the offending source line and
one line of context:

```text
script.yr:3:1: runtime error: cannot apply '+=' to Int and Bool
    2 | let y = 2
  > 3 | y += true
```

The exit code is 3. When no position is known the historical
`file: value` form is printed.

## The audit trail and `yoru audit`

Enable with `YORU_AUDIT` (value becomes the correlation id) and
`YORU_AUDIT_FILE` to persist:

```console
$ YORU_AUDIT=req-42 YORU_AUDIT_FILE=trail.jsonl yoru run app.yr
$ yoru audit verify trail.jsonl
audit trail trail.jsonl: 2 entries, chain intact
$ yoru audit show trail.jsonl
seq=0 ts=2026-08-21T05:28:28Z tool=ReadPHI decision=denied denied_capability=phi_read agent=cli
seq=1 ts=2026-08-21T05:28:28Z tool=ReadPHI decision=allowed agent=cli
```

- `verify` re-walks the SHA-256 hash chain of a persisted trail (JSONL or
  the legacy JSON-array format) and exits non-zero naming the first broken
  sequence number when any entry was tampered with.
- `show` renders one readable line per entry.
- Entries record **what happened and under what authority** — never why
  the model chose it. Model interpretability is out of scope by design.
- Because entries are fsynced as they are recorded, a killed run leaves a
  verifiable trail up to its last governed action.
- Runs that point `YORU_AUDIT_FILE` at an existing trail continue its
  chain instead of truncating it. The run refuses to start (exit 1) when
  the file holds a broken chain or a legacy JSON-array trail, rather than
  extending a record that can no longer be verified.

See [Governance runtime](./governance.md) for the full entry schema and
threat model.

## Metric counters

With the `Metric` provider installed (it is, by default), the agent runtime
increments counters you can scrape at the service `/metrics` endpoint:

| Counter | Labels | Meaning |
|---|---|---|
| `yoru_agent_tool_calls_total` | `tool` | Tool invocations (direct `.run` and agent-driven). |
| `yoru_agent_tool_denials_total` | `reason` | Capability denials (`capability_denied`) and approval denials (`approval_denied`). |
| `yoru_agent_tool_errors_total` | `tool` | Agent-loop tool invocations that failed. |
| `yoru_agent_breaker_trips_total` | `agent` | closed→open circuit-breaker transitions. |

Emission is best-effort: without a Metric provider nothing changes, and
metric failures never break an agent run.

## Error kinds taxonomy

Agent errors surface as `Result.Err` with an `Error` object carrying
`kind` and `message` — plus optional context fields (`turns` on
agent-loop failures). The registry below is the source of truth
(`interpreter/errorkinds.go`); the mesh retry policy consumes the same
retryability column.

| Kind | Produced by | Mesh-retryable? | Meaning |
|---|---|---|---|
| `agent_error` | `runAgent` (Run failure) | yes | LLM transport error, max_turns exhausted, provider 4xx/5xx. |
| `agent_output_invalid` | schema validation | no | Reply didn't match `output { ... }` after retries. |
| `approval_channel_not_configured` | approval gate | no | `.program` channel with no `set_approval_handler` registered. |
| `approval_on_tools_undeclared` | spawn validation | no | `approval { on_tools }` names an undeclared tool. |
| `approval_predicate_non_bool` | approval gate | no | `when:` fn returned a non-Bool. |
| `approval_predicate_not_function` | approval gate | no | `when:` is not a function. |
| `capability_bad_args` | `with_capability` | no | Wrong argument count/types. |
| `capability_denied` | capability gate | no | Required permission capability not granted at the call site. |
| `capability_undeclared` | `with_capability` | no | Grant named no `capability` declaration (fail closed). |
| `circuit_open` | breaker reject | no | Breaker open, no fallback reply. |
| `chat_bad_args` | chat dispatch | no | Malformed `chat(...)` arguments. |
| `chat_timeout` | chat dispatch | no | Agent exceeded the chat timeout. |
| `llm_not_configured` | dead agent | no | No LLM client: set `OPENROUTER_API_KEY` / `ANTHROPIC_API_KEY`. |
| `mcp_import_failed` | `mcp_import` connect | no | The server could not be started, reached, initialized or listed. |
| `mcp_tool_error` | imported tool call | yes | The remote tool returned `isError: true`. |
| `mcp_tool_missing` | `mcp_import` connect | no | A declared tool is not advertised by the server; the whole server is refused. |
| `mcp_tool_pin_mismatch` | `mcp_import` connect | no | A declared tool changed since `yoru mcp lock`; the whole server is refused. |
| `mcp_tool_unpinned` | `mcp_import` connect | no | A declared tool has no pin; run `yoru mcp lock`. |
| `mesh_bad_args` | mesh | no | `<Mesh>.run` called with wrong arguments. |
| `mesh_internal` | mesh | yes | Unclassified stage failure; retryable. |

## A runnable showcase

`examples/showcase/debugging_flaky_agent.yr` is a self-contained demo of
everything on this page: an agent whose tool call is capability-denied,
run with all debug knobs on, matching on `Err` and printing a
kind-specific fix. Its header comment contains the exact command lines —
run it, then `yoru audit verify/show` and `jq` the wire dump.

## A worked debugging session

Symptom: an agent returns `Result.Err` and you don't know why.

1. **Re-run with traces on:**
   `YORU_AGENT_DEBUG=1 YORU_LLM_DEBUG=/tmp/wire.jsonl yoru run app.yr`
2. **Match the kind** in your Yoru code (`match r { Err(e) => println(e.kind) }`)
   and look it up in the taxonomy above — `capability_denied` means the
   call site needs `with_capability`; `circuit_open` means the breaker
   tripped (watch for `[breaker]` lines).
3. **Read the wire dump** to see exactly what the model received and
   answered — `jq '.direction' /tmp/wire.jsonl | uniq -c` shows the turn
   structure; the last response payload shows the model's actual output.
4. **Check authority:** re-run with `YORU_AUDIT=1 YORU_AUDIT_FILE=t.jsonl`,
   then `yoru audit show t.jsonl` — every allow/deny decision with the
   capabilities that were granted, and `yoru audit verify t.jsonl` proves
   the record wasn't altered.
5. **Check load:** if a service hosts the agent, `curl localhost:<port>/metrics`
   shows call/denial/trip counters for the whole run.
