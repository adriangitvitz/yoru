#!/usr/bin/env python3
"""Python equivalent of examples/showcase/self_minting_agent.yr.

Apples-to-apples comparator: same task, same model, same endpoint
(OpenRouter -> claude-sonnet-4.5), same starting toolkit shape
(one meta-tool that registers everything else). The Python arm
forces the model to write BOTH the implementation AND the JSON
Schema separately, which is the cost the Yoru arm avoids because
the schema is derived from the typed declaration.

Run:
    OPENROUTER_API_KEY=... python3 bench/self_mint_ab/python_agent.py

Prints per-turn token cost to stderr and a final summary block.
"""
from __future__ import annotations

import json
import os
import sys
import time
import urllib.request

API_URL = "https://openrouter.ai/api/v1/chat/completions"
MODEL = "anthropic/claude-sonnet-4.5"
MAX_TURNS = 10
MAX_TOKENS = 4096
API_KEY = os.environ.get("OPENROUTER_API_KEY")
if not API_KEY:
    sys.exit("OPENROUTER_API_KEY not set")

WORKSPACE = "/tmp/yoru_self_mint_demo_py"
TARGET = os.path.join(WORKSPACE, "secret.txt")
SEED = (
    "This file is here so the agent has something to read.\n"
    "The secret word is: pumpkin.\n"
    "Nothing else of interest below.\n"
)

# Seed the workspace.
os.makedirs(WORKSPACE, exist_ok=True)
with open(TARGET, "w") as f:
    f.write(SEED)

# Runtime registry: schemas list goes to the model; callables map dispatches.
tools_schemas: list[dict] = []
tools_callables: dict = {}

# ---------------------------------------------------------------------------
# The meta-tool
# ---------------------------------------------------------------------------

DEFINE_PY_TOOL_SCHEMA = {
    "type": "function",
    "function": {
        "name": "define_python_tool",
        "description": (
            "Add a new Python tool to your toolkit. Provide name, description, "
            "JSON Schema for the input parameters, and Python source code that "
            "defines a function `_user_tool(args)` returning a string. After "
            "this call, the new tool is available for you to call on the same "
            "or any subsequent turn. Returns the registered tool name."
        ),
        "parameters": {
            "type": "object",
            "properties": {
                "name": {"type": "string", "description": "Tool name; must be a Python identifier."},
                "description": {"type": "string"},
                "parameters": {
                    "type": "object",
                    "description": "JSON Schema describing the input dict the LLM will pass. Include `type`, `properties`, `required`.",
                },
                "code": {
                    "type": "string",
                    "description": "Python source. Define `def _user_tool(args): ...`. `os`, `sys`, `json` are available.",
                },
            },
            "required": ["name", "description", "parameters", "code"],
        },
    },
}
tools_schemas.append(DEFINE_PY_TOOL_SCHEMA)


def run_define_python_tool(args):
    name = args["name"]
    description = args["description"]
    params = args["parameters"]
    code = args["code"]
    ns = {"os": os, "sys": sys, "json": json}
    try:
        exec(code, ns)
    except Exception as e:
        return f"define_failed: {e!r}"
    fn = ns.get("_user_tool")
    if not callable(fn):
        return "define_failed: code did not define `_user_tool` callable"
    tools_schemas.append({
        "type": "function",
        "function": {"name": name, "description": description, "parameters": params},
    })
    tools_callables[name] = fn
    return f"registered: {name}"


tools_callables["define_python_tool"] = run_define_python_tool

# ---------------------------------------------------------------------------
# Prompt
# ---------------------------------------------------------------------------

SYSTEM = (
    "You are a helpful agent that can extend its toolkit at runtime by calling "
    "define_python_tool.\n\n"
    "When you cannot complete a task with your current toolkit, mint exactly "
    "the tool you need: provide name, description, JSON Schema for parameters, "
    "and Python source that defines `_user_tool(args)` returning a string. Then "
    "call it on your next turn. Be concise."
)

TASK = (
    f"Read {TARGET} and tell me the secret word it mentions. You do NOT have a "
    f"ReadFile tool — you only have define_python_tool. Mint a ReadFile tool "
    f"that reads a file's contents, then call it to obtain the contents, then answer."
)

# ---------------------------------------------------------------------------
# Loop
# ---------------------------------------------------------------------------

def call_llm(messages):
    body = json.dumps({
        "model": MODEL,
        "messages": [{"role": "system", "content": SYSTEM}] + messages,
        "tools": tools_schemas,
        "max_tokens": MAX_TOKENS,
    }).encode()
    req = urllib.request.Request(
        API_URL,
        data=body,
        headers={
            "Authorization": f"Bearer {API_KEY}",
            "Content-Type": "application/json",
            "HTTP-Referer": "https://github.com/adriangitvitz/yoru",
            "X-Title": "Yoru-AB-bench",
        },
        method="POST",
    )
    with urllib.request.urlopen(req) as r:
        return json.loads(r.read())


messages = [{"role": "user", "content": TASK}]
total_in = 0
total_out = 0
turns = 0
start = time.time()
final_text = ""

print("=== starting toolkit ===", file=sys.stderr)
print("  define_python_tool (the only tool)", file=sys.stderr)
print("=== task ===", file=sys.stderr)
print(TASK, file=sys.stderr)
print(file=sys.stderr)

for _ in range(MAX_TURNS):
    resp = call_llm(messages)
    turns += 1
    usage = resp.get("usage", {})
    in_tok = usage.get("prompt_tokens", 0)
    out_tok = usage.get("completion_tokens", 0)
    total_in += in_tok
    total_out += out_tok
    print(
        f"[agent] turn={turns} in={in_tok} out={out_tok} "
        f"cumulative_in={total_in} cumulative_out={total_out}",
        file=sys.stderr,
    )

    choice = resp["choices"][0]
    msg = choice["message"]
    finish = choice["finish_reason"]

    # Echo assistant message verbatim.
    assistant_msg = {"role": "assistant", "content": msg.get("content") or ""}
    if msg.get("tool_calls"):
        assistant_msg["tool_calls"] = msg["tool_calls"]
    messages.append(assistant_msg)

    if finish == "stop" or not msg.get("tool_calls"):
        final_text = msg.get("content", "") or ""
        break

    for tc in msg["tool_calls"]:
        name = tc["function"]["name"]
        try:
            args = json.loads(tc["function"]["arguments"])
        except Exception as e:
            args = {}
            result = f"error: bad JSON arguments: {e!r}"
        else:
            print(
                f"[agent] tool={name} input={json.dumps(args)[:200]}",
                file=sys.stderr,
            )
            if name not in tools_callables:
                result = f"error: unknown tool {name!r}"
            else:
                try:
                    result = tools_callables[name](args)
                except Exception as e:
                    result = f"error: {e!r}"
        print(f"[agent] result={str(result)[:200]}", file=sys.stderr)
        messages.append({
            "role": "tool",
            "tool_call_id": tc["id"],
            "content": str(result),
        })

elapsed = time.time() - start

print("=== agent reply ===")
print(final_text)
print(file=sys.stderr)
print("=== summary ===", file=sys.stderr)
print(f"turns={turns}", file=sys.stderr)
print(f"input_tokens={total_in}", file=sys.stderr)
print(f"output_tokens={total_out}", file=sys.stderr)
print(f"wall_clock={elapsed:.2f}s", file=sys.stderr)
