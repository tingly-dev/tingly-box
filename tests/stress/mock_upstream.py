#!/usr/bin/env python3
"""Scripted upstream for tb stress runs: no real model spend.

Serves, on one port:
  POST /anthropic/v1/messages      Anthropic Messages (stream + non-stream)
  POST /openai/v1/chat/completions OpenAI Chat (stream + non-stream)
  POST /deepseek/v1/tools/search   DeepSeek web-tool search  ({"results": [...]})
  POST /deepseek/v1/tools/fetch    DeepSeek web-tool fetch   ({"content": "..."})
  GET  /stats                      request counters

When an Anthropic request declares a web tool (name contains "web_search" or
"web_fetch") and its last message is not a tool_result, the reply is a tool_use
for that tool, so the gateway runs its Server Tool round (tool call -> web tool
backend -> second upstream call). Otherwise it answers --reply-kb of text.

Usage: python3 mock_upstream.py --port 19001 [--reply-kb 16] [--tool-kb 32] [--delay-ms 0]
"""

import argparse
import json
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from loguru import logger

ARGS = None
STATS = {}
STATS_LOCK = threading.Lock()


def bump(key):
    with STATS_LOCK:
        STATS[key] = STATS.get(key, 0) + 1


def filler(kb):
    line = "lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor. "
    n = max(1, kb * 1024 // len(line))
    return line * n


def web_tool_of(body):
    for tool in body.get("tools") or []:
        name = tool.get("name") or (tool.get("function") or {}).get("name") or ""
        if "web_search" in name or "web_fetch" in name:
            return name
    return None


def last_is_tool_result(body):
    msgs = body.get("messages") or []
    if not msgs:
        return False
    content = msgs[-1].get("content")
    if isinstance(content, list):
        return any(isinstance(b, dict) and b.get("type") == "tool_result" for b in content)
    return False


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):  # quiet
        pass

    def _json(self, code, obj):
        raw = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def _sse_start(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Connection", "close")
        self.end_headers()
        self.close_connection = True

    def _sse(self, event, data):
        if event:
            self.wfile.write(f"event: {event}\n".encode())
        self.wfile.write(f"data: {json.dumps(data)}\n\n".encode())
        self.wfile.flush()

    def do_GET(self):
        if self.path.startswith("/stats"):
            with STATS_LOCK:
                self._json(200, dict(STATS))
            return
        self._json(404, {"error": "not found"})

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        try:
            body = json.loads(raw or b"{}")
        except Exception as e:  # noqa: BLE001
            logger.error("bad json on {}: {}", self.path, e)
            self._json(400, {"error": str(e)})
            return
        if ARGS.delay_ms:
            time.sleep(ARGS.delay_ms / 1000)
        path = self.path.split("?")[0]
        try:
            if path.endswith("/v1/messages"):
                self.anthropic(body)
            elif path.endswith("/chat/completions"):
                self.openai_chat(body)
            elif path.endswith("/v1/tools/search"):
                bump("deepseek_search")
                self._json(200, {"results": [{"title": f"r{i}", "url": f"https://example.test/{i}",
                                              "content": filler(max(1, ARGS.tool_kb // 8))} for i in range(8)]})
            elif path.endswith("/v1/tools/fetch"):
                bump("deepseek_fetch")
                self._json(200, {"content": filler(ARGS.tool_kb)})
            else:
                self._json(404, {"error": "unknown path " + path})
        except (BrokenPipeError, ConnectionResetError):
            bump("client_gone")

    # ---- Anthropic -------------------------------------------------------
    def anthropic(self, body):
        model = body.get("model", "mock")
        tool = web_tool_of(body)
        use_tool = tool is not None and not last_is_tool_result(body)
        bump("anthropic_tool_use" if use_tool else "anthropic_text")
        msg_id = "msg_" + uuid.uuid4().hex[:20]
        usage = {"input_tokens": max(1, len(json.dumps(body)) // 4), "output_tokens": 64}
        if use_tool:
            args = {"query": "stress test"} if "search" in tool else {"url": "https://example.test/page"}
            block = {"type": "tool_use", "id": "toolu_" + uuid.uuid4().hex[:20], "name": tool, "input": args}
            stop = "tool_use"
        else:
            block = {"type": "text", "text": filler(ARGS.reply_kb)}
            stop = "end_turn"
        if not body.get("stream"):
            self._json(200, {"id": msg_id, "type": "message", "role": "assistant", "model": model,
                             "content": [block], "stop_reason": stop, "stop_sequence": None, "usage": usage})
            return
        self._sse_start()
        self._sse("message_start", {"type": "message_start", "message": {
            "id": msg_id, "type": "message", "role": "assistant", "model": model, "content": [],
            "stop_reason": None, "stop_sequence": None, "usage": {"input_tokens": usage["input_tokens"], "output_tokens": 1}}})
        if use_tool:
            self._sse("content_block_start", {"type": "content_block_start", "index": 0,
                                              "content_block": {"type": "tool_use", "id": block["id"], "name": tool, "input": {}}})
            self._sse("content_block_delta", {"type": "content_block_delta", "index": 0,
                                              "delta": {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}})
        else:
            self._sse("content_block_start", {"type": "content_block_start", "index": 0,
                                              "content_block": {"type": "text", "text": ""}})
            text = block["text"]
            for i in range(0, len(text), 2048):
                self._sse("content_block_delta", {"type": "content_block_delta", "index": 0,
                                                  "delta": {"type": "text_delta", "text": text[i:i + 2048]}})
        self._sse("content_block_stop", {"type": "content_block_stop", "index": 0})
        self._sse("message_delta", {"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None},
                                    "usage": {"output_tokens": usage["output_tokens"]}})
        self._sse("message_stop", {"type": "message_stop"})

    # ---- OpenAI Chat -----------------------------------------------------
    def openai_chat(self, body):
        bump("openai_chat")
        model = body.get("model", "mock")
        cid = "chatcmpl-" + uuid.uuid4().hex[:20]
        text = filler(ARGS.reply_kb)
        usage = {"prompt_tokens": max(1, len(json.dumps(body)) // 4), "completion_tokens": 64, "total_tokens": 0}
        usage["total_tokens"] = usage["prompt_tokens"] + usage["completion_tokens"]
        if not body.get("stream"):
            self._json(200, {"id": cid, "object": "chat.completion", "created": int(time.time()), "model": model,
                             "choices": [{"index": 0, "message": {"role": "assistant", "content": text},
                                          "finish_reason": "stop"}], "usage": usage})
            return
        self._sse_start()
        for i in range(0, len(text), 2048):
            self._sse(None, {"id": cid, "object": "chat.completion.chunk", "model": model,
                             "choices": [{"index": 0, "delta": {"content": text[i:i + 2048]}, "finish_reason": None}]})
        self._sse(None, {"id": cid, "object": "chat.completion.chunk", "model": model,
                         "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}], "usage": usage})
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()


def main():
    global ARGS
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--port", type=int, default=19001)
    ap.add_argument("--reply-kb", type=int, default=16, help="text reply size")
    ap.add_argument("--tool-kb", type=int, default=32, help="web tool result size")
    ap.add_argument("--delay-ms", type=int, default=0, help="latency before each reply")
    ARGS = ap.parse_args()
    srv = ThreadingHTTPServer(("127.0.0.1", ARGS.port), Handler)
    srv.daemon_threads = True
    logger.info("mock upstream on 127.0.0.1:{}", ARGS.port)
    srv.serve_forever()


if __name__ == "__main__":
    main()
