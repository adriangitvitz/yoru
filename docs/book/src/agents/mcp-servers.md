# MCP servers

An **MCP server** exposes Yoru tools to any
[Model Context Protocol](https://modelcontextprotocol.io/) client —
Claude Desktop, `mcp-cli`, custom integrations. The Yoru compiler emits
a self-contained binary that speaks JSON-RPC 2.0 over stdio (or HTTP).

## Declaring an MCP server

```yoru
tool LookupTopic {
  description: "Look up a Wikipedia topic by canonical title."
  input { topic: String }
  output: String
  effect: [HTTP, JSON]
  fn run(self, i: LookupTopic.Input) -> String {
    let r = HTTP.get("https://en.wikipedia.org/api/rest_v1/page/summary/" + i.topic)
    match r {
      Err(_) => "request failed"
      resp   => to_string(JSON.get(JSON.decode(resp.body), "extract"))
    }
  }
}

mcp ResearchServer {
  name: "yoru-research"
  version: "1.0.0"
  tools: [LookupTopic]
  transport: .stdio
}
```

| Field         | Purpose                                          |
|---------------|--------------------------------------------------|
| `name`        | MCP server name returned in `initialize`.        |
| `version`     | Server version string.                           |
| `tools`       | List of tool types to expose. Each must be a declared tool (`mcp 'S': tool 'Nope' is not declared`). |
| `transport`   | `.stdio` (the default) for desktop clients, `.http(port: N)` for network clients. Anything else fails with `mcp 'S': unknown transport '.carrier' — use .stdio or .http(port: N)`. |
| `auth`        | Optional, HTTP only: `auth: .api_key` requires `Authorization: Bearer <key>` on every request, with the key read from `YORU_MCP_API_KEY` when the server starts (it refuses to start without it). Other schemes (`.jwt`, OAuth) are not supported and fail `yoru check`. |

## Building the binary

```sh
yoru build --target mcp --output ./bin/research-mcp examples/realworld/research_mcp.yr
```

This produces a standalone binary. No runtime dependencies beyond the
network calls the tools themselves make.

`-o` is accepted as a short form of `--output`; any other flag is an
error (`yoru build: unknown flag --ouptut`).

## The HTTP transport

With `transport: .http(port: 8080)` the binary listens on that port and
accepts JSON-RPC requests as `POST` bodies on any path. It answers each
request with an `application/json` response, answers notifications with
`202 Accepted`, and sets an `Mcp-Session-Id` header on the `initialize`
response. Yoru's own `mcp_import` client (`url: "http://host:8080"`) can
talk to it. Requests are handled one at a time, and server-initiated
notifications (`mcp_notify`, `emit` to a declared notification) are only
delivered over stdio.

## Smoke-testing from the shell

```sh
printf '%s\n%s\n%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"LookupTopic","arguments":{"topic":"Linux"}}}' \
  | ./bin/research-mcp
```

You should see three JSON-RPC responses: the initialize handshake, the
tool catalogue, and the tool result.

## Wiring into Claude Desktop

Add this entry to `~/Library/Application Support/Claude/claude_desktop_config.json`
(macOS) or the equivalent on your platform:

```json
{
  "mcpServers": {
    "research": {
      "command": "/absolute/path/to/research-mcp"
    }
  }
}
```

Restart Claude Desktop. The tools appear in the model's tool drawer.

## What the schema looks like

The Yoru compiler turns each tool's `input` block into a JSON Schema and
serves it under `tools/list`. The model sees:

```json
{
  "name": "LookupTopic",
  "description": "Look up a Wikipedia topic by canonical title.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "topic": { "type": "string" }
    },
    "required": ["topic"]
  }
}
```

You never write this by hand; it follows the Yoru type declaration,
including nested objects, enums (`enum` lists or `anyOf` with a `kind`
discriminator), array item shapes and literal defaults.
`Tool.schema()` inside Yoru returns the same data — see
[Tools](./tools.md).

## Errors on the wire

A `tools/call` for a tool the server does not expose is a JSON-RPC error
(code `-32602`, `unknown tool: Nope`). Problems with a known tool are
tool results with `isError: true`, so the model can read them and try
again: a missing argument (`missing required argument: a`), a value of
the wrong type (`type mismatch for 'a': expected Int, got string`), or a
failure inside the tool.

## Effects in an MCP context

Every tool call runs in the MCP server process, which means the server
must satisfy every effect the tools declare. For `HTTP`, this is
automatic. For `DB`, you must configure the connection at startup
(typically in `fn main()` before the server begins listening).
