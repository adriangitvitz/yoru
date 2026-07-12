夜

**YORU**

_A Programming Language for the Agentic Era_

Language Specification & Design Rationale — v0.1 DRAFT

February 2026

# **Abstract**

Yoru (夜, "night") is a statically typed, multi-paradigm programming language designed from first principles for a new generation of backend workloads: high-throughput REST and gRPC services, heterogeneous ETL pipelines, large language model (LLM) orchestration, and autonomous agent systems built on protocols like MCP (Model Context Protocol). Modern languages force engineers to choose between safety and expressiveness, between concurrency primitives and clean object abstraction, or between framework ergonomics and language-level performance. Yoru refuses all three trade-offs.

The language fuses five research-backed foundations: **Behavioral OOP** (capability-secure objects without classical inheritance), **Actor-native concurrency** (every object can optionally act as a message-receiving actor), **Algebraic Effects** (a unified, composable model for async, I/O, errors, state, and LLM operations), **First-class pipelines** (streams, transforms, and sinks as language primitives), and **Native agent/tool semantics** (agents, tools, and MCP servers declared in the type system, not bolted on as libraries).

Yoru is initially interpreted, targeting a Go or Crystal runtime, progressing toward LLVM compilation. Its design draws from Pony (reference capabilities), Koka (effect inference), Elixir/Erlang (fault isolation), and Crystal (zero-cost abstractions with Ruby ergonomics).

# **1\. The Problem Space**

## **1.1 What Current Languages Get Wrong**

The defining backend workloads of 2025 share four properties: they are _concurrent_ (many requests in flight), _distributed_ (crossing process and network boundaries), _heterogeneous_ (mixing streaming, batch, and LLM inference within a single job), and _agentic_ (increasingly driven by an LLM reasoning loop that calls external tools). No mainstream language addresses all four natively.

| Language      | Strengths                                    | Gaps for Agentic/ETL Backend                                                      |
| :------------ | :------------------------------------------- | :-------------------------------------------------------------------------------- |
| Go            | Excellent concurrency, goroutines, gRPC      | No true OOP, no algebraic effects, weak ETL primitives, zero native agent support |
| Python        | Rich ecosystem, asyncio, LLM libraries       | GIL, runtime type errors, async/sync impedance mismatch, slow for heavy ETL       |
| C++           | Peak performance, full control               | No safe concurrency model, massive complexity, no agent semantics                 |
| Elixir/Erlang | Fault-tolerant actors, OTP supervision trees | Functional only, weak type system, no native LLM or ETL story                     |
| Crystal       | Ruby-like syntax, compiled speed, fibers     | Immature ecosystem, no effect system, no agent primitives                         |
| Rust          | Memory safety, blazing speed                 | Steep learning curve, async complexity, no built-in OOP, no agent support         |

## **1.2 Research Foundations**

Yoru is not invented from whole cloth. Each pillar rests on published research:

- Reference capabilities (Pony language, Clebsch & Drossopoulou, OOPSLA 2013\) — eliminate data races at the type level without GC pauses.

- Algebraic effect handlers (Leijen, Microsoft Research 2016; Dolan et al., Cambridge 2017\) — unify async, exceptions, state, and iterators into a single, composable abstraction.

- Isolated Turn Principle (De Koster et al., "43 years of actors," AGERE 2016\) — actors process one message at a time; concurrency arises from actor graphs, not from shared mutable state.

- Structured concurrency (Sústrik 2015; Swift SE-0304) — task trees replace fire-and-forget spawning; cancellation propagates automatically.

- ETL pipeline formalization (Vassiliadis et al., DaWaK 2007\) — three parallelism axes (data, pipeline, component) encoded directly in the type system.

- Tool-use in LLM agents (ToolLLM, ICLR 2024; MCP-Bench, 2025\) — tools need first-class schema, versioning, and capability scoping to compose reliably.

# **2\. The Yoru Paradigm: Behavioral Object Composition**

## **2.1 Objects Are Capabilities, Not Classes**

Classical OOP conflates three separate concerns: _identity_ (this object is distinct from that one), _state_ (the object holds data), and _behavior_ (the object can respond to messages). The result is brittle inheritance hierarchies and the "fragile base class" problem documented extensively in the literature.

