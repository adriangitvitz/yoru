# REST handlers

A `service` declaration produces an HTTP server. Routes map verbs and
paths to handler functions defined elsewhere in the same file.

## Minimal example

```yoru
object Order { id: String, item: String }

fn list_orders(req: Request) -> Response {
  ok([Order { id: "1", item: "Widget" }])
}

fn get_order(req: Request, id: String) -> Response {
  ok(Order { id: id, item: "Widget" })
}

service OrderAPI {
  GET  "/orders"     -> list_orders
  GET  "/orders/:id" -> get_order
  transport: .http(port: 8080)
}
```

Run with `yoru run` — the service auto-starts on port 8080. A file with
several services starts all of them, each on its own port; two services
on the same address stop the run (`services 'A' and 'B' both listen on
:8080`). `yoru build --target http` takes exactly one service.

## How handler parameters are bound

Arguments are bound **by name**: `req` gets the request, a parameter
named like a path segment (`:id` → `id`) gets that segment as a
`String`, and on `POST`/`PUT`/`PATCH` a parameter named `body` gets the
decoded JSON body. `yoru check` rejects a route whose handler is not
defined, and any handler parameter the route does not bind:

```text
service 'S' route 'GET /y/:a': handler 'two' parameter 'b' is not bound — a handler takes req, the route's path parameters and, on POST/PUT/PATCH, body
```

A handler may skip parameters it does not need (`fn list() -> Response`
is fine).

## Path parameters

`:id` in the route path is passed to the handler parameter with the same
name:

```yoru,ignore
GET "/users/:user_id/orders/:order_id" -> get_specific_order
```

```yoru,ignore
fn get_specific_order(req: Request, user_id: String, order_id: String) -> Response { ... }
```

## Request body

Handlers that accept a body declare it as the second parameter. The
runtime decodes JSON request bodies into a Yoru value and binds it to
the `body` argument:

```yoru
object CreateOrder { item: String }

fn create_order(req: Request, body: Object) -> Response effect [Crypto, JSON] {
  let item = JSON.get(body, "item")
  created(Order { id: Crypto.random_hex(8), item: to_string(item) })
}

service OrderAPI {
  POST "/orders" -> create_order
  transport: .http(port: 8080)
}
```

If the handler declares `body` and the request has no body, the server
answers `400 {"error":"request body is required"}`; if the body is not
valid JSON, `400 {"error":"invalid JSON body"}`. The handler is not
called in either case. Handlers without a `body` parameter ignore the
request body.

`body` arrives as a dynamic `ObjectVal`. Use `JSON.get(body, "field")`
to pull fields, then construct your typed object explicitly — there is
no automatic decoding into a named `object` type today (see
[HTTP and JSON](../stdlib/http-and-json.md)).

## Response helpers

| Helper | HTTP status | Use for |
|--------|-------------|---------|
| `ok(body)`              | 200 | Success with a payload |
| `created(body)`         | 201 | Resource created       |
| `no_content()`          | 204 | Success with no body   |
| `bad_request(msg)`      | 400 | Client validation error |
| `unauthorized(msg)`     | 401 | Missing or invalid auth |
| `forbidden(msg)`        | 403 | Authenticated but not allowed |
| `not_found(msg)`        | 404 | No such resource       |
| `internal_error(msg)`   | 500 | Unexpected server fault |

Each helper takes care of `Content-Type: application/json` for you.

`ok` and `created` accept a `Result` directly: `Result.Ok(v)` sends `v`,
and `Result.Err` sends `500 {"error":"<kind>"}` — only the kind, never the
message, so a database error text does not reach the client. So
`ok(DB.query(...))` answers 500, not 200, when the query fails.

A request to a known path with the wrong verb gets `405` with an `Allow`
header listing the verbs the path accepts; an unknown path gets `404`.

The `body` can be a named object, list, primitive, a map built with
`Map.of(...)`, or a bare `{ key: value }` literal — the helper handles
each shape and emits JSON appropriately.

