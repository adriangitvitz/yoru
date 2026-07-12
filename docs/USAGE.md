# Yoru Usage Guide

This page has moved. The usage guide is now [the Yoru book](./book/src/SUMMARY.md),
which is broader, deeper, and kept in lock-step with the implementation.

## How to read the book

```sh
cd docs/book
mdbook serve --open    # live preview at http://localhost:3000
```

Or read the source directly under `docs/book/src/`. The chapter most
people start with is [Getting Started](./book/src/getting-started/installation.md).

## Where the old USAGE.md content went

| Old USAGE.md section | New location |
|----------------------|--------------|
| Language essentials | `book/src/tour/bindings-and-functions.md`, `tour/primitive-types.md`, `tour/control-flow.md`, … |
| Error handling | `book/src/tour/errors-and-result.md` |
| Tools | `book/src/agents/tools.md` |
| Agents | `book/src/agents/agents.md` |
| HTTP | `book/src/stdlib/http-and-json.md` |
| JSON | `book/src/stdlib/http-and-json.md` |
| Services | `book/src/services/rest-handlers.md`, `services/middleware.md`, `services/auth-and-rate-limits.md` |
| Capability scoping | `book/src/agents/capability-scoping.md` |
| Pipelines | `book/src/pipelines/building-a-pipeline.md`, `pipelines/partitioning.md` |
| Actors | `book/src/concurrency/actors.md`, `concurrency/spawn-send-ask.md` |
| Supervised agent trees | `book/src/concurrency/supervision.md` |
| MCP servers | `book/src/agents/mcp-servers.md` |
| Configuring the LLM client | `book/src/agents/llm-client.md` |
| Effect providers (standard library) | `book/src/effects/built-in-effects.md` and the `book/src/stdlib/` chapters |

## Why deprecate?

USAGE.md was the compact reference written before the book existed.
Maintaining both meant two sources of truth, and the audit on 2026-05-24
caught the dense reference lying about behaviors the book had already
documented correctly. Single source of truth is cheaper than constant
diff-chasing.

The full design rationale still lives in `docs/SPECS.md`; the book is
the practical surface area.
