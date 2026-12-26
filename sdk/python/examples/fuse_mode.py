#!/usr/bin/env python3
"""A fuse provider: fan each request out to several tb models, return one action.

Architecture (see ``.design/vmodel-sdk-modes.md``):

    client ──► tb rule ──► this plugin ──► tb (.tb.chat) ──► several models
                                     ◄── candidate actions
                tb ◄── one chosen action (whole, tool calls intact)

This provider exposes only the fuse presets:

    fuse        first (lowest latency, the default)
    fuse-vote   majority signature
    fuse-judge  a judge model picks one (only when TINGLY_FUSE_JUDGE is set)

Register it with tb exactly like any self-hosted provider (or use
``scripts/register_fuse.py``):

    Connect AI → Self-hosted → Custom endpoint, OpenAI,
    http://localhost:8770/v1, no key
    then `openai` rules whose service models are `fuse` / `fuse-vote`.

Run:

    TINGLY_BASE_URL=http://localhost:12580 \
    TINGLY_TOKEN=<gateway token> \
    TINGLY_FUSE_MODELS=claude-opus-4-8,gpt-5 \
    python examples/fuse_mode.py

The fused models are **tb model names** (resolved by tb's own rules), not
provider-local ids.
"""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from tingly import Server  # noqa: E402
from tingly.modes import DEPTH_HEADER, fuse  # noqa: E402

MODELS = [m.strip() for m in os.environ.get(
    "TINGLY_FUSE_MODELS", "claude-opus-4-8,gpt-5").split(",") if m.strip()]
JUDGE_MODEL = os.environ.get("TINGLY_FUSE_JUDGE") or None
TIMEOUT = float(os.environ.get("TINGLY_FUSE_TIMEOUT", "60"))
PORT = int(os.environ.get("PORT", "8770"))

# Mode control fields that a client body must never override.
_CONTROL = {"model", "stream", "headers", "choose", "judge_model", "timeout"}

srv = Server()  # .tb from TINGLY_BASE_URL / TINGLY_TOKEN


def _guard(headers):
    depth = int((headers or {}).get(DEPTH_HEADER, "0") or 0)
    if depth > 0:
        raise RuntimeError(
            f"mode recursion detected ({DEPTH_HEADER}={depth}): the fused models "
            "must resolve to rules that do not route back to this provider")


def _register(name, choose, judge_model=None):
    @srv.openai_chat(name)
    def handler(messages, headers=None, model=name, **kw):
        _guard(headers)
        extra = {k: v for k, v in kw.items() if k not in _CONTROL}
        action = fuse(messages, tb=srv.tb, models=MODELS, choose=choose,
                      judge_model=judge_model, timeout=TIMEOUT, headers=headers,
                      **extra)
        return action.to_chat(model)


_register("fuse", "first")
_register("fuse-vote", "vote")
if JUDGE_MODEL:
    _register("fuse-judge", "judge", judge_model=JUDGE_MODEL)


if __name__ == "__main__":
    if srv.tb is None:
        sys.exit("set TINGLY_BASE_URL and TINGLY_TOKEN so the plugin can call the other models")
    srv.run(host="127.0.0.1", port=PORT)
