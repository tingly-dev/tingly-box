"""Optional provider-composition helpers: ``Action`` and ``fuse``.

A provider built on these helpers fans each incoming request out to several
tb models and returns one *action* — an assistant message, plain text and/or
tool calls. It is a plain HTTP provider: register it with tb as a Custom
endpoint, and it calls the other models back through tb via ``Server.tb``.
See ``.design/vmodel-sdk-modes.md``.

This module is optional: ``import tingly`` does not import it. The fused
provider models (which tb model names to call) are the caller's choice; this
module only does the fan-out and the aggregation.

Scope (v1-B1): OpenAI Chat bodies only, non-streaming. ``action`` means the
assistant's next step as it appears in a ChatCompletion — text plus
``tool_calls`` — which covers both "answer" and "call a tool".
"""

from __future__ import annotations

import json
import re
import time
import uuid
from concurrent.futures import ThreadPoolExecutor, as_completed
from concurrent.futures import TimeoutError as FuturesTimeoutError
from dataclasses import dataclass, field
from typing import Any, Literal

from .client import Client

ActionKind = Literal["final", "tool_calls"]

# A mode provider stamps this request header on every downstream call. If a
# tb rule ever routes a downstream model back into the same provider, the
# provider sees depth >= 1 and refuses instead of recursing. Best effort: it
# depends on tb forwarding the header to the provider.
DEPTH_HEADER = "x-tingly-mode-depth"


@dataclass
class Action:
    """One assistant action: text and/or tool calls, plus where it came from."""

    kind: ActionKind
    text: str | None = None
    tool_calls: list[dict] = field(default_factory=list)
    finish_reason: str | None = None
    usage: dict | None = None
    source: str | None = None
    # thinking is the model's reasoning text. OpenAI-compatible providers put
    # it in message.reasoning_content (the DeepSeek spelling tb preserves),
    # which is what to_chat emits; from_chat also accepts "reasoning".
    thinking: str | None = None
    # notes carries diagnostics that must not change the wire reply, e.g.
    # "advisor failed: ..." after a non-strict degradation.
    notes: str | None = None

    @classmethod
    def from_chat(cls, reply: dict, source: str | None = None) -> "Action":
        """Build an Action from an OpenAI ChatCompletion response body."""
        choices = reply.get("choices") or []
        message = (choices[0].get("message") if choices else None) or {}
        tool_calls = list(message.get("tool_calls") or [])
        return cls(
            kind="tool_calls" if tool_calls else "final",
            text=_content_text(message.get("content")),
            tool_calls=tool_calls,
            finish_reason=(choices[0].get("finish_reason") if choices else None),
            usage=reply.get("usage"),
            source=source,
            thinking=message.get("reasoning_content") or message.get("reasoning"),
        )

    def to_chat(self, model: str) -> dict:
        """Wrap this action in a minimal OpenAI ChatCompletion envelope."""
        message: dict[str, Any] = {"role": "assistant", "content": self.text}
        if self.thinking:
            message["reasoning_content"] = self.thinking
        if self.tool_calls:
            message["tool_calls"] = self.tool_calls
        payload: dict[str, Any] = {
            "id": f"chatcmpl-{uuid.uuid4().hex[:24]}",
            "object": "chat.completion",
            "created": int(time.time()),
            "model": model,
            "choices": [{
                "index": 0,
                "message": message,
                "finish_reason": self.finish_reason or ("tool_calls" if self.tool_calls else "stop"),
            }],
        }
        if self.usage is not None:
            payload["usage"] = self.usage
        return payload


class FuseError(RuntimeError):
    """Every fused model failed (or timed out) for one request."""

    def __init__(self, errors: list[tuple[int, str, BaseException]]):
        self.errors = errors
        detail = "; ".join(f"{model}: {exc}" for _, model, exc in errors) or "no models"
        super().__init__(f"every fused model failed: {detail}")


