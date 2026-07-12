# Yoru

A statically typed programming language for backend services, ETL pipelines, and LLM agent orchestration. Tools, agents, MCP servers, supervised actors, and HTTP services are first-class language primitives rather than libraries.

## Install

Requires Go 1.22+.

```sh
git clone https://github.com/adriangitvitz/yoru
cd yoru
go build ./cmd/yoru
```

The resulting binary is at `./yoru`. Add it to your PATH or invoke it directly.

## Hello world

Create `hello.yr`:

```yoru
fn main() {
  println("hello, yoru")
}
```

Run it:

```sh
./yoru run hello.yr
```

## CLI commands

| Command | What it does |
|---------|--------------|
| `yoru run <file.yr>` | Lex, parse, type check, evaluate. If the file declares a `service`, the HTTP server starts. If `fn main()` exists, it is auto-called. |
| `yoru check <file.yr>` | Lex, parse, type check only. Does not evaluate. |
| `yoru repl` | Interactive read-eval-print loop. |
| `yoru fmt <file.yr>` | Format a source file. |
| `yoru build --target mcp -o <name> <file.yr>` | Build a standalone MCP server binary that speaks JSON-RPC 2.0 on stdio. |
| `yoru build --target http -o <name> <file.yr>` | Build a standalone HTTP service binary. |
| `yoru version` | Print the version. |

## Environment variables

| Variable | Purpose |
|----------|---------|
| `OPENROUTER_API_KEY` | LLM client uses OpenRouter (recommended, multi-provider). Takes precedence. |
| `ANTHROPIC_API_KEY` | LLM client uses Anthropic directly. Used only when `OPENROUTER_API_KEY` is unset. |

If neither variable is set, agents still spawn but `.chat()` returns `Result.Err{kind: "llm_not_configured"}`. The rest of the language is unaffected.

## What you can build today

Concurrent backends with supervised actors. HTTP REST services with middleware, JWT auth, and OpenAPI generation. ETL pipelines with parallel partitioning. Tools whose JSON Schema is generated from Yoru type annotations. LLM agents that drive a reasoning loop with capability-gated tool access. MCP servers that any MCP client (Claude Desktop, mcp-cli) can consume. Multi-agent teams under a supervisor that restarts crashed children.

## Quick examples

A working agent that uses real HTTP tools:

```yoru
tool LookupTopic {
  description: "Look up a Wikipedia topic by canonical title."
  input { topic: String }
  output: String
  effect: [HTTP]
  fn run(self, i: LookupTopic.Input) -> String {
    let resp = HTTP.get("https://en.wikipedia.org/api/rest_v1/page/summary/" + i.topic)
    match resp {
      Err(_) => "request failed"
      r => to_string(JSON.get(JSON.decode(r.body), "extract"))
    }
  }
}

agent ResearchAgent {
  model: "anthropic/claude-sonnet-4.5"
  system: "You are a concise research assistant. Cite Wikipedia."
  tools: [LookupTopic]
  config { max_turns: 5, budget_tokens: 2048 }
}

fn main() {
  let assistant = spawn ResearchAgent()
  let reply = assistant.chat("Tell me about Tokyo in two sentences.")
  match reply {
    Err(e) => println("agent failed: " + to_string(e))
    text => println(text)
  }
}
```

Run it with:

```sh
OPENROUTER_API_KEY=sk-or-... ./yoru run agent.yr
```
