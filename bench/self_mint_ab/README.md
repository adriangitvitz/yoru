# `bench/self_mint_ab/` — Yoru vs. Python on agent self-minting

See [`RESULTS.md`](./RESULTS.md) for the data + interpretation.

## Files

| File | What it does |
|---|---|
| `python_agent.py` | Python comparator for the simple ReadFile task. Uses OpenRouter directly via `urllib`, no SDK dependency. |
| `complex_python.py` | Python comparator for the tagged-union PatchOp task. |
| `complex_yoru.yr` | Yoru runner for the complex task (the simple task lives at `examples/showcase/self_minting_agent.yr`). |
| `RESULTS.md` | Numbers + analysis. |

## Run

Set your key once:

```sh
export OPENROUTER_API_KEY=...
```

### Simple task

```sh
YORU_AGENT_DEBUG=1 yoru run examples/showcase/self_minting_agent.yr
python3 bench/self_mint_ab/python_agent.py
```

### Complex task

```sh
YORU_AGENT_DEBUG=1 yoru run bench/self_mint_ab/complex_yoru.yr
python3 bench/self_mint_ab/complex_python.py
```

Each side prints per-turn token usage to stderr and a `=== summary ===`
block on completion. Both sides have stable enough outputs at temp=0
that 3 runs is enough to read the signal.

## Why two endpoints aren't used

Both arms hit OpenRouter so the API surface is identical (OpenAI
function-calling format). No SDK quirks, no client-library overhead
to attribute. Sonnet 4.5 is the model on both sides via the
`anthropic/claude-sonnet-4.5` provider ID.

## What's NOT here yet

A larger task suite (10–30 tasks) and per-run variance bounds.
Both would tighten the result if it turns out worth scaling.
