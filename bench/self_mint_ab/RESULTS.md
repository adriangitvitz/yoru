# A/B Benchmark — Self-Minting Agent Tools

**Question.** Does an LLM agent burn fewer tokens minting a missing tool
in Yoru than in Python, when both target the same model and endpoint?

**Setup.** Same model on both arms — `anthropic/claude-sonnet-4.5` via
OpenRouter. Same agent loop pattern: one meta-tool that registers new
tools at runtime. Same task wording. Sonnet's responses are mostly
deterministic at temperature 0, so 3 runs per cell suffice to see the
real numbers.

The Yoru arm uses `define_tool(source)` — the model writes a Yoru
`tool { ... }` declaration; the runtime derives the JSON Schema from
the declared types. The Python arm uses `define_python_tool(name,
description, parameters, code)` — the model writes the Python source
AND a hand-written JSON Schema for parameters.

## Task 1 — Simple tool (single primitive arg)

> "Read /tmp/.../secret.txt and tell me the secret word. You have
> only DefineTool — mint a ReadFile tool, then call it."

| | Turns | Input tokens (avg) | Output tokens (avg) | Total |
|---|---|---|---|---|
| **Yoru** | 3 | 3,658 | 252 | **3,910** |
| **Python** | 3 | 3,458 | 375 | **3,833** |
| Δ (Yoru − Python) | 0 | +200 | −123 | **+77 (Python wins by 2%)** |

Yoru pays a system-prompt tax: the model doesn't know Yoru syntax from
training, so the prompt embeds a tutorial template (~200 tokens worth).
Python wins this round because the trivial schema (one string param)
is too small to overcome the tutorial cost.

## Task 2 — Tagged-union tool (list of `anyOf` variants)

> "Apply 3 patch ops in order — Replace, Insert, Delete — to this
> 5-line text. Mint a tool that takes the text plus a list of patch
> operations and runs them in sequence."

| | Turns | Input tokens (avg) | Output tokens (avg) | Total |
|---|---|---|---|---|
| **Yoru** | 3 | 5,268 | 648 | **5,916** |
| **Python** | 3 | 4,912 | 1,065 | **5,977** |
| Δ (Yoru − Python) | 0 | +356 | **−417** | **−61 (Yoru wins by 1%)** |

The crossover. Same model, same loop, same outcome — but Yoru's
auto-derived schema for `[PatchOp]` is the difference. Python has to
spell out `anyOf` with three branches by hand; Yoru's tagged-enum
declaration is dense and the runtime emits the JSON Schema for free.

## What the numbers actually say

**Yoru's output tokens are consistently 60% of Python's:**

| Task | Yoru out | Python out | Yoru/Python |
|---|---|---|---|
| Simple | 252 | 375 | 0.67 |
| Complex | 648 | 1,065 | 0.61 |

That's the structural win. **The schema isn't free in Python — the
model writes it every time.** Yoru derives it from types, so the
output the model has to produce is shorter at every tool-mint event.

**Yoru's input tokens are consistently ~200–360 higher.**

That's the language-tutorial tax. It hits the input side because the
template lives in the system prompt, which gets re-sent every turn.
It's paid per session, regardless of how many tools the model mints.

**Implication.** For a *one-shot* task the costs roughly cancel. For
a *multi-task* session — where the tutorial is amortized but every
new tool mint pays Python's schema cost again — Yoru's lead grows
linearly with each tool minted.

## What this benchmark doesn't measure

- **Reliability.** Both arms succeeded on both tasks at 3 turns each.
  Sonnet is fluent enough in both languages that error-recovery loops
  didn't fire.
- **Safety.** Same. No destructive ops, no path escapes, no surprises.
- **Realistic complexity.** Two tools is not many. Production agents
  mint dozens. The output-token gap would widen at scale.
- **Multi-task amortization.** A single chat session here. The
  tutorial-cost narrative is testable but untested by this run.
- **Model-vs-model.** Sonnet on both sides. A weaker model might pay
  a higher Yoru tax (more recovery loops from getting syntax wrong)
  and reverse the picture.

## Reproducing

```sh
export OPENROUTER_API_KEY=...

# Simple task
YORU_AGENT_DEBUG=1 yoru run examples/showcase/self_minting_agent.yr
python3 bench/self_mint_ab/python_agent.py

# Complex task (tagged-union arg)
YORU_AGENT_DEBUG=1 yoru run bench/self_mint_ab/complex_yoru.yr
python3 bench/self_mint_ab/complex_python.py
```

All scripts print per-turn token counts to stderr and the final reply
to stdout. The Yoru side picks up `YORU_AGENT_DEBUG=1` to enable trace
output; the Python side prints unconditionally.

## Honest summary

This is a *narrow* result, not a definitive verdict. On a single task
with simple tools, Python wins by 2%. On a single task with one
tagged-union tool, Yoru wins by 1%. The interesting signal isn't the
totals — it's the **output-token ratio**, which is consistently in
Yoru's favor at ~0.6× because the model produces less code per minted
tool. The structural argument predicted this; the data confirms it at
small scale. Whether it compounds at production scale is the
follow-up to run.
