#!/usr/bin/env python3
"""An advisor provider: a weak worker consults a stronger model before deciding.

The worker answers first; when the configured trigger fires, its conversation
and proposed action go to the advisor (JSON assessment/recommendation), and
the worker is asked once more for the final action. See
``.design/vmodel-sdk-modes.md``.

This provider exposes only the advisor presets:

    advisor          before_final (the default), degrade on failure
    advisor-tools    on_tools (escalate before a tool call)
    advisor-always   always
    advisor-strict   before_final, raise on advisor failure
    advisor-direct   before_final, the advisor's recommendation is the final text
    advisor-tools-direct  on_tools, direct
    advisor-always-direct always, direct

Register it with tb (or use ``scripts/register_advisor.py``):

    Connect AI → Self-hosted → Custom endpoint, OpenAI,
    http://localhost:8771/v1, no key
    then `openai` rules whose service models are the presets above.

Run:

    TINGLY_BASE_URL=http://localhost:12580 \
    TINGLY_TOKEN=<gateway token> \
    TINGLY_ADVISOR_WORKER=claude-haiku-4-5 \
    TINGLY_ADVISOR_MODEL=claude-opus-4-8 \
    python examples/advisor_mode.py
"""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from tingly import Server  # noqa: E402
from tingly.modes import DEPTH_HEADER, advise  # noqa: E402

WORKER = os.environ.get("TINGLY_ADVISOR_WORKER", "claude-haiku-4-5")
ADVISOR = os.environ.get("TINGLY_ADVISOR_MODEL", "claude-opus-4-8")
MAX_ESCALATIONS = int(os.environ.get("TINGLY_ADVISOR_MAX_ESCALATIONS", "1"))
TIMEOUT = float(os.environ.get("TINGLY_ADVISOR_TIMEOUT", "60"))
PORT = int(os.environ.get("PORT", "8771"))

# Mode control fields that a client body must never override.
_CONTROL = {"model", "stream", "headers", "trigger", "mode", "max_escalations",
            "advisor_max_tokens", "timeout", "strict"}

srv = Server()  # .tb from TINGLY_BASE_URL / TINGLY_TOKEN


def _guard(headers):
    depth = int((headers or {}).get(DEPTH_HEADER, "0") or 0)
    if depth > 0:
        raise RuntimeError(
            f"mode recursion detected ({DEPTH_HEADER}={depth}): worker/advisor "
            "must resolve to rules that do not route back to this provider")


def _register(name, trigger, strict=False, mode="refine"):
    @srv.openai_chat(name)
    def handler(messages, headers=None, model=name, **kw):
        _guard(headers)
        extra = {k: v for k, v in kw.items() if k not in _CONTROL}
        action = advise(messages, tb=srv.tb, worker=WORKER, advisor=ADVISOR,
                        trigger=trigger, mode=mode, max_escalations=MAX_ESCALATIONS,
                        strict=strict, timeout=TIMEOUT, headers=headers, **extra)
        return action.to_chat(model)


_register("advisor", "before_final")
_register("advisor-tools", "on_tools")
_register("advisor-always", "always")
_register("advisor-strict", "before_final", strict=True)
_register("advisor-direct", "before_final", mode="direct")
# Direct variants of the tool/always triggers: the response is the advisor's
# recommendation, so an escalation is observable without inspecting tb's calls.
_register("advisor-tools-direct", "on_tools", mode="direct")
_register("advisor-always-direct", "always", mode="direct")


if __name__ == "__main__":
    if srv.tb is None:
        sys.exit("set TINGLY_BASE_URL and TINGLY_TOKEN so the plugin can call the worker and advisor")
    srv.run(host="127.0.0.1", port=PORT)
