"""Tests for the optional ``tingly.modes`` helpers (fuse).

A stub tb stands in for the gateway: it answers each model with configured
text, tool calls, a delay or a 500, and records every request body. This
exercises the fan-out and the three aggregation strategies without a real tb.
"""

import json
import os
import sys
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from tingly import Client  # noqa: E402
from tingly.modes import Action, FuseError, fuse  # noqa: E402

MESSAGES = [{"role": "user", "content": "pick a tool"}]

TOOL_CALL_A = {"id": "call_a", "type": "function",
               "function": {"name": "read", "arguments": '{"path": "a"}'}}


def chat_body(model, content=None, tool_calls=None):
    message = {"role": "assistant", "content": content}
    if tool_calls:
        message["tool_calls"] = tool_calls
    return {
        "id": "chatcmpl-stub",
        "object": "chat.completion",
        "model": model,
        "choices": [{
            "index": 0,
            "message": message,
            "finish_reason": "tool_calls" if tool_calls else "stop",
        }],
    }


class StubTB(ThreadingHTTPServer):
    """A tiny tb gateway: one OpenAI Chat route, per-model canned answers."""

    daemon_threads = True

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.texts = {}
        self.raw = {}
        self.delays = {}
        self.fail_models = set()
        self.judge_model = None
        self.judge_choice = 0
        self.calls = []
        self.lock = threading.Lock()


class StubHandler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):  # quiet
        pass

    def do_POST(self):
        if self.path != "/tingly/custom/v1/chat/completions":
            self._json(404, {"error": "not found"})
            return
        length = int(self.headers.get("Content-Length", 0))
        body = json.loads(self.rfile.read(length) or b"{}")
        server = self.server
        with server.lock:
            server.calls.append(body)
        model = body.get("model")
        delay = server.delays.get(model, 0)
        if delay:
            time.sleep(delay)
        if model in server.fail_models:
            self._json(500, {"error": f"{model} failed"})
            return
        if model in server.raw:
            self._json(200, server.raw[model])
            return
        if server.judge_model and model == server.judge_model:
            content = json.dumps({"choice": server.judge_choice, "reason": "stub"})
        else:
            content = server.texts.get(model, f"reply from {model}")
        self._json(200, chat_body(model, content))

    def _json(self, status, payload):
        data = json.dumps(payload).encode()
        try:
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
        except OSError:  # the client timed out and closed first
            pass


