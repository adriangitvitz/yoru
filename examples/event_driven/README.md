# Event-Driven Patterns in Yoru

Four working patterns for building event-driven systems with Yoru's actor model. Each file in this directory is runnable and self-contained.

## Why the actor model is a good fit

Yoru's actor primitives are already aligned with event-driven thinking:

| Concept | Yoru primitive |
|---------|----------------|
| Event | A typed actor message (`PostSubmitted(id, text)`) |
| Handler / subscriber | A `receive EventName(args) { ... }` block on an actor |
| Fire-and-forget delivery | `target <- Event(args)` |
| Backpressure | Bounded mailbox channel (cap 256) |
| Isolation | Each actor owns its state, only mutated inside its own `receive` |
| Crash resilience | Wrap actors in a `supervise_agents(...)` tree |
| Specialized reasoning | Worker actors that adapt typed events to `agent.chat(...)` |

The four patterns below show how these primitives compose into the shapes you actually deploy.

---

## Pattern A: Webhook Ingress

`webhook_ingress.yr`

HTTP service accepts events, ACKs immediately with 202, processes them asynchronously in the background. The classic webhook receiver shape (GitHub, Stripe, Slack, etc).

```
POST /events  ──→  Worker actor (wraps Agent)  ──→  Collector
                                                      │
                          GET /status  ◄──────────────┘
```

Run:

```sh
OPENROUTER_API_KEY=... yoru run examples/event_driven/webhook_ingress.yr
```

```sh
curl -X POST http://127.0.0.1:8091/events \
  -H 'content-type: application/json' \
  -d '{"id":"e1","text":"DeepMind releases new protein-folding model"}'
# => {"accepted":"e1"}

curl http://127.0.0.1:8091/status
# => {"count":1,"last_id":"e1","last_label":"tech"}
```

The HTTP request returns in milliseconds because the handler does only `worker <- Process(...)` (a single mailbox send). The agent's LLM call happens off the request path.

**When to use:** Anywhere the producer expects a fast ACK and does not want to wait on slow downstream processing. Standard webhook endpoints.

---

## Pattern B: Streaming Pipeline (Chained Stages)

`streaming_pipeline.yr`

Events flow through multiple stages, each its own actor. Backpressure is automatic because mailboxes are bounded channels.

```
Ingest  ──→  Normalize  ──→  Classify  ──→  Score  ──→  Terminus
```

Run:

```sh
yoru run examples/event_driven/streaming_pipeline.yr
```

Output (5 events flowed through all four stages):

```
[terminus] id=r1 label=academic score=5
[terminus] id=r2 label=spam     score=0
[terminus] id=r3 label=tech     score=4
[terminus] id=r4 label=spam     score=0
[terminus] id=r5 label=academic score=6

[final] processed=5 total_score=15
```

Each stage holds a reference to the next via spawn args (`spawn Normalize(next: classify)`). To plug an LLM agent into any stage, replace the pure-Yoru transform with an `agent.chat(...)` call wrapped in a worker actor (see Pattern A).

**When to use:** When events need ordered, per-stage processing with observable counts per stage and natural backpressure. The single-process equivalent of a Kafka topology.

---

## Pattern C: Queue Worker (Pull-Style)

`queue_worker.yr` (simulated, offline) and `redis_consumer.yr` (real Redis broker).

Instead of a webhook pushing events in, a long-running worker process pulls them off a queue. This is the SQS / NATS / Redis Streams / Kafka-consumer shape.

```
[external queue]  ──→  poll loop  ──→  Worker actor  ──→  Sink
```

### Offline variant (no broker needed)

`queue_worker.yr` uses an in-process `LocalQueue` actor as a stand-in. Run with:

```sh
yoru run examples/event_driven/queue_worker.yr
```

Output (5 events drained, 8 polls total):

```
[worker] processed=1 -> ORDER-001
...
[worker] processed=5 -> PAYMENT-FAILED-7
[done] processed=5 polls=8
```

### Real broker variant (Redis)

`redis_consumer.yr` uses the `Redis` effect provider to pull from an actual Redis list. Other processes (in any language) can push to the same key and this Yoru worker picks them up. That is the cross-process distribution story.

Prerequisites:

```sh
docker run -d --name yoru-redis -p 6379:6379 redis:7-alpine
export REDIS_URL=redis://127.0.0.1:6379/0
export OPENROUTER_API_KEY=...
```

Seed the queue from another shell:

```sh
docker exec yoru-redis redis-cli RPUSH yoru:events "DeepMind releases new protein model"
docker exec yoru-redis redis-cli RPUSH yoru:events "BUY CHEAP WATCHES CLICK HERE"
docker exec yoru-redis redis-cli RPUSH yoru:events "S&P 500 closes at record high"
```

Then run the consumer:

```sh
yoru run examples/event_driven/redis_consumer.yr
```

Verified output (real LLM classification of three events from Redis):

