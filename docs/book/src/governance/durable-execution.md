# Durable execution

The audit trail records what a run decided. The **effect journal** records
what came back: the result of every effect call, every LLM completion and
every approval decision. With it, a crashed run resumes without repeating
what it already did, and a past run can be reproduced exactly.

```
YORU_JOURNAL=run.journal yoru run agent.yr     # record
YORU_REPLAY=run.journal  yoru run agent.yr     # replay, then resume live
yoru journal verify run.journal
yoru journal show run.journal
```

Built binaries honor the same variables.

## How replay works

Every entry is keyed by the instance that made the call and its position in
that instance's sequence (`main#3`, `main/agent:Researcher#1#2`). Instance
paths come from deterministic spawn counters, so the same program with the
same inputs produces the same keys.

On replay:

- a call whose key, effect method and argument hash match the journal is
  **served** from it — the provider, the LLM or the approver is not
  contacted;
- a call past the end of the journal runs **live** and is appended to the
  same file — that is how a crashed run resumes;
- a call that does not match stops the run:
  `replay_divergence at main#14: journal has HTTP.get, program asked for HTTP.post`,
  or `arguments of HTTP.get differ from the journal`.

Governance is not replayed, it is re-evaluated: manifest ceilings,
permission capabilities and flow checks run on the replayed path exactly as
live, so a replay cannot launder a decision. Trail entries written while
the journal is being replayed carry `replayed: true`.

## What is and is not journaled

- Effect methods that take a callback (`DB.transaction`, `FS.with_session`)
  are re-executed; the effects inside the callback are journaled.
- Results that cannot be serialized (handles such as `HTTP.client(...)`)
  are re-created live on replay.
- A `Token` or `Secret` result stops the run with
  `journal: cannot record a Token or Secret result`; credentials are never
  written.

## Limits

- **At-least-once.** An effect that ran but whose entry was not yet
  fsynced when the process died runs again on resume.
- **Concurrency inside one instance.** Keys are deterministic per agent,
  actor and the main program. Calls made concurrently by the same instance
  (partitioned pipelines, concurrent service requests) are not ordered and
  can diverge on replay.
- **Output that is not an effect.** Timestamps taken from Go directly and
  interleaving between concurrent actors are not journaled.
