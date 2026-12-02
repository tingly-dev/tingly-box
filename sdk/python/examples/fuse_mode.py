#!/usr/bin/env python3
"""A fuse provider: fan each request out to several tb models, return one action.

Architecture (see ``.design/vmodel-sdk-modes.md``):

    client ──► tb rule ──► this plugin ──► tb (.tb.chat) ──► several models
                                     ◄── candidate actions
                tb ◄── one chosen action (whole, tool calls intact)

Register it with tb exactly like any self-hosted provider:

    Connect AI → Self-hosted → Custom endpoint, OpenAI,
    http://localhost:8770/v1, no key
    then an `openai` rule whose service model is `fuse`.

Run:

    TINGLY_BASE_URL=http://localhost:12580 \
    TINGLY_TOKEN=<gateway token> \
    TINGLY_FUSE_MODELS=claude-opus-4-8,gpt-5 \
    python examples/fuse_mode.py

The fused models are **tb model names** (resolved by tb's own rules), not
provider-local ids. Override them here; pick a preset by the model name tb
routes to (e.g. register `fuse` and `fuse-vote` below).
"""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from tingly import Server  # noqa: E402
from tingly.modes import fuse  # noqa: E402

MODELS = [m.strip() for m in os.environ.get(
    "TINGLY_FUSE_MODELS", "claude-opus-4-8,gpt-5").split(",") if m.strip()]
STRATEGY = os.environ.get("TINGLY_FUSE_STRATEGY", "first")
JUDGE_MODEL = os.environ.get("TINGLY_FUSE_JUDGE") or None
TIMEOUT = float(os.environ.get("TINGLY_FUSE_TIMEOUT", "60"))

srv = Server()  # .tb from TINGLY_BASE_URL / TINGLY_TOKEN


@srv.openai_chat("fuse")
def fuse_chat(messages, **kw):
    # `model`/`stream` belong to the incoming request; the rest are mode
    # controls set here, so none of them may reach the fan-out calls.
    extra = {k: v for k, v in kw.items()
             if k not in ("model", "stream", "choose", "judge_model", "timeout")}
    action = fuse(
        messages,
        tb=srv.tb,
        models=MODELS,
        choose=STRATEGY,
        judge_model=JUDGE_MODEL,
        timeout=TIMEOUT,
        **extra,
    )
    return action.to_chat("fuse")


if __name__ == "__main__":
    if srv.tb is None:
        sys.exit("set TINGLY_BASE_URL and TINGLY_TOKEN so the plugin can call the other models")
    srv.run(host="127.0.0.1", port=int(os.environ.get("PORT", "8770")))