Yoru separates all three. The object keyword creates a named bag of state; protocols define behavior; capabilities define what that state may be shared with.

| // A Protocol defines a behavioral contract — like Go interfaces but effect-aware protocol Serializable { fn serialize(self: ref) \-\> Bytes effect \[IO\] fn deserialize(data: Bytes) \-\> Result\[Self, ParseError\] } // An Object is a named, capability-qualified record object User { id: String, email: String, role: Role, } // Implementation is separate from declaration (like Rust traits / Go interfaces) impl User : Serializable { fn serialize(self: ref) \-\> Bytes effect \[IO\] { JSON.encode(self) } fn deserialize(data: Bytes) \-\> Result\[User, ParseError\] { JSON.decode(data) } } |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **2.2 Reference Capabilities (Memory Safety Without GC Overhead)**

Borrowed from Pony, reference capabilities are annotations on object references that the compiler enforces statically. They prevent data races at the type level and enable a _concurrent, GC-minimal runtime_ — a critical property for low-latency ETL and service workloads.

| Capability | Name          | Semantics                                                          |
| :--------- | :------------ | :----------------------------------------------------------------- |
| iso        | Isolated      | Unique ownership; may be sent across actor boundaries. No aliases. |
| trn        | Transition    | Mutable globally unique reference; converts to val or ref.         |
| ref        | Mutable       | Mutable alias; cannot be shared between actors.                    |
| val        | Immutable     | Deeply immutable; safely sharable across actors.                   |
| box        | Read-only     | Read-only alias; may originate from ref or val.                    |
| tag        | Identity only | No read/write; used for actor identity, capability checks.         |

| // iso objects can be sent over channels; compiler guarantees no aliasing let msg: iso Message \= Message.new(payload: "hello") actor_ref \<- msg // moves msg; compiler rejects any further use of msg // val objects are immutable and freely shareable across actors let config: val Config \= Config.load("config.toml") // safely broadcast spawn worker_a(config) // fine spawn worker_b(config) // also fine — val is always safe to share |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |

## **2.3 Composition Over Inheritance**

Yoru has no inheritance. Instead it provides _delegation_ — an object can embed another and automatically forward protocol implementations. This composes like real-world modules without coupling to base-class internals.