```
[ready] consuming from Redis list 'yoru:events'

[event] S&P 500 closes at record high after Fed decision
[event] BUY CHEAP WATCHES CLICK HERE NOW
[event] DeepMind releases new protein-folding model
[#1] finance: S&P 500 closes at record high after Fed decision
[#2] spam:    BUY CHEAP WATCHES CLICK HERE NOW
[#3] tech:    DeepMind releases new protein-folding model
[queue empty, exiting]
[stats] processed 3 events
```

**When to use:** Background workers that process a queue of jobs. No inbound HTTP needed. Restartable: as long as you ACK to the broker after `Process` completes, crashed workers resume from where they left off.

---

## Pattern D: Pub/Sub Bus

`pubsub_bus.yr`

One publisher, many subscribers. The `EventBus` actor holds a list of subscriber refs and broadcasts every `Publish` to all of them.

```
                 ┌──→ AuditLogger
   Publisher ──→ Bus ──→ MetricsEmitter
                 └──→ AlertRouter
```

Run:

```sh
yoru run examples/event_driven/pubsub_bus.yr
```

Output (6 events, three subscribers each saw all of them):

```
[audit] #1 topic=order payload=ord-1
[audit] #2 topic=order payload=ord-2
...
[alert] severity=high
[alert] severity=critical

audit total: 6
metrics snapshot: {order: 3, incident: 2, user: 1}
alerts fired: 2
```

Subscribers can come and go at runtime (`bus <- Subscribe(who: new_subscriber)`). The bus does not care what each subscriber does with the event.

**When to use:** When multiple independent handlers care about the same stream of events. Each subscriber owns its filtering / decision logic. Adding a new subscriber requires no change to the publisher or other subscribers.

---

## Combining patterns

These patterns compose. A realistic production deployment might look like:

```
HTTP ingress (A)  ──→  EventBus (D)  ──→  Pipeline (B)  ──→  External queue out
                              │
                              └──→  AuditLogger (subscriber)
                              └──→  MetricsEmitter (subscriber)
                              └──→  AlertRouter (subscriber, triggers Agent)
```

Each stage is a separate actor declared in one Yoru file. The transitions between them are typed messages. Adding observability, an audit log, or a new downstream consumer is one new actor and one `bus <- Subscribe(who: it)` line.

---

## Adding an LLM agent to any of these

Replace any pure-Yoru worker with a worker that wraps an agent. Pattern A already does this. The recipe:

```yoru
agent ClassifierAgent {
  model: "anthropic/claude-sonnet-4.5"
  system: "..."
  tools: [...]
}

actor ClassifierWorker {
  state agent_ref: Actor = nil
  receive Process(event_id: String, text: String, reply_to: Actor) {
    let result = self.agent_ref.chat("Classify: " + text)
    reply_to <- Done(event_id: event_id, result: to_string(result))
  }
}

let agent_ref = spawn ClassifierAgent()
let worker = spawn ClassifierWorker(agent_ref: agent_ref)
```

This shape works inside any of the four patterns above. The worker takes typed events on its mailbox, calls the LLM, and emits typed results back.

---

## Wrap with supervision for production

To restart any worker that crashes mid-event, replace the bare `spawn` with `supervise_agents(...)` and pass the returned refs into your topology.

```yoru
let team = supervise_agents(
  ["ClassifierAgent", "EnrichmentAgent", "SafetyAgent"],
  "one_for_one", 3, 60
)
let cls_worker = spawn Worker(agent_ref: team.get("ClassifierAgent"))
```

If `ClassifierAgent`'s reasoning loop panics, the supervisor restarts it without affecting the worker's mailbox or any of the other agents. The event flow keeps moving.

---

## External brokers (cross-process / cross-host)

Yoru's actor model is in-process. To coordinate across processes or hosts you need an external broker. Brokers integrate as effect providers.

### Redis (shipped)

Set `REDIS_URL` and the `Redis` effect namespace is available. See `redis_consumer.yr` for a full working example.

| Op | Yoru call | Returns |
|----|-----------|---------|
| LPUSH | `Redis.lpush(key, value)` | new list length (Int) |
| RPUSH | `Redis.rpush(key, value)` | new list length (Int) |
| LPOP | `Redis.lpop(key)` | popped value or "" |
| BRPOP | `Redis.brpop(key)` | popped value or "" (blocks up to 30s) |
| LLEN | `Redis.llen(key)` | list length (Int) |
| GET | `Redis.get(key)` | value or "" |
| SET | `Redis.set(key, value)` | "OK" |
| DEL | `Redis.del(key)` | keys removed (Int) |
| PUBLISH | `Redis.publish(channel, payload)` | subscriber count (Int) |
| XADD | `Redis.xadd(stream, payload)` | message id (String) |
| XREAD | `Redis.xread_next(stream, last_id)` | `RedisMessage { id, payload }` |
| PING | `Redis.ping()` | "PONG" |

Errors come back as `Result.Err{kind: "redis_failed"}` or `redis_bad_args`.

