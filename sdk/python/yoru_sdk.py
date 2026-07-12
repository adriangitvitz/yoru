"""Yoru Python SDK — author a governed tool in Python that executes under the
Yoru runtime (governance Item 7).

A tool body written with this SDK performs NO effect directly: it calls
``yoru.effects.<Namespace>.<method>(...)`` which sends a JSON-line request to
the Yoru host over stdout and reads the result from stdin. The host runs each
request through its effect gate (the tool's declared effect set + audit
trail + native provider), so a Python tool is governed exactly like a native
Yoru tool — a bare ``requests.get`` would reach the network directly and is
therefore never used; only the proxied effect is available.

Usage::

    import yoru_sdk as yoru

    def my_tool(inp):
        return yoru.effects.Crypto.sha256(inp["text"])

    yoru.run(my_tool)
"""

import json
import sys


def _send(msg):
    sys.stdout.write(json.dumps(msg) + "\n")
    sys.stdout.flush()


def _recv():
    line = sys.stdin.readline()
    if not line:
        raise EOFError("yoru host closed the connection")
    return json.loads(line)


class EffectDenied(Exception):
    """Raised when the Yoru host denies an effect the tool did not declare."""


class _Namespace:
    def __init__(self, name):
        self._name = name

    def __getattr__(self, method):
        def call(*args):
            _send({"type": "effect", "effect": self._name, "method": method, "args": list(args)})
            reply = _recv()
            if not reply.get("ok"):
                raise EffectDenied(reply.get("error", "effect denied"))
            return reply.get("value")

        return call


class _Effects:
    def __getattr__(self, namespace):
        return _Namespace(namespace)


# The single entry point a tool body uses to reach governed effects.
effects = _Effects()


def run(tool_fn):
    """Read the invocation, run the tool body, and return its result."""
    invoke = _recv()
    if invoke.get("type") != "invoke":
        raise RuntimeError("expected an invoke message, got %r" % invoke.get("type"))
    result = tool_fn(invoke.get("input"))
    _send({"type": "result", "value": result})
