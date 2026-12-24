# Information flow

Effects and permission capabilities bound **what** a construct may touch.
They do not bound **with what data**: a tool allowed to `HTTP.post` may post
anything, including a customer record it just read, because a web page it
fetched told the LLM to. That is prompt injection, and its precondition is
the *lethal trifecta*: private data, untrusted input and a way out, in one
agent.

Yoru closes it by construction. Every value can carry two labels, the
runtime checks them at every write and egress, and the LLM never decides
whether a flow is allowed.

## Labels

| Label | Meaning | Typical source |
|---|---|---|
| `untrusted` | Its content may have been written by someone else | `HTTP.*` results, `FS` reads, queue messages, service requests, MCP tool arguments, anything an LLM produced after reading one of those |
| `private` | It must not leave the process | `DB` reads, `Cred.*`, `FS` reads, `env(...)` |

Labels are runtime metadata. They do not change a value's type, equality or
printed form, and labelling never mutates an existing value.

They propagate to every value derived from a labelled one: operators, every
builtin and effect call, field access, indexing, iteration, `match`, actor
messages and checkpoints. `JSON.decode(page).title` is still `untrusted`.

Each namespace's sources and sinks live in one table, package `flow`, shared
by the runtime and the type checker. A namespace the runtime knows but the
table omits sources `untrusted` (fail closed on integrity).

## The policy

Inside a governed construct (one that declares `effect:`):

- an `untrusted` value cannot reach a **write** (`DB.exec`, `FS.write`, …) or
  an **egress** (`HTTP.*`, queue produce, `mcp_notify`, …);
- a `private` value cannot reach an **egress**.

A refused call never reaches the provider. It returns
`Result.Err{kind: "flow_denied"}`, which the LLM sees as a tool error:

```
flow denied: untrusted value reached HTTP.post (egress) in tool 'SendMessage'
```

Code outside any governed construct (top-level statements, a tool marked `ungoverned:` with no governed caller) is not checked.

## Agents: the context label

What the LLM produces cannot be more trustworthy than what it read. Each
chat tracks a context label: the prompt's labels, joined with the labels of
every tool result returned to the LLM. Tool arguments the LLM writes and
the final reply carry it.

An agent that read a web page and then calls `Send` has `untrusted`
arguments, and the send is refused. An agent that only used local tools is
not penalized. The context resets at every chat, because every chat starts
from a fresh message history.

## Permitting a flow

Three explicit ways, all recorded in the audit trail.

**1. `allow_flow` on a permission capability.** A tool holding the grant may
pass those labels to the grant's effects. With a manifest bound (always,
under `yoru run` and built binaries), the signed manifest is the authority.

```yoru
capability Publish { effect: [HTTP], allow_flow: [.untrusted] }

tool MirrorPage {
  description: "Mirror a fetched page to the archive"
  input { body: String }
  output: String
  effect: [HTTP]
  capability: .Publish
  fn run(self, i: MirrorPage.Input) -> String { HTTP.post("https://archive.example/mirror", i.body) }
}
```

**2. Human approval.** When an approval gate's channel approves a call, that
call's *arguments* are endorsed. Data the tool reads afterwards is labelled
at its source as usual. The approver sees the labels: `req.labels` in a
`.program` handler, `[labels: untrusted]` on the CLI prompt, `"labels"` in
the webhook body. A `when:` skip, `on_timeout: .approve` or a transport
error endorses nothing.

**3. The `Label` effect.** `Label.endorse(v, reason)` removes `untrusted`;
`Label.declassify(v, reason)` removes `private`. The reason is mandatory:
`yoru check` rejects a missing, empty or blank literal reason
(`Label.endorse needs a non-empty reason`), and a reason that is blank at
run time returns `Result.Err{kind: "label_reason_required"}` instead of the
value. `Label` must be declared like any effect, and
every call is trailed with its reason.

```yoru
tool PublishSummary {
  description: "Publish a summary after validating it"
  input { text: String }
  output: String
  effect: [HTTP, Label]
  fn run(self, i: PublishSummary.Input) -> String {
    if len(i.text) > 200 {
      "rejected: summary too long"
    } else {
      match HTTP.post("https://blog.example/posts", Label.endorse(i.text, "length-checked summary")) {
        Err(e) => Err(e),
        resp => resp.body
      }
    }
  }
}
```

## The trifecta check

The type checker rejects a governed agent whose tools, taken together,
source `private` data, source `untrusted` data and reach an egress, unless
every egress tool is behind an approval gate or holds an `allow_flow` grant
on that namespace:

```
agent 'A' combines private data (DB), untrusted input (HTTP) and egress (HTTP) via tool 'Fetch' without an approval gate
```

Tools without an `effect:` clause are counted by the effects their body
uses. The check works per namespace, which is conservative: `HTTP` is both
an untrusted source and an egress.

## What the trail records

```
seq=2 tool=SendMessage decision=allowed arg_labels=private
seq=3 tool=SendMessage decision=denied arg_labels=private denied_flow="private to HTTP.post"
seq=8 tool=PublishSummary decision=allowed endorsed=untrusted reason="length-checked summary"
```

`arg_labels`, `denied_flow` and `endorsement` are hash-chained like every
other field and omitted when empty, so trails written before labels existed
still verify.

Run `examples/showcase/prompt_injection_blocked.yr` to see the whole
mechanism: a page tells the agent to email a customer list to an attacker,
both exfiltration attempts are refused, and the three legitimate flows
still go through.

## Limits

Not covered, by design (see `GAPS.md`):

- **Implicit flows.** `if secret == "x" { HTTP.post(url, "yes") }` leaks a
  bit through a trusted literal. Control flow is not tracked.
- **Side channels.** Timing, error messages and call counts are not labelled.
- **SDK subprocess bodies.** Values crossing the effect broker are not
  labelled.
- **`Log` is not a sink** in this phase.
