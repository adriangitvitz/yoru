# Yoru

<img width="2560" height="2560" alt="yoru_agent" src="https://github.com/user-attachments/assets/6ea81dfa-0259-4917-8f95-f5992704171e" />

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
| `yoru run <file.yr> [args...]` | Lex, parse, type check, evaluate. If the file declares a `service`, the HTTP server starts. If `fn main()` exists, it is auto-called. |
| `yoru check <file.yr>` | Lex, parse, type check only. Does not evaluate. |
| `yoru repl` | Interactive read-eval-print loop. |
| `yoru fmt <file.yr>` | Format a source file. |
| `yoru build --target <mcp\|http\|cli> --output <path> <file.yr>` | Build a standalone MCP server, HTTP service or CLI binary, plus its signed governance manifest. |
| `yoru eval <file\|dir> [--json <file>] [--junit <file>]` | Run `eval` declarations against agents. |
| `yoru journal <verify\|show> <file>` | Check or list an effect journal. |
| `yoru audit <verify\|show> <file>` | Check or list a governance trail. |
| `yoru mcp lock [--update] <file.yr>` | Pin the tools of every `mcp_import` into `yoru.mcp.lock`. |
| `yoru version` | Print the version. |

## Environment variables

| Variable | Purpose |
|----------|---------|
| `OPENROUTER_API_KEY` | LLM client uses OpenRouter (recommended, multi-provider). Takes precedence. |
| `ANTHROPIC_API_KEY` | LLM client uses Anthropic directly. Used only when `OPENROUTER_API_KEY` is unset. |
| `DB_URL` | `sqlite://<path>` or `postgres://...` selects the `DB` driver; unset uses the in-memory driver. |
| `YORU_AUDIT`, `YORU_AUDIT_FILE` | Record the hash-chained governance trail, optionally streamed to a JSONL file. |
| `YORU_JOURNAL`, `YORU_REPLAY` | Record effect results and LLM completions; replay a recorded run and resume it. |
| `YORU_PRICES` | Per-model prices for `budget { usd: ... }`. |

If neither LLM variable is set, agents still spawn but `.chat()` returns `Result.Err{kind: "llm_not_configured"}`. The rest of the language is unaffected. The full list, including the debugging and build variables, is in [`docs/book/src/getting-started/cli.md`](docs/book/src/getting-started/cli.md).

## What you can build today

Concurrent backends with supervised actors. HTTP REST services with middleware, JWT auth, and OpenAPI generation. ETL pipelines with parallel partitioning. Tools whose JSON Schema is generated from Yoru type annotations. LLM agents that drive a reasoning loop with capability-gated tool access. MCP servers that any MCP client (Claude Desktop, mcp-cli) can consume. Multi-agent teams under a supervisor that restarts crashed children.

## Quick examples

A working agent that uses real HTTP tools:

```yoru
tool LookupTopic {
  description: "Look up a Wikipedia topic by canonical title."
  input { topic: String }
  output: String
  effect: [HTTP, JSON]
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

## Build a standalone MCP server

A `tool` block plus an `mcp` block compile to a binary that any MCP client (Claude Desktop, mcp-cli, custom) speaks to over JSON-RPC. The `output { ... }` schema becomes the wire `outputSchema` clients use to parse return values, so you author no JSON Schema by hand.

```yoru
tool FxRate {
  description: "Current FX rate. 3-letter ISO currency codes."
  input  { from: String, to: String }
  output {
    from:  String  @doc("3-letter ISO source currency")
    to:    String  @doc("3-letter ISO target currency")
    rate:  Float   @doc("How many `to` units one `from` unit buys")
    as_of: String  @doc("YYYY-MM-DD")
  }
  effect: [HTTP, JSON]
  fn run(self, i: FxRate.Input) -> Object {
    let r = HTTP.get("https://api.frankfurter.dev/v1/latest?base=" + i.from + "&symbols=" + i.to)
    let body = JSON.decode(r.body)
    let rates = JSON.get(body, "rates")
    {
      from:  i.from,
      to:    i.to,
      rate:  float(to_string(JSON.get(rates, i.to))),
      as_of: to_string(JSON.get(body, "date"))
    }
  }
}

mcp ResearchServer {
  name: "yoru-research"
  version: "1.0.0"
  tools: [FxRate]
  transport: .stdio
}
```

Build the binary:

```sh
./yoru build --target mcp --output research-mcp research_mcp.yr
```

## Multi-agent with structured handoff

Two agents from different vendors. The first emits a typed object via its `output { ... }` block. The runtime validates the JSON reply, retries on schema failure, and re-tags it as `TripExtractor.Output` so the second agent receives plain Yoru fields, not a string to parse.

```yoru
agent TripExtractor {
  model:  "anthropic/claude-3.5-haiku"
  system: "Extract trip parameters. Respond ONLY with valid JSON."
  output {
    destination: String  @doc("city + country")
    days:        Int     @doc("trip length in days")
    budget_usd:  Int     @doc("total budget in USD")
    vibe:        String  @doc("e.g. 'food + culture', 'adventure'")
  }
}

agent ItineraryWriter {
  model:  "openai/gpt-4o-mini"
  system: "Given a structured trip brief, write a concise day-by-day itinerary."
}