def fuse(
    messages: list[dict],
    *,
    tb: Client,
    models: list[str],
    choose: str = "first",
    judge_model: str | None = None,
    timeout: float = 60.0,
    headers: dict[str, str] | None = None,
    **chat_extra: Any,
) -> Action:
    """Call every model in parallel and return one action.

    Args:
        messages: the conversation, forwarded unchanged to every model.
        tb: a ``Client`` back into tb (``Server.tb``).
        models: tb model names to call. Each is routed by tb's own rules.
        choose: ``first`` (lowest latency, the default), ``vote`` (majority
            signature among the successful actions) or ``judge`` (ask
            ``judge_model`` to pick one).
        judge_model: the tb model that picks a candidate, for ``choose="judge"``.
        timeout: per-call timeout in seconds.
        headers: the incoming request headers, if the caller has them. Only
            the mode-depth guard header is propagated (see ``DEPTH_HEADER``).
        **chat_extra: forwarded to every call (``tools``, ``tool_choice``,
            ``temperature``, ...). Control fields (``model``/``messages``/
            ``stream``/``timeout``) are dropped so a provider's own request
            body cannot override the fan-out.

    A failed or timed-out model is dropped; only when every model fails does
    this raise :class:`FuseError`. Tool calls are never spliced across
    candidates: the winning action is returned whole, so its tool-call ids
    stay consistent with what the client sends back.
    """
    models = [m for m in models if m]
    if not models:
        raise ValueError("fuse needs at least one model")
    if choose not in ("first", "vote", "judge"):
        raise ValueError(f"unknown choose {choose!r}: use first, vote or judge")
    if choose == "judge" and not judge_model:
        raise ValueError("choose='judge' needs judge_model")

    extra = {k: v for k, v in chat_extra.items() if k not in ("model", "messages", "stream", "timeout")}
    out_headers = _mode_headers(headers)
    successes, errors = _fan_out(tb, models, messages, timeout, extra, out_headers)
    if not successes:
        raise FuseError(errors)

    # Model order makes vote/judge and the first-strategy tie-break reproducible.
    ordered = [action for _, _, action in sorted(successes, key=lambda s: s[1])]

    if choose == "first":
        # Earliest completion; ties fall back to the order in `models`.
        return min(successes, key=lambda s: (s[0], s[1]))[2]
    if choose == "vote":
        return _vote(ordered)
    return _judge(tb, messages, ordered, judge_model, timeout, extra, out_headers)


class AdvisorError(RuntimeError):
    """The advisor call failed and ``advise(strict=True)`` was asked to raise."""


# Mirrors the tb advisor tool's contract (internal/mcp/runtime/advisor_call.go):
# the advisor answers JSON only, and the worker is told to act on it.
ADVISOR_SYSTEM = """You are an advisor to a coding agent. You share the agent's full conversation context and provide strategic guidance.

Your role:
- Provide plans, corrections, or stop signals
- Be concise and actionable — the executor will act on your advice immediately
- Focus on the "why" and the "what", not the "how"
- Flag risks, edge cases, or better approaches the executor may have missed
- If you notice issues the executor did NOT ask about, report them

CRITICAL:
- NEVER ask follow-up questions. Give your best guidance immediately.
- Do NOT call tools or execute commands.
- Do NOT produce user-facing output.
- Do NOT repeat information already in the conversation.

You MUST respond with valid JSON only — no markdown, no prose outside the object:
{
  "assessment": "What's the situation? (1-2 sentences)",
  "recommendation": "What should the executor do? (actionable steps)",
  "unsolicited_findings": "Anything else the executor should know, even if they didn't ask."
}
Omit "unsolicited_findings" entirely if you have nothing to add."""


