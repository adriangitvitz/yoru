# Deploying Yoru Services

*Sprint 34 (2026-06-09). This guide is honest by policy: the "Still
missing" section at the bottom is mandatory reading before putting a
Yoru service in front of users.*

## Build targets

```bash
yoru build --target http -o api  app.yr   # standalone HTTP(S) server binary
yoru build --target mcp  -o srv  tool.yr  # standalone MCP server (stdio)
yoru build --target cli  -o tool app.yr   # CLI binary, args() forwarded
```

Each target embeds your program in a self-contained Go binary — no
interpreter install on the target machine. `YORU_MOD_PATH` points the
build at the yoru module root when the binary is installed outside the
source tree.

## TLS — native since Sprint 34

```yoru
service API {
  GET "/" -> root
  transport: .https(port: 8443, cert: "/etc/yoru/server.pem", key: "/etc/yoru/server.key")
}
```

- Keypair is validated at startup (`tls_cert_not_found`,
  `tls_key_not_found`, `tls_cert_invalid`, `tls_keypair_mismatch`);
  a service that cannot serve fails before it binds.
- mTLS: add `client_ca: "clients.pem"` — every caller must present a
  cert signed by that bundle.
- Outbound: `HTTP.client({ ca: ..., cert: ..., key: ... })`. There is no
  `insecure_skip_verify`; verification failures surface as
  `http_tls_verify_failed`.
- A reverse proxy (nginx, ingress) still works if you prefer
  terminating TLS in front — it is no longer required.

## Database — real drivers via DB_URL

```bash
DB_URL=sqlite:///var/lib/myapp/data.db ./api      # SQLite file (WAL, busy_timeout 5s)
DB_URL=sqlite://:memory: ./api                     # shared in-memory
DB_URL=postgres://user:pass@host:5432/db ./api     # Postgres (pgx)
```

- Unset `DB_URL` = the in-memory **test** driver: schemaless and gone on
  restart. Never ship a data-bearing service without `DB_URL`.
- A set-but-broken `DB_URL` fails loudly at first use
  (`db_open_failed`) — it does NOT fall back to the test driver.
- All drivers pass one conformance contract; errors arrive as
  `Result.Err{kind: db_*}` (see `stdlib/db_error.go` for the taxonomy).
  `db_tx_conflict` is the retryable one.
- Transactions: `DB.transaction(fn(tx) => { tx.exec(...) ... })` — the
  `tx` parameter is what makes the body transactional; zero-param
  closures run their DB calls outside the transaction.

## Observability

```yoru
service API {
  middleware: [RequestID, Metrics, Logger, Recover]
  ...
}
```

- `GET /metrics` is served automatically (Prometheus text format);
  `metrics: false` opts out, a user-declared route wins.
- `Metrics` middleware: `requests_total{method,route,status}` +
  `request_duration_seconds{method,route}`, labeled by route pattern
  (never raw paths). Panicking requests are counted as 500.
- `RequestID` stamps `X-Request-ID` and exposes
  `req.context.get("request_id")` to handlers; pass it into `Log`
  fields yourself (auto-stamping is not implemented — see below).
- Custom metrics from app code: `Metric.inc/gauge_set/observe`.

## Message queues

Opt-in via env: `REDIS_URL`, `RABBITMQ_URL`, `KAFKA_BROKERS`,
`AWS_REGION` (+`SQS_ENDPOINT_URL` for emulators).

## Still missing — plan around these

| Gap | Consequence | Workaround |
|-----|-------------|------------|
| Actor state persistence | All actor state evaporates on restart | Externalize to Redis/DB; design actors as rebuildable caches |
| Clustering / multi-node | Single process only | Run N instances behind an LB; share state via DB/Redis; no built-in coordination |
| Per-request Log scoping | `request_id` not auto-attached to Log lines | Pass `req.context.get("request_id")` into Log fields explicitly |
| mTLS client identity | Handlers can't read the verified client CN/SAN | Authorize at the network layer for now |
| Streaming file I/O | `FS.read` loads whole files | Keep files <100MB; shell out via Subprocess for bigger |
| Pipeline back-pressure / checkpoints | Parsed but not enforced | Treat pipelines as in-memory batch, not durable streams |
| Pipeline partitioning overhead | `partition: N` is ~8× slower than serial for cheap transforms at 10k items | Partition only expensive transforms; measure with the T8 benchmarks |
| Hot reload | None | Restart behind the LB |

Performance expectations: this is a tree-walking interpreter. Baselines
(M2 Max): ~124k actor sends/sec, ~99k ask round-trips/sec, ~3.9M
pipeline items/sec serial, SQLite ~63µs/op. I/O-bound services and
agent workloads are well within budget; tight compute loops are not —
see `benchmarks/README.md`.
