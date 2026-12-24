# Capability scoping

A **permission capability** is a named grant that a tool must hold at call
time. Calling the tool without it returns
`Result.Err{kind: "capability_denied"}`. This is how you safely expose
privileged tools to agents: declare the grant, require it on the tool, then
grant it only inside a handler that has authenticated the caller.

> Permission capabilities are distinct from the `iso`/`val`/`ref` **reference
> capabilities**, which govern data-race safety, not permissions. See
> [Governance runtime](../governance.md) for the full model.

## Declaring a grant and requiring it

A capability is declared once as a top-level grant. The grant must authorize
every effect the tools that hold it declare — so a tool that performs `DB`
must hold a grant whose effect set includes `DB`:

```yoru
capability admin_write { effect: [DB] }

tool ArchiveRecord {
  description: "Archive a record to the persistent store."
  input { id: String, data: String }
  output: String
  capability: [.admin_write]   // may also be a single `.admin_write`
  effect: [DB]

  fn run(self, i: ArchiveRecord.Input) -> String {
    DB.execute("INSERT INTO archive (id, data) VALUES (?, ?)", [i.id, i.data])
  }
}
```

A grant may also be **authority-only** (`capability gate {}`) — it authorizes
no effects and exists purely as a runtime gate for a tool that declares no
effects of its own.

Calling `ArchiveRecord.run(...)` from a context that does **not** hold
`admin_write` returns `Result.Err{kind: "capability_denied"}`. A tool that
declares multiple capabilities requires **all** of them to be granted.

## Granting a capability

Use the `with_capability` builtin:

```yoru,ignore
let ok = with_capability("admin_write", fn() => ArchiveRecord.run(id: "r-1", data: "…"))
```

`with_capability` takes the grant name as a string and a zero-argument lambda.
The capability is on the call stack only for the duration of the lambda; nested
calls preserve outer capabilities additively.

The name **must be a declared grant** — `with_capability` fails closed on an
undeclared name with `Result.Err{kind: "capability_undeclared"}`. This is
deliberate: it prevents granting an ad-hoc string the static model never
authorized.

## Composability: one agent, different blast radius per route

```yoru,ignore
// /public/* — no privileged capability in scope
fn public_handler(req: Request) -> Response { my_agent.chat(req.body) }

// /admin/* — same agent, admin capability lit up
fn admin_handler(req: Request) -> Response {
  with_capability("admin_write", fn() => my_agent.chat(req.body))
}
```

Identical agent declaration, different blast radius per route. Because an LLM
can call a tool at any moment during reasoning, the check happens at the call
site, not at compile time.

## What gets checked, and when

- **Compile time.** A tool's declared effects must be a subset of what its
  declared capabilities authorize; referencing an undeclared grant is a
  compile error.
- **Runtime.** The tool gate requires every declared capability to be granted;
  `with_capability` refuses an undeclared name. Every allow/deny is recorded to
  the [audit trail](../governance.md) when it is enabled.

## Failure mode

```yoru,ignore
let result = ArchiveRecord.run(id: "r-1", data: "…")   // no capability granted
match result {
  Err(e) if e.kind == "capability_denied" => "denied"
  r => "ok: " + to_string(r)
}
```

The error includes the capability name in `e.message`, so logs and error
responses can point at the exact missing permission.