fn main() {
  let extractor = spawn TripExtractor()
  let writer    = spawn ItineraryWriter()

  match extractor.chat("4 days in Lisbon, ~$1500, food + history") {
    Err(e)   => println("extractor failed: " + e.kind)
    Ok(trip) => {
      let brief = "Destination: " + trip.destination +
                  "\nDays: " + to_string(trip.days) +
                  "\nBudget: $" + to_string(trip.budget_usd) +
                  "\nVibe: " + trip.vibe
      match writer.chat(brief) {
        Err(e)        => println("writer failed: " + e.kind)
        Ok(itinerary) => println(itinerary)
      }
    }
  }
}
```

Run it:

```sh
OPENROUTER_API_KEY=sk-or-... ./yoru run trip.yr
```

## Multi-agent orchestration with a critic

Three specialists wired by the coordinator function. The historian has a tool, the synthesizer composes prior outputs with no tools of its own, and the critic reviews the result. Each `spawn` is an independent goroutine, so a misbehaving agent cannot corrupt the others.

```yoru
tool WikiSummary {
  description: "Look up a topic on Wikipedia."
  input { title: String }
  output: String
  effect: [HTTP, JSON]
  fn run(self, i: WikiSummary.Input) -> String {
    let r = HTTP.get("https://en.wikipedia.org/api/rest_v1/page/summary/" + i.title)
    match r {
      Err(_) => "Wikipedia request failed"
      resp   => to_string(JSON.get(JSON.decode(resp.body), "extract"))
    }
  }
}

agent HistoryAgent {
  model: "anthropic/claude-sonnet-4.5"
  system: "History specialist. Use WikiSummary. Answer in 2 sentences."
  tools: [WikiSummary]
  config { max_turns: 4, max_tokens: 1024 }
}

agent Synthesizer {
  model: "anthropic/claude-sonnet-4.5"
  system: "Combine specialist reports into a 3-sentence briefing. Invent nothing."
  tools: []
}

agent Critic {
  model: "anthropic/claude-sonnet-4.5"
  system: "Reply 'OK: <reason>' or 'ISSUE: <reason>'. No prose."
  tools: []
}

fn main() {
  let historian = spawn HistoryAgent()
  let synth     = spawn Synthesizer()
  let critic    = spawn Critic()

  let history  = historian.chat("Brief historical context for Berlin.") ?? "n/a"
  let briefing = synth.chat("Compose a traveler briefing:\n" + history) ?? "n/a"
  let verdict  = critic.chat("Review this briefing:\n" + briefing)      ?? "n/a"

  println("BRIEFING:\n" + briefing + "\n\nVERDICT: " + verdict)
}
```

## Governance: what did the agent do, under what authority — provably

Yoru's defensible angle is **decision-level audit and governance enforced by
the substrate, provable by construction** — not a policy layer the agent is
trusted to call. The effect and permission-capability *types* of a tool or
agent are checked at compile time and bound to a runtime that cannot perform
an undeclared effect or exercise an ungranted permission. It composes through
one model:

- **Declare** — every `tool` declares its `effect: [...]` (or opts out with
  `ungoverned: "<reason>"`, recorded in the signed manifest); agents,
  pipelines and services that declare `effect:` are held to it. The checker
  enforces `used ⊆ declared`, and an agent's declared effects are a runtime
  ceiling for every tool it calls.
- **Authorize** — `capability Name { effect: [...] }` grants; a tool's effects
  must be a subset of what its declared capabilities authorize.
- **Sign** — `yoru build` emits an Ed25519-signed `<binary>.manifest.json`.
- **Record** — an append-only, hash-chained audit trail (`YORU_AUDIT`) of what
  ran, from which available set, under which permission.
- **Bind** — the runtime loads the manifest and **fails closed** on any
  divergence; enforcement is transitive across the call stack.
- **Flow** — values carry `untrusted` / `private` labels; untrusted data cannot
  reach a write or egress, and private data cannot leave, without an
  `allow_flow` grant or a human approval. An agent that combines private data,
  untrusted input and egress without an approval gate does not compile.
  See [information flow](docs/book/src/governance/information-flow.md).
- **Limit** — `budget { tokens, usd, tool_calls, wall }` caps and loop
  detection stop a runaway agent. See [agents](docs/book/src/agents/agents.md).
- **Endure** — an effect journal (`YORU_JOURNAL` / `YORU_REPLAY`) resumes a
  crashed run without repeating its effects and replays a past run exactly,
  with every check still applied. See
  [durable execution](docs/book/src/governance/durable-execution.md).
- **Import** — `mcp_import` brings external MCP tools under the same gate,
  with their definitions pinned by `yoru mcp lock`. See
  [importing MCP tools](docs/book/src/agents/mcp-import.md).
- **Test** — `eval` declarations drive agents with a scripted or live LLM and
  assert on calls, denied flows and the trail. See
  [evals](docs/book/src/agents/evals.md).
- **Adopt** — author tool bodies in Python via the SDK; their effects route
  back through the same gate.

It does **not** answer "why did the LLM pick tool A" — that is model
interpretability, and it is out of scope. Full model, formats, and threat
boundaries: **[`docs/book/src/governance.md`](docs/book/src/governance.md)**.

## Documentation

The practical language guide (mdBook) lives in `docs/book/`; build it with
`cd docs/book && mdbook serve --open`. `docs/SPECS.md` holds the design
rationale.

## License

Yoru is licensed under the [Apache License, Version 2.0](LICENSE). Copyright 2026 Adrian Najera; see [NOTICE](NOTICE). The license does not grant permission to use the name "Yoru" or its logo for derived works.
