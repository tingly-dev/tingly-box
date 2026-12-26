#!/usr/bin/env python3
"""A simple, config-driven test vmodel provider: message / ls tool call / thinking+ls.

It is a plain ``tingly.Server`` provider, so tb treats it like any normal
self-hosted model. The config is deliberately small: a response pool plus, per
model, a list of response types served in order and looping. That fixed order
is the reproducibility mechanism — no probabilities or seeds.

    {
      "responses": {
        "message":            {"content": "Random assistant message."},
        "tool_call":          {"tool": {"name": "ls", "arguments": {"command": "ls"}}},
        "thinking_tool_call": {"thinking": "list first",
                               "tool": {"name": "ls", "arguments": {"command": "ls"}}}
      },
      "models": {
        "test-message":  ["message"],
        "test-tool":     ["tool_call"],
        "test-thinking": ["thinking_tool_call"],
        "test-cycle":    ["message", "tool_call", "thinking_tool_call"],
        "worker": [
          {"type": "message", "content": "draft"},
          {"type": "message", "content": "final"}
        ]
      }
    }

- A model's value is a list of steps. A step is a type name or an inline
  ``{"type": ..., ...}`` object; it is served in order and loops. An empty or
  missing list cycles all three shapes.
- `thinking` becomes ``message.reasoning_content``, the DeepSeek spelling
  tingly-box preserves; tool arguments accept an object or a JSON string.
- `delay_ms` on a step makes a response slower (useful to make fuse `first`
  deterministic).
- OpenAI Chat non-streaming and streaming both work: the SDK replays the whole
  reply as one chunk, reasoning and tool calls included.

Run and register it like any provider:

    python examples/test_vmodel.py --config examples/test_vmodel.json --port 8772
    python scripts/register_modes.py --tb http://127.0.0.1:12580 \
      --token "<UserToken>" --plugin http://127.0.0.1:8772 \
      --models test-message,test-tool,test-thinking

There is no ``.tb`` callback: this provider is a pure mock.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import threading
import time
import uuid

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from tingly import Server  # noqa: E402

DEFAULT_POOL = {
    "message": {"content": "Random assistant message."},
    "tool_call": {"tool": {"name": "ls", "arguments": {"command": "ls"}}},
    "thinking_tool_call": {
        "thinking": "I should list the current directory first.",
        "tool": {"name": "ls", "arguments": {"command": "ls"}},
    },
}

DEFAULT_STEPS = ["message", "tool_call", "thinking_tool_call"]


class _Model:
    """One model: a fixed, looping list of response steps."""

    def __init__(self, name: str, steps: list, pool: dict):
        self.name = name
        self.steps = list(steps) if steps else list(DEFAULT_STEPS)
        self.pool = pool
        self.cursor = 0
        self.lock = threading.Lock()

    def pick(self) -> dict:
        with self.lock:
            entry = self.steps[self.cursor % len(self.steps)]
            self.cursor += 1
        if isinstance(entry, str):
            spec = dict(self.pool.get(entry, {}))
            spec["type"] = entry
            return spec
        if isinstance(entry, dict) and entry.get("type"):
            spec = dict(self.pool.get(entry["type"], {}))
            spec.update(entry)
            return spec
        raise ValueError(f"model {self.name!r}: a step is a type name or an object with 'type'")

    def reply(self, model: str) -> dict:
        spec = self.pick()
        delay = max(0.0, float(spec.get("delay_ms", 0))) / 1000.0
        if delay:
            time.sleep(delay)
        message: dict = {"role": "assistant", "content": spec.get("content")}
        if spec.get("thinking"):
            message["reasoning_content"] = spec["thinking"]
        tool = spec.get("tool")
        if tool:
            arguments = tool.get("arguments", {"command": "ls"})
            if not isinstance(arguments, str):
                arguments = json.dumps(arguments, separators=(",", ":"))
            message["tool_calls"] = [{
                "id": tool.get("id", "call_test_ls"),
                "type": "function",
                "function": {"name": tool.get("name", "ls"), "arguments": arguments},
            }]
        return {
            "id": f"chatcmpl-testvmodel-{uuid.uuid4().hex[:16]}",
            "object": "chat.completion",
            "created": int(time.time()),
            "model": model,
            "choices": [{
                "index": 0,
                "message": message,
                "finish_reason": "tool_calls" if tool else "stop",
            }],
        }


def load_config(path: str | None) -> dict:
    if not path:
        return {}
    with open(path) as f:
        return json.load(f)


def build_server(config: dict) -> Server:
    """Build a Server registering one OpenAI Chat model per configured model."""
    pool = {**DEFAULT_POOL, **config.get("responses", {})}
    models = config.get("models") or {"test-vmodel": DEFAULT_STEPS}
    server = Server()
    for name, steps in models.items():
        model = _Model(name, steps, pool)

        def handler(messages, headers=None, model=name, _model=model, **kw):
            return _model.reply(model)

        handler.__name__ = f"test_vmodel_{name}"
        server.openai_chat(name)(handler)
    return server


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--config", help="JSON config (omit for the built-in three-shape cycle)")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=int(os.environ.get("PORT", "8772")))
    args = parser.parse_args(argv)
    server = build_server(load_config(args.config))
    server.run(host=args.host, port=args.port)


if __name__ == "__main__":
    main()