class FuseTest(unittest.TestCase):
    def start(self, **config):
        server = StubTB(("127.0.0.1", 0), StubHandler)
        for key, value in config.items():
            setattr(server, key, value)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        port = server.server_address[1]
        return Client(base_url=f"http://127.0.0.1:{port}", token="t"), server

    def test_first_returns_the_fastest_success(self):
        tb, _ = self.start(texts={"slow": "from slow", "fast": "from fast"},
                           delays={"slow": 0.25})
        action = fuse(MESSAGES, tb=tb, models=["slow", "fast"], timeout=2)
        self.assertEqual(action.source, "fast")
        self.assertEqual(action.text, "from fast")

    def test_first_skips_a_failing_model(self):
        tb, _ = self.start(texts={"a": "from a", "b": "from b"}, fail_models={"a"})
        action = fuse(MESSAGES, tb=tb, models=["a", "b"], timeout=2)
        self.assertEqual(action.source, "b")
        self.assertEqual(action.text, "from b")

    def test_every_model_failing_raises_with_the_errors(self):
        tb, _ = self.start(fail_models={"a", "b"})
        with self.assertRaises(FuseError) as ctx:
            fuse(MESSAGES, tb=tb, models=["a", "b"], timeout=2)
        self.assertEqual({model for _, model, _ in ctx.exception.errors}, {"a", "b"})

    def test_a_timeout_drops_only_that_candidate(self):
        tb, _ = self.start(texts={"slow": "late", "fast": "on time"},
                           delays={"slow": 0.6})
        action = fuse(MESSAGES, tb=tb, models=["slow", "fast"], timeout=0.2)
        self.assertEqual(action.source, "fast")

    def test_vote_picks_the_majority_text(self):
        tb, _ = self.start(texts={"a": "same", "b": "same", "c": "other"})
        action = fuse(MESSAGES, tb=tb, models=["a", "b", "c"], choose="vote", timeout=2)
        self.assertEqual(action.text, "same")
        self.assertIn(action.source, {"a", "b"})

    def test_vote_picks_the_majority_tool_call(self):
        tool_b = {"id": "call_b", "type": "function",
                  "function": {"name": "read", "arguments": '{"path": "a"}'}}  # same args, diff id
        other = {"id": "call_c", "type": "function",
                 "function": {"name": "write", "arguments": '{"path": "c"}'}}
        tb, _ = self.start(raw={
            "a": chat_body("a", tool_calls=[TOOL_CALL_A]),
            "b": chat_body("b", tool_calls=[tool_b]),
            "c": chat_body("c", tool_calls=[other]),
        })
        action = fuse(MESSAGES, tb=tb, models=["a", "b", "c"], choose="vote", timeout=2)
        self.assertEqual(action.kind, "tool_calls")
        self.assertEqual(action.tool_calls[0]["function"]["name"], "read")

    def test_judge_asks_the_judge_model_and_uses_its_choice(self):
        tools = [{"type": "function", "function": {"name": "read", "parameters": {}}}]
        tb, server = self.start(texts={"a": "from a", "b": "from b"},
                                judge_model="judge", judge_choice=1)
        action = fuse(MESSAGES, tb=tb, models=["a", "b"], choose="judge",
                      judge_model="judge", timeout=2, tools=tools)
        self.assertEqual(action.source, "b")
        self.assertEqual(action.text, "from b")
        judge_calls = [c for c in server.calls if c.get("model") == "judge"]
        self.assertEqual(len(judge_calls), 1)
        # The caller's tool list reaches the candidates but never the judge.
        self.assertNotIn("tools", judge_calls[0])
        self.assertEqual({c["model"] for c in server.calls if c.get("model") != "judge"}, {"a", "b"})
        self.assertTrue(all(c.get("tools") == tools for c in server.calls if c.get("model") != "judge"))

    def test_control_fields_are_not_forwarded_to_candidates(self):
        tb, server = self.start(texts={"a": "from a"})
        fuse(MESSAGES, tb=tb, models=["a"], timeout=2,
             model="fuse", stream=True, temperature=0.2)
        candidate_calls = [c for c in server.calls if c.get("model") == "a"]
        self.assertEqual(len(candidate_calls), 1)
        body = candidate_calls[0]
        self.assertEqual(body["messages"], MESSAGES)
        self.assertNotIn("stream", body)
        self.assertEqual(body["temperature"], 0.2)

    def test_every_candidate_gets_the_original_messages(self):
        tb, server = self.start(texts={"a": "from a", "b": "from b"})
        fuse(MESSAGES, tb=tb, models=["a", "b"], timeout=2)
        for model in ("a", "b"):
            body = next(c for c in server.calls if c.get("model") == model)
            self.assertEqual(body["messages"], MESSAGES)

    def test_unknown_strategy_is_rejected(self):
        tb, _ = self.start()
        with self.assertRaises(ValueError):
            fuse(MESSAGES, tb=tb, models=["a"], choose="nope")

    def test_judge_needs_a_judge_model(self):
        tb, _ = self.start()
        with self.assertRaises(ValueError):
            fuse(MESSAGES, tb=tb, models=["a"], choose="judge")


class ActionTest(unittest.TestCase):
    def test_from_chat_reads_text(self):
        action = Action.from_chat(chat_body("m", "hello"), source="m")
        self.assertEqual(action.kind, "final")
        self.assertEqual(action.text, "hello")
        self.assertEqual(action.source, "m")

    def test_from_chat_reads_tool_calls(self):
        action = Action.from_chat(chat_body("m", tool_calls=[TOOL_CALL_A]), source="m")
        self.assertEqual(action.kind, "tool_calls")
        self.assertEqual(action.tool_calls, [TOOL_CALL_A])
        self.assertEqual(action.finish_reason, "tool_calls")

    def test_to_chat_keeps_tool_calls_and_finish_reason(self):
        action = Action(kind="tool_calls", tool_calls=[TOOL_CALL_A], finish_reason="tool_calls")
        body = action.to_chat("fuse")
        self.assertEqual(body["object"], "chat.completion")
        self.assertEqual(body["model"], "fuse")
        choice = body["choices"][0]
        self.assertEqual(choice["message"]["tool_calls"], [TOOL_CALL_A])
        self.assertEqual(choice["finish_reason"], "tool_calls")

    def test_to_chat_wraps_a_final_answer(self):
        action = Action(kind="final", text="done")
        body = action.to_chat("fuse")
        self.assertEqual(body["choices"][0]["message"], {"role": "assistant", "content": "done"})
        self.assertEqual(body["choices"][0]["finish_reason"], "stop")


if __name__ == "__main__":
    unittest.main()
