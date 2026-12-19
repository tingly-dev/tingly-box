"""Tests for examples/test_vmodel.py — the config-driven Python test provider.

No tb: the SDK serves the provider in-process, so these cover the config
semantics (fixed step order, inline steps, thinking, tool args) and the OpenAI
Chat non-streaming/streaming shapes.
"""

import importlib.util
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from helpers import post_json, post_sse, serve_in_background  # noqa: E402

EXAMPLE = os.path.join(os.path.dirname(__file__), "..", "examples", "test_vmodel.py")

DEFAULT_POOL = {
    "message": {"content": "Random assistant message."},
    "tool_call": {"tool": {"name": "ls", "arguments": {"command": "ls"}}},
    "thinking_tool_call": {"thinking": "list the directory first",
                           "tool": {"name": "ls", "arguments": {"command": "ls"}}},
}


def load_example():
    spec = importlib.util.spec_from_file_location("test_vmodel_example", EXAMPLE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def message(body):
    return body["choices"][0]["message"]


class TestVModelTest(unittest.TestCase):
    def start(self, config):
        server = load_example().build_server(config)
        base = serve_in_background(server)
        self.addCleanup(server._httpd.shutdown)
        return base

    def chat(self, base, model="m"):
        return post_json(f"{base}/v1/chat/completions",
                         {"model": model, "messages": [{"role": "user", "content": "hi"}]})

    def test_each_model_serves_its_pinned_shape(self):
        base = self.start({"responses": DEFAULT_POOL, "models": {
            "m": ["message"],
            "t": ["tool_call"],
            "k": ["thinking_tool_call"],
        }})
        self.assertEqual(message(self.chat(base, "m"))["content"], "Random assistant message.")
        tool = message(self.chat(base, "t"))
        self.assertEqual(tool["tool_calls"][0]["function"]["name"], "ls")
        self.assertEqual(tool["tool_calls"][0]["function"]["arguments"], '{"command":"ls"}')
        thinking = message(self.chat(base, "k"))
        self.assertEqual(thinking["reasoning_content"], "list the directory first")
        self.assertEqual(thinking["tool_calls"][0]["function"]["name"], "ls")

    def test_steps_are_served_in_order_and_loop(self):
        base = self.start({"models": {"c": ["message", "tool_call"]}})
        self.assertIn("content", message(self.chat(base, "c")))
        self.assertIn("tool_calls", message(self.chat(base, "c")))
        self.assertIn("content", message(self.chat(base, "c")))

    def test_inline_step_can_change_content(self):
        base = self.start({"models": {"w": [
            {"type": "message", "content": "draft"},
            {"type": "message", "content": "final"},
        ]}})
        self.assertEqual(message(self.chat(base, "w"))["content"], "draft")
        self.assertEqual(message(self.chat(base, "w"))["content"], "final")
        self.assertEqual(message(self.chat(base, "w"))["content"], "draft")  # loops

    def test_streaming_replays_the_whole_reply_with_reasoning_and_tool_call(self):
        base = self.start({"models": {"k": [{
            "type": "thinking_tool_call",
            "thinking": "plan",
            "tool": {"name": "ls", "arguments": {"command": "ls"}},
        }]}})
        _, events = post_sse(f"{base}/v1/chat/completions",
                             {"model": "k", "stream": True,
                              "messages": [{"role": "user", "content": "hi"}]})
        delta = events[0][1]["choices"][0]["delta"]
        self.assertEqual(delta["reasoning_content"], "plan")
        self.assertEqual(delta["tool_calls"][0]["function"]["name"], "ls")
        self.assertEqual(events[-1], (None, "[DONE]"))

    def test_inline_tool_arguments_are_configurable(self):
        base = self.start({"models": {"t": [{
            "type": "tool_call",
            "tool": {"name": "read", "arguments": {"path": "x"}},
        }]}})
        tool = message(self.chat(base, "t"))["tool_calls"][0]
        self.assertEqual(tool["function"]["name"], "read")
        self.assertEqual(tool["function"]["arguments"], '{"path":"x"}')


if __name__ == "__main__":
    unittest.main()
