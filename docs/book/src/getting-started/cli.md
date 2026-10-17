# The `yoru` CLI

Everything you do during development goes through one binary.

| Command | What it does |
|---------|--------------|
| `yoru run <file.yr> [args...]` | Lex, parse, type-check, evaluate. Auto-starts `service` declarations and auto-calls `fn main()`. Trailing args are exposed via the `args()` builtin. |
| `yoru check <file.yr>` | Lex, parse, type-check only. No evaluation. Fast feedback during editing. |
| `yoru fmt <file.yr>` | Format a source file in place. |
| `yoru repl` | Interactive read-eval-print loop. Useful for poking at expressions. |
| `yoru build --target mcp  --output <path> <file.yr>` | Standalone MCP server binary speaking JSON-RPC 2.0 on stdio. |
| `yoru build --target http --output <path> <file.yr>` | Standalone HTTP service binary. |
| `yoru build --target cli  --output <path> <file.yr>` | Standalone CLI binary. Forwards its own `os.Args[1:]` into `args()` and mirrors the LLM-client env-var selection. |
| `yoru eval <file\|dir> [--json <file>] [--junit <file>]` | Run `eval` declarations and report pass rates. See [Evals](../agents/evals.md). |
| `yoru journal <verify\|show> <file>` | Check or list an effect journal. See [Durable execution](../governance/durable-execution.md). |
| `yoru audit <verify\|show> <file>` | Check the hash chain of a governance trail, or list its decisions. See [Debugging agents](../agents/debugging.md). |
| `yoru mcp lock [--update] <file.yr>` | Pin the tools of every `mcp_import` into `yoru.mcp.lock`; `--update` shows a diff and re-pins. See [Importing MCP tools](../agents/mcp-import.md). |
| `yoru version` | Print the version. |

> The build subcommand takes `--target <mcp|http|cli>` and `--output <path>`.
> The short `-o` flag is **not** recognised — using it silently writes
> the binary to the default location (`./<basename>`) in the current
> working directory. Always use `--output`.

## Environment variables

| Variable | Effect |
|----------|--------|
| `OPENROUTER_API_KEY` | LLM client uses OpenRouter. Takes precedence. |
| `ANTHROPIC_API_KEY` | LLM client uses Anthropic directly, when `OPENROUTER_API_KEY` is unset. |
| `DB_URL` | Selects the `DB` driver (`sqlite://<path>`, `postgres://...` or `postgresql://...`). A broken URL fails loudly instead of falling back to the in-memory mock. |
| `YORU_AUDIT` | Records a hash-chained governance trail; the value is the correlation id (`1` or `true` mean `cli`). |
| `YORU_AUDIT_FILE` | Streams the trail to a JSONL file. An existing trail is continued, not truncated. |
| `YORU_JOURNAL` | Records every effect result and LLM completion to a journal file. |
| `YORU_REPLAY` | Replays a journal, then resumes live and keeps appending to it. |
| `YORU_PRICES` | JSON file with per-model prices, required by `budget { usd: ... }`. |
| `YORU_SIGNING_KEY` | Hex 32-byte Ed25519 seed that `yoru build` uses to sign the governance manifest. Without it, each build uses an ephemeral key. |
| `YORU_LLM_DEBUG` | Dumps every LLM request and response as JSONL to a file or `stderr`. |
| `YORU_AGENT_DEBUG` | Per-turn token usage and tool-call traces on stderr. |
| `YORU_MCP_DEBUG` | Logs every outbound JSON-RPC frame when running as an MCP server. |
| `YORU_MOD_PATH` | Path to a Yoru source checkout, used by `yoru build` when the binary is installed outside the repository. |

Every variable is read by `yoru run` and by built binaries alike, except
`YORU_SIGNING_KEY` and `YORU_MOD_PATH`, which only `yoru build` reads.

## Patterns you will repeat

### Tight inner loop while writing code

```sh
yoru check src/main.yr   # fails fast on type/effect errors
yoru run   src/main.yr   # runs it
```

### Format on save

If your editor doesn't already run `yoru fmt` on save, do it manually:

```sh
yoru fmt src/main.yr
```

### Build an MCP server to plug into Claude Desktop

```sh
yoru build --target mcp --output ./bin/research-mcp examples/realworld/research_mcp.yr
```

Then point `claude_desktop_config.json` at the resulting binary:

```json
{
  "mcpServers": {
    "research": {
      "command": "/absolute/path/to/research-mcp"
    }
  }
}
```

See [MCP servers](../agents/mcp-servers.md) for the full walkthrough.

### Build a standalone HTTP service

```sh
yoru build --target http --output ./bin/api examples/production_api.yr
./bin/api      # listens on the port declared in the service block
```

The build target reads a **single file**. Multi-file projects like
`examples/app/` (where handlers live in separate `.yr` files) must be
flattened into one source before building, or run via `yoru run` from
the project root. The single-file `examples/production_api.yr` and
`examples/order_api.yr` are good starting points.

### Build a standalone CLI binary

```sh
yoru build --target cli --output ./bin/live_agent \
  examples/showcase/llm_file_editor_live.yr
./bin/live_agent "Read /tmp/notes.txt and fix the typo on line 3"
```

The resulting binary embeds the Yoru source verbatim and re-evaluates
it at startup. Its own `os.Args[1:]` becomes whatever the script reads
via `args()`, so a Yoru program can parse its own CLI surface — flags,
positional args, prompts, paths — exactly as if it had been written in
Go. LLM clients are wired the same way as `yoru run`: set
`OPENROUTER_API_KEY` or `ANTHROPIC_API_KEY` before invoking.

### Forwarding args from `yoru run`

For one-off invocations without building, `yoru run` forwards trailing
args the same way:

```sh
yoru run examples/showcase/llm_file_editor_live.yr \
  "Read /tmp/notes.txt and ..."
```

Inside the script, `args()` returns `["Read /tmp/notes.txt and ..."]`.

## Errors are part of the API

Every error message Yoru's compiler produces is covered by a test that
asserts its exact string. If you script around `yoru check` output, the
strings are stable across patch releases. See `lexer_test.go`,
`parser_test.go`, and `typechecker/effects_test.go` for the catalogue.