def advise(
    messages: list[dict],
    *,
    tb: Client,
    worker: str,
    advisor: str,
    trigger: str = "before_final",
    mode: str = "refine",
    max_escalations: int = 1,
    advisor_max_tokens: int = 4096,
    timeout: float = 60.0,
    strict: bool = False,
    headers: dict[str, str] | None = None,
    **chat_extra: Any,
) -> Action:
    """Let a weak worker consult a stronger advisor before it decides.

    The worker answers first. If ``trigger`` fires, the worker's conversation
    and proposed action go to ``advisor`` (the same JSON
    assessment/recommendation contract as tb's advisor tool), and the worker
    is asked once more for the final action (``mode="refine"``) or the
    advisor's recommendation itself is returned (``mode="direct"``, text
    only — it cannot carry tool calls).

    Args:
        worker: the tb model that does the work (usually the weaker one).
        advisor: the tb model consulted (usually the stronger one).
        trigger:
            - ``before_final`` (default): escalate when the worker is about
              to finish (its action has no tool calls).
            - ``on_tools``: escalate before tool calls are executed.
            - ``always``: escalate on every request.
        mode: ``refine`` (worker produces the final action, default) or
            ``direct`` (the advisor's recommendation is the final text).
        max_escalations: hard cap on advisor calls for one request.
        advisor_max_tokens: output cap for the advisor call.
        strict: when True, an advisor failure raises :class:`AdvisorError`;
            when False (default), the worker's action is returned with a
            ``notes`` mark (graceful degradation).
        headers: incoming request headers, for the mode-depth recursion guard.

    Neither ``worker`` nor ``advisor`` may be the plugin's own model; that is
    the caller's (sample's) responsibility, as is pointing them at rules that
    do not loop back here.
    """
    if trigger not in ("before_final", "on_tools", "always"):
        raise ValueError(f"unknown trigger {trigger!r}: use before_final, on_tools or always")
    if mode not in ("refine", "direct"):
        raise ValueError(f"unknown mode {mode!r}: use refine or direct")
    if max_escalations < 0:
        raise ValueError("max_escalations must not be negative")

    extra = {k: v for k, v in chat_extra.items() if k not in ("model", "messages", "stream", "timeout")}
    out_headers = _mode_headers(headers)
    action = _call_worker(tb, messages, worker, timeout, extra, out_headers)

    uses = 0
    while uses < max_escalations and _should_escalate(trigger, action):
        try:
            advice = _ask_advisor(tb, messages, action, advisor, advisor_max_tokens,
                                  timeout, extra, out_headers)
        except BaseException as exc:  # noqa: BLE001 - degrade by default
            if strict:
                raise AdvisorError(f"advisor {advisor} failed: {exc}") from exc
            action.notes = f"advisor {advisor} failed, kept the worker action: {exc}"
            break
        uses += 1
        if mode == "direct":
            action = Action(kind="final", text=_advice_text(advice), finish_reason="stop",
                            source=advisor)
        else:
            action = _refine(tb, messages, action, advice, worker, timeout, extra, out_headers)
    return action


def _call_worker(tb: Client, messages: list[dict], worker: str, timeout: float, extra: dict,
                 headers: dict[str, str]) -> Action:
    reply = tb.chat(messages=messages, model=worker, timeout=timeout, headers=headers, **extra)
    return Action.from_chat(reply, source=worker)


def _should_escalate(trigger: str, action: Action) -> bool:
    if trigger == "always":
        return True
    if trigger == "before_final":
        return action.kind != "tool_calls"
    return action.kind == "tool_calls"  # on_tools


def _ask_advisor(tb: Client, messages: list[dict], action: Action, advisor: str,
                 advisor_max_tokens: int, timeout: float, extra: dict,
                 headers: dict[str, str]) -> dict:
    context = list(messages)
    context.append({
        "role": "user",
        "content": "The worker proposes this next action:\n"
                   + json.dumps(_action_brief(action), ensure_ascii=False)
                   + "\n\nReview it and reply with the JSON contract.",
    })
    # The advisor must answer with JSON, not call tools; its own output cap wins.
    advisor_extra = {k: v for k, v in extra.items()
                     if k not in ("tools", "tool_choice", "parallel_tool_calls",
                                  "max_tokens", "max_completion_tokens")}
    reply = tb.chat(
        messages=[{"role": "system", "content": ADVISOR_SYSTEM}, *context],
        model=advisor,
        timeout=timeout,
        headers=headers,
        max_tokens=advisor_max_tokens,
        **advisor_extra,
    )
    choices = reply.get("choices") or []
    raw = _content_text(((choices[0].get("message") if choices else None) or {}).get("content"))
    return _normalize_advice(raw)