| object AdminUser { delegate base: User, // AdminUser auto-implements all of User's protocols permissions: \[Permission\], } // Extend behavior without touching User impl AdminUser : Authorization { fn can_delete(self: ref, resource: val Resource) \-\> Bool { self.permissions.contains(Permission.Delete(resource.kind)) } } |
| :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **3\. Actor-Native Concurrency**

## **3.1 Actors as First-Class Objects**

In Yoru, any object can be declared an actor. Actors run on lightweight green threads (M:N scheduled over OS threads) and communicate exclusively through typed message channels. The _Isolated Turn Principle_ guarantees that each actor processes one message at a time — there is no need for explicit locking.

| actor ETLWorker { state processed: Int \= 0 state errors: Int \= 0 // receive declares the actor's message protocol receive Process(record: iso Record) { match self.transform(record) { Ok(out) \=\> { self.sink \<- Emit(out); self.processed \+= 1 } Err(e) \=\> { self.logger \<- Log(e); self.errors \+= 1 } } } receive Shutdown { self.sink \<- Flush } fn transform(self: ref, r: iso Record) \-\> Result\[iso Row, TransformError\] effect \[DB\] { // pure transformation logic } } // spawn returns a tag (actor identity) — no state access, only messaging let worker: tag ETLWorker \= spawn ETLWorker(sink: my_sink, logger: my_logger) worker \<- Process(record: iso_record) |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **3.2 Supervision Trees (Erlang/OTP-Inspired)**

Actors are organized into supervision trees. If a child actor crashes, the supervisor decides: restart it, stop the entire subtree, or escalate. This transforms failures from invisible exceptions into structured, observable events.

| let sup \= Supervisor.new( strategy: .one_for_one, children: \[ Child.spec(ETLWorker, restart: .permanent, max_restarts: 3, window: 60s), Child.spec(HTTPService, restart: .transient), \] ) sup.start() |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **3.3 Structured Concurrency**

Unlike fire-and-forget goroutines, Yoru's spawn creates a task that belongs to the current scope's task group. Cancellation, errors, and completion propagate automatically up the tree — no dangling goroutines, no lost errors.

| // task_group acts like a structured async scope let results \= task_group { let a \= spawn fetch_user(id: 1\) let b \= spawn fetch_orders(user_id: 1\) let c \= spawn fetch_inventory() // Awaits all three; if any fails, cancels the rest { user: await a, orders: await b, inventory: await c } } |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **4\. The Effect System**

## **4.1 What Are Algebraic Effects?**

Algebraic effects (Plotkin & Pretnar 2009; Leijen 2016\) are a generalization of exceptions. Where exceptions only propagate up the call stack, effects can suspend computation and let a _handler_ decide what to do next — resume with a value, abort, retry, or run the computation multiple times. This makes them strictly more powerful than async/await, checked exceptions, or monadic error handling.

Yoru tracks effects in every function's type signature. A function that reads from a database, calls an HTTP endpoint, and queries an LLM is typed as:

| fn enrich_record(r: ref Record) \-\> Result\[Row, Error\] effect \[DB, HTTP, LLM\] // The compiler enforces that these effects are handled before the call escapes: // DB — satisfied by a database connection pool in scope // HTTP — satisfied by an HTTP client capability // LLM — satisfied by an LLM provider configuration |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **4.2 Built-In Effect Types**

| Effect | Meaning                            | Provided By                       |
| :----- | :--------------------------------- | :-------------------------------- |
| IO     | Arbitrary I/O (file, stdin/stdout) | Any unstructured I/O              |
| HTTP   | Outbound HTTP/gRPC calls           | REST client, gRPC stub            |
| DB     | Database read/write                | Connection pool, transaction      |
| LLM    | Language model inference           | Provider config, token budget     |
| Agent  | Autonomous multi-step LLM loop     | Agent runtime, tool registry      |
| Stream | Unbounded data stream (ETL)        | Pipeline scheduler, back-pressure |
| Spawn  | Spawning new actors/tasks          | Scheduler, resource limits        |
| Log    | Structured logging                 | Logger sink                       |
| Metric | Emitting observability signals     | Metrics collector                 |
| Clock  | Reading/advancing time             | System clock or test clock        |

## Contextual vs Reserved Keywords

Yoru distinguishes between **reserved keywords** (the lexer produces
a dedicated token type) and **contextual identifiers** (the lexer
produces IDENT; the parser gives them special meaning by position).

This prevents common frustration where a useful identifier like
`state`, `using`, or `strategy` is banned from general use.

Reserved: object actor agent tool pipeline fn let mut match ...
Contextual: state using partition on_error strategy checkpoint

## **4.3 Effect Handlers (The "Handle" Block)**

A handler intercepts an effect, optionally transforms it, and provides a value or resumes the computation. This replaces middleware, interceptors, aspect-oriented programming, and dependency injection — all with a single, type-safe mechanism.

| // Define a custom effect effect LLMCall { complete(prompt: String, opts: LLMOptions) \-\> String } // Business logic uses the effect without knowing the provider fn summarize(text: String) \-\> String effect \[LLMCall\] { LLMCall.complete(prompt: "Summarize:\\n" \+ text, opts: LLMOptions.default()) } // In production: handled by real provider let summary \= handle(LLMCall) { complete(p, opts) \=\> Anthropic.claude(p, opts).await } in summarize(article) // In tests: handled by a deterministic stub let summary_test \= handle(LLMCall) { complete(\_, \_) \=\> "stub summary for testing" } in summarize(article) |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |

## **4.4 Async as an Effect (Not a Color)**

In Python and JavaScript, async infects the entire call chain — once you call an async function, everything upstream must be async. Yoru eliminates this _"function coloring" problem_ entirely. The Stream and IO effects handle suspension transparently. There is no async/await syntax.

| // This function is synchronous in appearance but non-blocking in execution. // The IO effect tells the runtime it may suspend. fn fetch_user(id: String) \-\> Result\[User, HttpError\] effect \[HTTP\] { let resp \= HTTP.get("/users/" \+ id) // suspends the current fiber, not the OS thread JSON.decode(resp.body) } // Callers do not need any special syntax to call it fn handle_request(req: Request) \-\> Response effect \[HTTP, DB, Log\] { let user \= fetch_user(req.params\["id"\])? // ? propagates Err, like Rust let orders \= DB.query("SELECT \* FROM orders WHERE user_id \= $1", \[user.id\]) Response.json({ user, orders }) } |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **5\. First-Class ETL Pipelines**

## **5.1 Pipeline Parallelism at the Language Level**

Research by Vassiliadis (2007) identifies three orthogonal parallelism axes in ETL: _data parallelism_ (split the same transform over N partitions), _pipeline parallelism_ (stages run concurrently on a stream), and _component parallelism_ (multiple independent sub-pipelines). Yoru encodes all three in a typed pipeline construct.

| // Type aliases for pipeline stages type Source\[T\] \= fn() \-\> Stream\[T\] effect \[IO\] type Transform\[A, B\] \= fn(a: A) \-\> Result\[B, PipelineError\] effect \[DB, HTTP\] type Sink\[T\] \= fn(t: T) \-\> Void effect \[IO\] // Declare a full pipeline pipeline DicomIngestion { source: DICOMFetcher.stream(worklist) // yields iso DicomFile | \> transform: DicomParser.parse // iso DicomFile \-\> iso Study | \> transform: MetadataEnricher.enrich // iso Study \-\> iso EnrichedStudy partition: 8, // data parallelism: 8 workers | \> transform: HL7Mapper.to_fhir // iso EnrichedStudy \-\> iso FHIRBundle | \> sink: FHIRStore.upsert // persists to FHIR server // Declarative fault policy on_error: .dead_letter_queue(dlq: my_dlq, max_retries: 3\) back_pressure: .bounded(capacity: 1024\) checkpoint: .every(1000.records) } DicomIngestion.run() effect \[DB, HTTP, IO\] |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **5.2 Stream Windowing and Aggregation**

| // Tumbling window: aggregate last 5 minutes of events let hourly_summary \= EventStream.from(kafka_topic) | \> window(.tumbling(size: 5.minutes)) | \> aggregate { | batch | { count: batch.len(), total: batch.map(.amount).sum() } } | \> sink: Dashboard.push // Merge two streams (component parallelism) let merged \= Stream.merge(\[stream_a, stream_b\]) | \> transform: Deduplicator.dedupe(key: .id, window: 60.seconds) | \> sink: Warehouse.append |
| :--------------------------------------------------------------------------------------------------------- | ------------------------------------- | -------------- | ----- | --------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------- | ------------------------- |

## **5.3 Back-Pressure and Flow Control**

Back-pressure is not an afterthought — it is a type-level constraint. A Sink\[T\] that cannot keep up creates a typed compile-time requirement that the upstream Source\[T\] declares a back_pressure policy. The runtime enforces it without user code.

# **6\. Native Agent, Tool, and MCP Semantics**

## **6.1 Tools as Language Primitives**

In current frameworks (LangChain, LlamaIndex, mcp-agent), tools are JSON schemas described in documentation strings and parsed at runtime. This produces hallucinations about tool signatures, runtime crashes on schema mismatch, and no composability guarantees.

In Yoru, tool is a first-class keyword. The compiler auto-generates JSON Schema for any declared tool, validates argument types at the call site, and tracks tool capabilities through the effect system.

| // tool declaration generates: // 1\. A JSON Schema for the LLM to use // 2\. A capability-scoped implementation // 3\. An effect annotation for auditing tool SearchOrders { description: "Search orders by customer email or order ID" input { email: Option\[String\] @doc("Customer email address") order_id: Option\[String\] @doc("Exact order ID") limit: Int \= 10 @doc("Max results, 1-100") } output: \[OrderSummary\] effect: \[DB\] capability: .read_only fn run(self, input: SearchOrders.Input) \-\> \[OrderSummary\] effect \[DB\] { DB.query( "SELECT \* FROM orders WHERE email \= $1 OR id \= $2 LIMIT $3", \[input.email, input.order_id, input.limit\] ) } } |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **6.2 Agents as Typed Actors**

An agent is an actor backed by an LLM reasoning loop. The compiler enforces that the agent's tool set is fully typed, that the LLM effect is handled by a provider, and that all tool calls produce auditable traces.

| agent OrderAgent { model: "claude-sonnet-4-6" system: "You are a helpful order management assistant." tools: \[SearchOrders, CancelOrder, RefundOrder\] // max_turns prevents infinite loops; budget_tokens limits cost config { max_turns: 10 budget_tokens: 8000 temperature: 0.2 } } // Spin up an agent actor; chat sends a message and awaits a structured reply let agent_ref \= spawn OrderAgent() let reply \= agent_ref.chat("Refund order \#ORD-4821 for customer@example.com") |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **6.3 MCP Server Declaration**

An MCP server is declared at the module level. The compiler generates the full MCP JSON-RPC handler, capability negotiation, and tool registration from the mcp block.

| mcp OrderServer { name: "order-service" version: "1.0.0" // expose these tools over MCP tools: \[SearchOrders, CancelOrder, RefundOrder\] // resources expose raw data without tool invocation resources: \[ Resource.file("schema", path: "./schema.json"), Resource.dynamic("recent_orders", fn() \=\> DB.query("SELECT ... LIMIT 20")) \] transport: .stdio // or .http(port: 8080\) auth: .api_key // or .none for local use } // Compile: yoru build \--target mcp src/order_server.yr // Produces a self-contained MCP server binary |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **7\. Backend Service Primitives**

## **7.1 The service Keyword**

REST and gRPC endpoints are declared as typed services. The compiler generates HTTP router bindings, OpenAPI specs, and (for gRPC) protocol buffer message types from object declarations. No separate proto files, no code generation step.

| service UserAPI { prefix: "/v1/users" middleware: \[AuthMiddleware, RateLimiter(rps: 1000)\] GET "/" \-\> \[UserSummary\] effect \[DB\] fn list(req: Request) \-\> \[UserSummary\] { DB.query("SELECT id, email FROM users LIMIT 100") } POST "/" \-\> User body: CreateUserRequest effect \[DB, Log\] fn create(req: Request, body: CreateUserRequest) \-\> User { let user \= DB.insert(body.into_user())? Log.info("user_created", { id: user.id }) user } GET "/{id}" \-\> User effect \[DB\] fn get(req: Request, id: String) \-\> Result\[User, NotFound\] { DB.find(User, id) ?? Err(NotFound) } } // gRPC variant — same syntax, compiler emits proto3 \+ server stubs service UserRPC : grpc { package: "user.v1" rpc GetUser(GetUserRequest) \-\> User effect \[DB\] rpc StreamUsers(Empty) \-\> Stream\[User\] effect \[DB\] // server-side streaming } |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **7.2 Database Capabilities**

Database access is scoped to a capability — a value provided by the runtime that grants access to a specific connection pool. The compiler enforces that no database call escapes outside a region where a DB capability is in scope, making resource leaks and test-time database calls impossible to compile.

| // DB is provided via effect handling, not a global singleton let result \= handle(DB) { using: Postgres.pool(url: env("DATABASE_URL"), max_conns: 20\) transaction: .auto_commit } in { let user \= DB.find(User, user_id)? let orders \= DB.query("SELECT ... WHERE user_id \= $1", \[user.id\]) { user, orders } } |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **8\. Type System**

## **8.1 Structural Typing with Effect Rows**

Yoru uses structural typing for protocols (like TypeScript's interfaces or Go's implicit interfaces) combined with _row polymorphism_ for effects. A function can be polymorphic over which effects it uses, enabling generic higher-order functions over effect-ful computations.

| // Effect-polymorphic higher-order function // \<E\> is an effect row variable — caller determines which effects run fn map_effect\[A, B, E\](xs: \[A\], f: fn(A) \-\> B effect \[E\]) \-\> \[B\] effect \[E\] { xs.map(f) } // Works with any effect combination the caller provides let users \= map_effect(ids, fetch_user) // E inferred as \[HTTP\] let rows \= map_effect(records, parse) // E inferred as \[DB\] |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **8.2 Sum Types and Pattern Matching**

| enum PipelineEvent { Record(data: val Record) Error(cause: PipelineError, record: Option\[val Record\]) Checkpoint(offset: Int) EndOfStream } fn handle_event(ev: PipelineEvent) \-\> Void effect \[Log, DB\] { match ev { Record(data) \=\> DB.upsert(data) Error(cause, Some(rec)) \=\> { Log.warn("pipeline_error", { cause, record_id: rec.id }) DB.insert_dead_letter(rec, cause) } Error(cause, None) \=\> Log.error("unattributed_error", { cause }) Checkpoint(offset) \=\> DB.save_checkpoint(offset) EndOfStream \=\> Log.info("pipeline_complete", {}) } } |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **8.3 Result Types and the ? Operator**

| // Result\[T, E\] is a core type, not a library fn process(record: val Record) \-\> Result\[Row, ProcessError\] effect \[DB, HTTP\] { let validated \= Validator.check(record)? // ? unwraps Ok or early-returns Err let enriched \= Enricher.enrich(validated)? // chains cleanly let row \= Mapper.to_row(enriched) Ok(row) } |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |

# **9\. Runtime Architecture**

## **9.1 Execution Model**

| Component                 | Description                                                                                   |
| :------------------------ | :-------------------------------------------------------------------------------------------- |
| Green threads (fibers)    | M:N scheduled over OS threads; default for all actors and service handlers                    |
| Work-stealing scheduler   | Per-OS-thread run queues; idle threads steal from busy ones (Go-inspired)                     |
| Tracing GC (default)      | Per-actor heap; actors may be collected independently — no stop-the-world                     |
| Arena allocation (opt-in) | Mark a region as arena: all allocations inside freed in one shot — critical for ETL hot paths |
| NUMA-aware pinning        | Actors may be pinned to specific NUMA nodes for latency-sensitive workloads                   |

## **9.2 Compilation Roadmap**

| Phase         | Description                                                                                               | Target Use                                       |
| :------------ | :-------------------------------------------------------------------------------------------------------- | :----------------------------------------------- |
| Phase 0 (now) | Tree-walking interpreter on Go runtime; correct semantics, no optimization                                | Exploratory development, rapid prototyping       |
| Phase 1       | Bytecode compiler \+ VM (Crystal or Go); effect type checking, actor scheduling                           | Production services, alpha ETL workloads         |
| Phase 2       | LLVM IR emission; ahead-of-time compilation; capability-based memory model                                | High-performance ETL, latency-sensitive services |
| Phase 3       | Profile-guided optimization; WASM target for browser-side agents; GPU offload for LLM pre/post processing | Full production                                  |

# **10\. Complete Program Examples**

## **10.1 Full ETL Pipeline with Dead-Letter Handling**

| import yoru.pipeline.\* import yoru.db.\* import yoru.log.\* object HL7Message { raw: Bytes, source: String, received_at: Timestamp } object FHIRResource { id: String, resource_type: String, data: val JSON } tool ValidateHL7 { description: "Validates an HL7 v2.x message against schema" input { raw: Bytes } output: Result\[HL7Message, ValidationError\] effect: \[\] fn run(self, i: ValidateHL7.Input) \-\> Result\[HL7Message, ValidationError\] { HL7Parser.validate(i.raw) } } pipeline HL7ToFHIR { source: Kafka.stream(topic: "hl7-ingest", group: "fhir-pipeline") | \> transform: ValidateHL7.run partition: 4 | \> transform: HL7Parser.parse partition: 4 | \> transform: FHIRMapper.convert partition: 4 | \> sink: FHIRStore.upsert on_error: .dead_letter_queue( topic: "hl7-dlq", max_retries: 3, backoff: .exponential(base: 1s, max: 60s) ) checkpoint: .every(500.records) metrics: .prometheus(port: 9090\) } fn main() \-\> Void effect \[IO, DB, Log\] { Log.info("starting HL7→FHIR pipeline", {}) HL7ToFHIR.run() } |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ | ------------------------------------------ | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

## **10.2 Autonomous Agent with MCP**

| import yoru.agent.\* import yoru.mcp.\* // Tools tool GetPatientRecord { description: "Fetches a patient's clinical record by MRN" input { mrn: String @doc("Medical Record Number") } output: Result\[PatientRecord, NotFound\] effect: \[DB\] capability: .phi_read // capability required in scope to call this tool fn run(self, i: GetPatientRecord.Input) \-\> Result\[PatientRecord, NotFound\] effect \[DB\] { DB.find(Patient, i.mrn) } } tool SummarizeRecord { description: "Generates a clinical summary using LLM" input { record: val PatientRecord } output: String effect: \[LLM\] fn run(self, i: SummarizeRecord.Input) \-\> String effect \[LLM\] { LLM.complete("Summarize this patient record:\\n" \+ i.record.to_text()) } } // Agent agent ClinicalAssistant { model: "claude-sonnet-4-6" system: "You are a clinical decision support assistant. Be precise and cite record IDs." tools: \[GetPatientRecord, SummarizeRecord\] config { max_turns: 8, budget_tokens: 4000, temperature: 0.1 } } // MCP Server exposing the agent mcp ClinicalMCPServer { name: "clinical-assistant" version: "1.0.0" tools: \[GetPatientRecord, SummarizeRecord\] transport: .http(port: 3000\) auth: .jwt(audience: "clinical-tools") } fn main() \-\> Void effect \[IO, DB, LLM, Log\] { ClinicalMCPServer.start() Log.info("MCP server started", { port: 3000 }) } |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **11\. Syntax Quick Reference**

## **11.1 Keywords**

| Keyword                 | Purpose                                                          |
| :---------------------- | :--------------------------------------------------------------- |
| object                  | Named record type (data holder)                                  |
| blueprint               | Generic/parameterized object template                            |
| actor                   | Object with message-receive loop and isolated turn semantics     |
| agent                   | Actor backed by an LLM reasoning loop                            |
| tool                    | Typed function exposed to agents/MCP with auto-generated schema  |
| mcp                     | MCP server declaration                                           |
| service                 | REST or gRPC service with typed routes                           |
| pipeline                | Typed ETL pipeline with declarative parallelism and fault policy |
| protocol                | Behavioral contract (like interface/trait)                       |
| impl                    | Protocol implementation for an object                            |
| effect                  | Declare a new effect type                                        |
| handle                  | Effect handler block                                             |
| stream                  | Lazy, async sequence type                                        |
| match                   | Exhaustive pattern matching                                      |
| spawn                   | Start a new actor or task                                        |
| receive                 | Message handler inside an actor                                  |
| fn                      | Function declaration                                             |
| let / mut               | Immutable / mutable binding                                      |
| iso/ref/val/box/tag/trn | Reference capability annotations                                 |

## **11.2 Operators**

| Operator | Meaning                                        |
| :------- | :--------------------------------------------- | -------------------------- |
| \<-      | Send message to actor (async, fire-and-forget) |
| ?        | Propagate Err from Result (like Rust's ?)      |
|          | \>                                             | Pipeline stage composition |
| ??       | Unwrap Ok or provide default / Err alternative |
| \=\>     | Match arm body / lambda shorthand              |
| ...      | Spread/rest pattern in destructuring           |

# **12\. Design Decisions and Trade-offs**

| Why No Inheritance? The research literature is clear (Flageol et al. 2023; Gamma et al. GoF) that inheritance is a weak form of code reuse that creates deep coupling between base and derived types. Every serious modern OOP system (Rust traits, Go interfaces, Swift protocols, Kotlin data classes) has moved away from it. Yoru makes the same choice but with explicit delegation for the 20% of use cases where "is-a" relationships genuinely model the domain. |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

| Why Algebraic Effects Instead of async/await? async/await (Haskell do-notation, C\# 5.0, Python 3.5, Rust) requires coloring every function. Algebraic effects (Koka, OCaml 5, Effekt lang) are strictly more expressive and do not color the call graph. The Structured Asynchrony paper (Leijen, Microsoft Research 2018\) shows that full async/await semantics — including cancellation and timeout — can be implemented as a library on top of algebraic effects, but not vice versa. |
| :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

| Why Reference Capabilities? Go's "share memory by communicating" is aspirational advice, not an enforcement mechanism. Rust's borrow checker enforces uniqueness but has a steep learning curve and no actor story. Pony's reference capabilities are the only production language feature that proves data-race freedom at compile time without forcing the programmer into a borrow-checker mental model. Yoru adopts a simplified, 6-capability subset (dropping Pony's more esoteric combinations). |
| :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |

| Why Interpreted First? Crystal proves that a language with excellent ergonomics and a growing ecosystem can begin interpreted (via Ruby or an AST interpreter) and later compile to native. Building the type checker, effect inference engine, and actor scheduler before committing to an IR reduces the cost of iteration. Yoru Phase 0 targets a Go runtime because Go's goroutine scheduler and garbage collector are well-suited to hosting a green-thread interpreter. |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |

# **13\. Feature Comparison**

| Feature                    | Go  | Python | Elixir | Pony | Koka | Yoru |
| :------------------------- | :-- | :----- | :----- | :--- | :--- | :--- |
| True structural OOP        | \~  | \~     | \~     | \~   | ✓    | ✓    |
| Reference capabilities     | ✗   | ✗      | ✗      | ✗    | ✓    | ✓    |
| Algebraic effects          | ✗   | ✗      | ✗      | part | ✗    | ✓    |
| Native actor model         | ✗   | ✗      | ✓      | ✓    | ✓    | ✓    |
| First-class pipelines      | \~  | ✗      | ✗      | \~   | ✗    | ✓    |
| Native tool/agent/MCP      | ✗   | ✗      | ✗      | ✗    | ✗    | ✓    |
| Effect-typed DB/HTTP calls | ✗   | ✗      | ✗      | ✗    | ✗    | ✓    |
| Zero function coloring     | ✓\* | ✗      | ✓      | ✓    | ✓    | ✓    |
| No GIL                     | ✓   | ✗      | ✓      | ✓    | ✓    | ✓    |
| Supervision trees          | ✗   | ✗      | ✓      | ✓    | ✓    | ✓    |
| Native gRPC/REST service   | ✓   | ✗      | ✗      | ✗    | ✗    | ✓    |
| Interpreted mode available | ✗   | ✓      | ✗      | ✓    | ✓    | ✓    |

_✓ \= full support \~ \= partial/library-level ✗ \= not available part \= research prototype only_

_\* Go goroutines have no function coloring for concurrency, but gRPC/HTTP handlers still require explicit async patterns._

# **14\. Implementation Roadmap**

## **Year 1 — Foundation**

- Lexer, parser, and AST for core syntax (objects, protocols, fn, match, effects)

- Type inference engine with effect row polymorphism

- Reference capability checker (static analysis pass)

- Tree-walking interpreter hosted on Go runtime

- Actor scheduler with Isolated Turn enforcement

- pipeline DSL with data parallelism (partition:) and back-pressure

## **Year 2 — Backend Primitives**

- service keyword with REST codegen (HTTP router \+ OpenAPI)

- service grpc with proto3 emission and stub generation

- tool and agent keywords with LLM provider adapters (Anthropic, OpenAI)

- mcp server declaration with stdio and HTTP transports

- DB effect with Postgres, MySQL, and SQLite handlers

- Supervision tree implementation (OTP-inspired)

## **Year 3 — Performance**

- Bytecode compiler \+ stack-based VM (Crystal or Zig)

- LLVM IR emission for ahead-of-time compilation

- Arena allocator for hot ETL paths

- Profile-guided effect handler inlining

- WASM target for in-browser agent runtimes

# **15\. Conclusion**

Yoru is a bet that the next decade of backend infrastructure will be defined by three converging forces: _agentic workloads_ (LLMs calling tools, composing agents, running autonomously), _heterogeneous pipelines_ (real-time and batch ETL coexisting with inference), and _extreme fault-tolerance requirements_ (medical data, financial transactions, autonomous decisions). No current language addresses all three at the language level. Yoru does.

The design is not a revolution from thin air — it is a deliberate synthesis of the best ideas from 40 years of programming language research: Hewitt's actors, Plotkin's algebraic effects, Pony's reference capabilities, Erlang's supervision trees, and the emerging consensus around typed tool/agent protocols represented by MCP. The result is a language where _the type system prevents the bugs that kill production systems_ — data races, unhandled errors, tool schema mismatches, uncancelled goroutines, uncapped resource consumption — while remaining ergonomic enough for a skilled backend engineer to be productive in a week.

Like Go's channels, like Rust's borrow checker, like Erlang's "let it crash" — the best language features feel inevitable in retrospect. Yoru's algebraic effects, reference capabilities, and native agent primitives aim to feel the same way in ten years.

夜

_"In the night, things become clear that daylight obscures."_
