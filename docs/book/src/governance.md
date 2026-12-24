# Governance runtime

Yoru's defensible angle is **decision-level audit and governance enforced by
the substrate, provable by construction** — not a policy layer the agent is
trusted to call. It answers one question precisely:

> **What did the agent do, under what authority — provably?**

It does **not** answer "why did the LLM pick tool A over tool B" — that is
model interpretability, and it is explicitly out of scope. The governance
runtime records *what ran, from which available set, under which granted
permission, performing which declared effect, with which approval outcome*,
and proves the static declaration matched the runtime behavior.

The whole system composes through one model — the effect + capability *type*
of a construct — across seven layers:

```
declare  → effects on every tool / agent / pipeline / service
authorize → permission capabilities (a named grant over an effect set)
sign      → a versioned, Ed25519-signed manifest emitted at build
record    → an append-only, hash-chained audit trail of every action
bind      → the runtime loads the manifest and FAILS CLOSED on divergence
endure    → checkpoint/resume of the serializable data subset
adopt     → author tools in Python/TS; effects route back through the gate
```

## Two things called "capability"

Yoru uses the word *capability* for two unrelated concepts. They are kept
strictly separate:

| Concept | What it is | Governs? |
|---|---|---|
| **Reference capability** (`iso` / `trn` / `ref` / `val` / `box` / `tag`) | Pony-style aliasing/mutation discipline — **data-race safety** | No — memory safety only |
| **Permission capability** (`capability Name { effect: [...] }`) | An unforgeable named grant authorizing a set of effects/actions | **Yes** — the governance model |

In governance contexts the bare word "capability" always means a **permission
capability**. The memory-safety modes are always called **reference
capabilities**.

## Declaring effects (layer 1)

Every tool must declare the effects it may perform. A tool with no `effect:`
clause does not compile:

```
tool 'T' must declare its effects (effect: [...]) or opt out with ungoverned: "<reason>"
```

`effect: []` is a real declaration — the tool may perform no effect, and any
effect its body reaches is a compile error and a runtime fault. The only way
out is explicit: `ungoverned: "<reason>"`. The reason is mandatory and is
recorded in the signed manifest, so every exception is reviewable. Tools minted
at runtime with `define_tool` can never opt out.

Agents, pipelines and services remain **opt-in by declaration**: without an
`effect:` clause they impose no ceiling of their own, but every tool they call
is still governed.

```yoru
tool Fetch {
  description: "Fetch a URL and return its body."
  input { url: String }
  output: String
  effect: [HTTP, JSON]
  fn run(self, i: Fetch.Input) -> String {
    match HTTP.get(i.url) {
      Err(e) => Err(e),
      resp => to_string(JSON.get(JSON.decode(resp.body) ?? nil, "body"))
    }
  }
}
```

The typechecker verifies `used ⊆ declared` on the tool's `run` body, each
`pipeline` stage transform, each `service` route handler, and an `agent`'s
tools (an agent must declare every effect its tools require). An undeclared
effect, or a declared-but-unused one, is a compile error naming the construct.

## Authorizing with permission capabilities (layer 2)

A permission capability is a **named grant over an effect set**, declared once
and referenced by tools/agents. A construct's declared effects must be a
subset of what its capabilities authorize.

```yoru
capability WebRead { effect: [HTTP, JSON] }

tool Fetch {
  description: "Fetch a URL."
  input { url: String }
  output: String
  capability: [.WebRead]      // may also be a single `.WebRead`
  effect: [HTTP, JSON]
  fn run(self, i: Fetch.Input) -> String {
    match HTTP.get(i.url) {
      Err(e) => Err(e),
      resp => to_string(JSON.get(JSON.decode(resp.body) ?? nil, "body"))
    }
  }
}
```

An **authority-only** grant authorizes no effects — it exists purely to gate a
tool at runtime:

```yoru
capability admin_write {}   // gates a privileged tool; authorizes no stdlib effects
```

At runtime the tool gate requires the **full** declared capability set to be
granted (via `with_capability("WebRead", fn() => Fetch.run(...))`), or it
returns `Result.Err{kind: "capability_denied"}`. `with_capability` fails
closed on a name that is not a declared grant
(`Result.Err{kind: "capability_undeclared"}`).

## The manifest (layer 3)

`yoru build` emits `<binary>.manifest.json` beside the binary: a versioned,
Ed25519-signed record of every governed construct's declared effect +
capability sets. It records the *declared* contract (the sets the typechecker
just verified) with deterministic ordering, so the same source yields the same
signed bytes.

```json
{
  "schema_version": "1",
  "constructs": [
    { "kind": "tool", "name": "Fetch",
      "effects": ["HTTP", "JSON"], "capabilities": ["WebRead"] }
  ],
  "capabilities": [ { "name": "WebRead", "effects": ["HTTP", "JSON"] } ],
  "public_key": "…", "signature": "…"
}
```

