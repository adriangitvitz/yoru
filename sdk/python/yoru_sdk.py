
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
    pass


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


effects = _Effects()


def run(tool_fn):
    invoke = _recv()
    if invoke.get("type") != "invoke":
        raise RuntimeError("expected an invoke message, got %r" % invoke.get("type"))
    result = tool_fn(invoke.get("input"))
    _send({"type": "result", "value": result})