## Reading values stamped by middleware

Middleware can derive values from the request (auth claims, user ID,
trace ID) and stamp them onto `req.context` for handlers to read:

```yoru
fn me(req: Request) -> Response {
  let user_id = req.context.get("user_id") ?? "anonymous"
  ok(WhoAmI { user_id: user_id })
}
```

`req.context` is always a `Map` — empty when no middleware has written
to it. Missing keys return `nil`, so the `??` fallback handles both
"middleware didn't run" and "middleware ran but didn't stamp this key"
the same way. See [Middleware](./middleware.md#surfacing-values-to-handlers-via-reqcontext)
for the writer side.

## Effects in handlers

Handlers can declare effects in their signature just like any function:

```yoru
fn list_orders(req: Request) -> Response effect [DB, Log] {
  Log.info("listing orders")
  let rows = DB.query("SELECT id, item FROM orders LIMIT 100", [])
  ok(rows)
}
```

The compiler ensures every effect the handler uses is either declared
or handled.

## Transports

```yoru,ignore
transport: .http(port: 8080)
transport: .http(port: 8080, host: "127.0.0.1")  // bind to loopback only
transport: .http(host: "0.0.0.0", port: 9090)    // arg order doesn't matter
```

`port:` is required. `host:` is optional and defaults to the empty
string, which binds **all interfaces** (the historical behaviour).
Pass `"127.0.0.1"` to limit the listener to loopback, `"0.0.0.0"` to be
explicit about binding everything, or a specific interface IP to pin
the listener.

### HTTPS

```yoru,ignore
transport: .https(port: 8443, cert: "server.pem", key: "server.key")
transport: .https(port: 8443, cert: "server.pem", key: "server.key", host: "0.0.0.0")
```

`cert:` and `key:` are PEM file paths and both are **required** — omitting
either is a parse error (`service transport: https requires cert: and
key:`), and unknown options are rejected. The key pair is validated at
startup, not on the first request; the failure kinds are part of the API:

| Startup error            | Meaning                                  |
|--------------------------|------------------------------------------|
| `tls_cert_not_found`     | cert path does not exist                  |
| `tls_key_not_found`      | key path does not exist                   |
| `tls_cert_invalid`       | file exists but is not valid PEM          |
| `tls_keypair_mismatch`   | key does not match the certificate        |

The server negotiates TLS 1.2+. A plain-HTTP client hitting an HTTPS
port receives a protocol-level `400` and never reaches a handler. The
same configuration flows through `yoru run` auto-start and
`yoru build --target http` binaries unchanged. A reverse proxy still
works if you prefer terminating TLS in front — it is no longer required.

### Mutual TLS (mTLS)

```yoru,ignore
transport: .https(port: 8443, cert: "server.pem", key: "server.key",
                  client_ca: "clients-ca.pem")
```

With `client_ca:` every client must present a certificate signed by that
CA bundle; the handshake is rejected otherwise
(`tls_client_ca_not_found` / `tls_client_ca_invalid` at startup if the
bundle itself is broken).

### TLS from the client side

```yoru
let c = HTTP.client({ ca: "internal-ca.pem" })            // custom CA
let m = HTTP.client({ ca: "ca.pem", cert: "me.pem", key: "me.key" })  // mTLS
let resp = match m {
  Err(e) => e,
  client => client.get("https://internal-api:8443/")
}
```

`HTTP.client(options)` returns a handle whose `get`/`post` mirror
`HTTP.get`/`HTTP.post`, or `Result.Err` when the options or the
certificate files are invalid, so the handle is used after matching the
`Err`. Verification failures (unknown CA, expired
certificate, hostname mismatch) surface as
`Result.Err{kind: "http_tls_verify_failed"}` — distinct from
`http_request_failed` because an identity failure must never be blindly
retried. There is deliberately **no** `insecure_skip_verify` option;
asking for one is `http_invalid_option`.