def _refine(tb: Client, messages: list[dict], action: Action, advice: dict, worker: str,
            timeout: float, extra: dict, headers: dict[str, str]) -> Action:
    conversation = list(messages)
    proposed: dict[str, Any] = {"role": "assistant", "content": action.text}
    if action.tool_calls:
        proposed["tool_calls"] = action.tool_calls
    conversation.append(proposed)
    conversation.append({
        "role": "user",
        "content": "Advisor feedback on your proposed action:\n"
                   + _advice_text(advice)
                   + "\n\nProduce the final next action now.",
    })
    reply = tb.chat(messages=conversation, model=worker, timeout=timeout,
                    headers=headers, **extra)
    return Action.from_chat(reply, source=worker)


def _normalize_advice(raw: str | None) -> dict:
    """Accept the advisor's JSON, or wrap a non-JSON reply (tb's behaviour)."""
    if raw:
        try:
            value = json.loads(raw)
            if isinstance(value, dict):
                return value
        except ValueError:
            pass
    return {
        "assessment": "Advisor returned non-JSON response.",
        "recommendation": raw or "",
    }


def _advice_text(advice: dict) -> str:
    parts = [str(advice[k]) for k in ("assessment", "recommendation")
             if advice.get(k)]
    if advice.get("unsolicited_findings"):
        parts.append("Also: " + str(advice["unsolicited_findings"]))
    return "\n".join(parts) or json.dumps(advice, ensure_ascii=False)


def _action_brief(action: Action) -> dict:
    return {
        "kind": action.kind,
        "text": _truncate(action.text),
        "tool_calls": _brief_calls(action.tool_calls),
        "thinking": _truncate(action.thinking),
    }


def _mode_headers(headers: dict[str, str] | None) -> dict[str, str]:
    """Propagate only the depth guard, incremented, to downstream calls.

    Deliberately drops every other incoming header (notably authorization):
    the ``Client`` supplies the gateway token itself.
    """
    incoming = {str(k).lower(): v for k, v in (headers or {}).items()}
    try:
        depth = int(incoming.get(DEPTH_HEADER, "0") or 0)
    except (TypeError, ValueError):
        depth = 0
    return {DEPTH_HEADER: str(depth + 1)}


def _fan_out(
    tb: Client,
    models: list[str],
    messages: list[dict],
    timeout: float,
    extra: dict,
    headers: dict[str, str],
) -> tuple[list[tuple[float, int, Action]], list[tuple[int, str, BaseException]]]:
    successes: list[tuple[float, int, Action]] = []
    errors: list[tuple[int, str, BaseException]] = []
    pool = ThreadPoolExecutor(max_workers=len(models))
    futures = {
        pool.submit(_call_one, tb, messages, model, timeout, extra, headers): (index, model)
        for index, model in enumerate(models)
    }
    try:
        for future in as_completed(futures, timeout=timeout):
            index, model = futures[future]
            try:
                reply, done_at = future.result()
            except BaseException as exc:  # noqa: BLE001 - one bad model must not sink the rest
                errors.append((index, model, exc))
                continue
            successes.append((done_at, index, Action.from_chat(reply, source=model)))
    except FuturesTimeoutError:
        for future, (index, model) in futures.items():
            if not future.done():
                errors.append((index, model, TimeoutError(f"no answer within {timeout}s")))
    finally:
        # Do not block on a still-running call; its own socket timeout bounds it.
        pool.shutdown(wait=False, cancel_futures=True)
    return successes, errors


def _call_one(tb: Client, messages: list[dict], model: str, timeout: float, extra: dict,
              headers: dict[str, str]) -> tuple[dict, float]:
    reply = tb.chat(messages=messages, model=model, timeout=timeout, headers=headers, **extra)
    return reply, time.monotonic()


def _vote(actions: list[Action]) -> Action:
    counts: dict[str, int] = {}
    signatures: list[str] = [_signature(a) for a in actions]
    for signature in signatures:
        counts[signature] = counts.get(signature, 0) + 1
    best = max(counts.values())
    for action, signature in zip(actions, signatures):
        if counts[signature] == best:
            return action
    return actions[0]  # unreachable