The signing key comes from `YORU_SIGNING_KEY` (a hex 32-byte Ed25519 seed —
reproducible, deployer-authenticated) or an ephemeral per-build key
(integrity/tamper-evidence). A malformed `YORU_SIGNING_KEY` fails the build
loudly.

## The audit trail (layer 4)

Every governed action appends an entry to an append-only, **hash-chained**
(SHA-256) trail: tool chosen, tools available, effect performed, permission
used or denied, approval outcome, and the factual context in scope (agent,
granted capabilities). Editing, reordering, or dropping any entry breaks the
chain — `Verify()` detects it.

The trail records **what happened and under what authority — never why the
model chose it.** There is no field for prompt, reasoning, or model internals;
a test enforces this by construction. A permission denial is *enforced and
recorded together* — no denial without a record, no record without
enforcement.

Enable it with `YORU_AUDIT=<correlation-id>` on `yoru run`; the trail is
written to `YORU_AUDIT_FILE` (or stderr) on exit.

## Binding static to runtime (layer 5)

Loading a manifest and running a program are two things; binding makes them
one. At startup the runtime loads the manifest (a built binary
`LoadAndVerify`s its signed sidecar against a **baked-in trust anchor** and
exits non-zero on a bad signature, unsupported version, or key mismatch), then
enforces per-construct: a governed tool performing an effect not in its
manifest entry is a **hard fault** (fail closed), recorded to the trail. This
is what turns "we checked at compile time" into "it cannot do otherwise at
runtime."

## Durable execution (layer 6)

`Checkpoint.save(path, value)` / `Checkpoint.load(path)` persist the
**serializable data subset** of a value (primitives + list/map/object/enum/
bytes) in a tagged, deterministic format. Live handles — closures, channels,
actor references — **fail loudly**, never silently drop: a resumed workflow
recovers its *behavior* from the unchanged source and its *data* from the
checkpoint. `Checkpoint` is itself a governed effect, so checkpointing is
effect-checked, capability-gated, and trailed like any other.

## The SDK: author tools in Python (layer 7)

A tool body written in Python (`sdk/python/yoru_sdk.py`) performs no effect
directly; it calls `yoru.effects.<Namespace>.<method>(...)`, which routes each
effect back through the Yoru host over a JSON-line protocol. The host runs
every request through the same effect gate — declared-set check, audit trail,
native provider — so a Python tool is governed exactly like a native one.

## Threat model and honest boundaries

The guarantee is precise, and so are its limits:

- **Manifest tamper-evidence.** A built binary verifies its manifest signature
  against a public key baked into the binary at build. Editing the manifest
  after signing is detectable; the binary fails closed. This does **not**
  claim resistance to a maliciously *recompiled* binary — that is the
  deployer's supply-chain responsibility.
- **Trail tamper-evidence** is hash-chain-local: a post-hoc edit is detectable
  within the trail, but full resistance to a compromised host process requires
  external anchoring (e.g. periodic hash export), which is a deployment
  concern, not a runtime guarantee.
- **"By construction"** means: within a correctly-built, signature-verified
  binary, an undeclared effect or ungranted permission cannot execute. It is a
  property of the substrate, not a promise about the model's choices.
- **SDK sandbox — cooperating, not isolated.** The effect broker gates *Yoru*
  effects, but the current subprocess is **not OS-isolated** — a Python body
  can still make raw syscalls (sockets, files) outside the effect channel. The
  guarantee today is "a *cooperating* SDK tool is governed identically to
  native." True isolation (namespaces/seccomp/container) for
  attacker-controlled code is not yet built. **Do not run untrusted SDK bodies
  under the current sandbox.**
- **Runtime enforcement is transitive.** An effect must be permitted by
  **every** governed construct on the call stack, not just the innermost — so
  a service declaring only `[DB]` cannot perform `HTTP` by delegating it to a
  tool. The outer ceiling binds even when the effect is reached through a
  nested tool call, and a divergence hard-faults naming the frame that
  rejected it. This means a governed construct must declare the union of the
  effects it performs directly *and* those of the tools it invokes — that
  union is the audit contract. (Enforcement frames are pushed at the tool,
  service-handler, and pipeline source/sink level; agents have no
  direct-effect body. The one remaining gap is **pipeline *transform*
  stages**, which run on child interpreters and are checked statically but not
  yet runtime-frame-enforced.)
- **Multi-file programs are statically checked.** Since the
  close-governance-bypasses change, `yoru run` collects every transitive
  import's AST and typechecks all files before any statement executes —
  effect violations in imported tools are caught at check time (exit 2),
  with the runtime manifest binding as backstop. One documented
  limitation: calls through import **aliases** (`B.foo(...)`) resolve at
  runtime, so an effect reached *only* through an alias-qualified call is
  runtime-checked rather than statically caught — the manifest binding
  still hard-faults it, but after evaluation has begun. Unqualified
  cross-file references (the common case) are fully static.

## Out of scope

- **Model interpretability** ("why did the LLM choose tool A") — a property of
  the model, not the substrate.
- **Any healthcare / DICOMweb vertical** — illustrative only; not a shipped
  capability.