### RabbitMQ (shipped)

Set `RABBITMQ_URL` (standard AMQP URL form `amqp://user:pass@host:5672/vhost`) and the `Rabbit` namespace is available. See `rabbitmq_consumer.yr` for a full working example with manual ACK semantics.

| Op | Yoru call | Returns |
|----|-----------|---------|
| Publish to queue | `Rabbit.publish(queue, body)` | "ok" |
| Pull a message (blocking) | `Rabbit.consume(queue)` | `Delivery { body, ack_id }`; empty body on timeout |
| Acknowledge a delivery | `Rabbit.ack(ack_id)` | "ok" |
| Inspect queue depth | `Rabbit.queue_size(queue)` | Int |
| Connectivity check | `Rabbit.ping()` | "ok" |

Queues are auto-declared as durable on first publish or consume. Consume uses manual ACK: the message stays unacked (and will be redelivered on connection drop) until you call `Rabbit.ack(ack_id)`. That gives you at-least-once semantics out of the box.

### AWS SQS (shipped)

Set `AWS_REGION` (and credentials via the standard AWS chain) and the `SQS` namespace is available. For local testing against ElasticMQ or LocalStack, also set `SQS_ENDPOINT_URL`. See `sqs_consumer.yr` for a full working example.

| Op | Yoru call | Returns |
|----|-----------|---------|
| Send to queue | `SQS.send_message(queue_url, body)` | "ok" |
| Long-poll for next message | `SQS.receive_message(queue_url)` | `Delivery { body, ack_id }`; empty body on poll timeout |
| Acknowledge (delete) | `SQS.delete_message(ack_id)` | "ok" |
| Approximate depth | `SQS.queue_size(queue_url)` | Int |
| Create queue (idempotent) | `SQS.create_queue(name)` | queue URL String |
| Connectivity check | `SQS.ping()` | "ok" |

Long-poll wait time is 5 seconds by default. Visibility timeout is whatever the queue is configured for (SQS default is 30 seconds). If `delete_message` is not called within that window, the message becomes visible again — that is the at-least-once / DLQ-friendly contract.

### Apache Kafka (shipped)

Set `KAFKA_BROKERS` (comma-separated `host:port` list) and the `Kafka` namespace is available. See `kafka_consumer.yr` for a full working example with manual offset commits.

| Op | Yoru call | Returns |
|----|-----------|---------|
| Produce | `Kafka.write_message(topic, key, value)` | "ok" |
| Consume (consumer group) | `Kafka.read_message(topic, group_id)` | `Delivery { body, key, ack_id }`; empty body on timeout |
| Commit offset | `Kafka.commit(ack_id)` | "ok" |
| Create topic | `Kafka.create_topic(name, partitions)` | "ok" |
| Connectivity check | `Kafka.ping()` | "ok" |

Backed by `github.com/segmentio/kafka-go` (pure Go, no cgo, no librdkafka). Reader is per `(topic, group_id)`, cached across calls. Auto-commit is disabled — offsets advance only when you explicitly call `Kafka.commit(ack_id)`. Pass a non-empty key to `write_message` for partition-stable routing (same key always lands on the same partition, preserving per-key ordering); pass "" for round-robin.

First read after process startup can return an empty delivery while the consumer group negotiates partition assignment (typically a few seconds). Production loops should tolerate a handful of empty polls before declaring a topic drained — the example does this with an `empty_count < 4` threshold.

### Building a new broker provider in 5 steps

1. `go get github.com/<broker>/client`
2. Create `stdlib/<broker>.go` with a `<Broker>Provider` struct holding the client
3. Implement `EffectName()` returning the namespace name and `Methods()` returning `map[string]interpreter.Value` of `BuiltinVal` operations
4. Add an env-var-gated install in `stdlib/install.go` (`if os.Getenv("BROKER_URL") != "" { interp.InstallProvider(NewBrokerProvider(...)) }`)
5. Add the namespace name to `defaultRuntimeEffects` (`interpreter/interpreter.go`) and `defaultKnownEffects` (`typechecker/checker.go`)

Use `stdlib/redis.go` as the template. The Yoru side does not change.

## Current limitations to know about

| Concern | Today |
|---------|-------|
| Cross-host actor refs | Not built in. Use an external broker (Redis, SQS, RabbitMQ, Kafka) between processes. |
| Mailbox capacity | 256 messages per actor (fixed). Faster producers than consumers will eventually block. |
| Worker per event | Each worker actor processes one event at a time sequentially (the Isolated Turn). For per-event parallelism, spawn an ephemeral worker per event inside the dispatcher's `receive`. |
| At-least-once | If the process dies mid-pipeline, in-flight events are lost. Use a real broker with ACK-after-process semantics for durable delivery (SQS, RabbitMQ, Kafka). |
| Distributed tracing | No automatic correlation ID propagation across `<-` sends. Pass a `trace_id` field in each event yourself. |