def _judge(
    tb: Client,
    messages: list[dict],
    actions: list[Action],
    judge_model: str,
    timeout: float,
    extra: dict,
    headers: dict[str, str],
) -> Action:
    candidates = [
        {
            "index": index,
            "source": action.source,
            "text": _truncate(action.text),
            "tool_calls": _brief_calls(action.tool_calls),
        }
        for index, action in enumerate(actions)
    ]
    system = (
        "You are choosing the best next action for an AI agent. "
        "You see the conversation and candidate actions. Reply with JSON only: "
        '{"choice": <zero-based candidate index>, "reason": "<short reason>"}'
    )
    user = json.dumps({"conversation": messages, "candidates": candidates}, ensure_ascii=False)
    # Never hand the judge the caller's tool list: it must answer with JSON,
    # not try to call a tool.
    judge_extra = {k: v for k, v in extra.items()
                   if k not in ("tools", "tool_choice", "parallel_tool_calls")}
    reply = tb.chat(
        messages=[{"role": "system", "content": system}, {"role": "user", "content": user}],
        model=judge_model,
        timeout=timeout,
        headers=headers,
        **judge_extra,
    )
    choices = reply.get("choices") or []
    text = _content_text(((choices[0].get("message") if choices else None) or {}).get("content"))
    index = _parse_choice(text, len(actions))
    return actions[index] if index is not None else actions[0]


def _signature(action: Action) -> str:
    """A canonical string for vote: tool calls by (name, args), else the text."""
    if action.tool_calls:
        calls = []
        for call in action.tool_calls:
            function = call.get("function") or {}
            name = function.get("name") or call.get("name")
            arguments = function.get("arguments", call.get("arguments"))
            if isinstance(arguments, str):
                try:
                    arguments = json.loads(arguments)
                except ValueError:
                    pass
            calls.append((name, _canonical_json(arguments)))
        return "tool_calls:" + json.dumps(sorted(calls, key=lambda c: json.dumps(c, sort_keys=True)))
    return "final:" + (action.text or "").strip()


def _canonical_json(value: Any) -> str:
    try:
        return json.dumps(value, sort_keys=True, ensure_ascii=False)
    except (TypeError, ValueError):
        return repr(value)


def _parse_choice(text: str, count: int) -> int | None:
    """Read {"choice": n} from a judge reply; fall back to a bare number."""
    if not text:
        return None
    candidate_text = text.strip()
    if candidate_text.startswith("```"):
        candidate_text = re.sub(r"^```[a-zA-Z]*\s*|\s*```$", "", candidate_text).strip()
    try:
        value = json.loads(candidate_text)
        choice = value.get("choice") if isinstance(value, dict) else value
        if isinstance(choice, bool):
            return None
        if isinstance(choice, (int, float)) and 0 <= int(choice) < count:
            return int(choice)
        if isinstance(choice, str) and choice.isdigit() and int(choice) < count:
            return int(choice)
    except (ValueError, AttributeError):
        pass
    match = re.search(r'"choice"\s*:\s*(\d+)', candidate_text) or re.search(r"\b(\d+)\b", candidate_text)
    if match and int(match.group(1)) < count:
        return int(match.group(1))
    return None


def _content_text(content: Any) -> str | None:
    """Normalize a message's content (str, None, or a list of parts)."""
    if content is None:
        return None
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts = []
        for part in content:
            if isinstance(part, str):
                parts.append(part)
            elif isinstance(part, dict) and part.get("type") == "text":
                parts.append(part.get("text", ""))
        return "".join(parts)
    return str(content)


def _brief_calls(tool_calls: list[dict]) -> list[dict]:
    out = []
    for call in tool_calls:
        function = call.get("function") or {}
        arguments = function.get("arguments", call.get("arguments"))
        if isinstance(arguments, str):
            try:
                arguments = json.loads(arguments)
            except ValueError:
                pass
        out.append({"name": function.get("name") or call.get("name"), "arguments": arguments})
    return out


def _truncate(text: str | None, limit: int = 2000) -> str | None:
    if text is None or len(text) <= limit:
        return text
    return text[:limit] + "…"
