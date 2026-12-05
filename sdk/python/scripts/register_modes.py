#!/usr/bin/env python3
"""Register a running fuse/advisor provider with tb.

Does the three calls a user would make in the UI:

    POST /api/v2/providers               create a self-hosted Custom endpoint
    POST /api/v2/provider-models/{uuid}  discover the plugin's model names
    POST /api/v1/rule (per model)        route a tb model name to the plugin

The two providers are separate processes, so each gets its own provider row
and rules. Use the focused wrappers with their defaults:

    python sdk/python/scripts/register_fuse.py \
      --tb http://127.0.0.1:12580 --token "$USER_TOKEN" --plugin http://127.0.0.1:8770
    python sdk/python/scripts/register_advisor.py \
      --tb http://127.0.0.1:12580 --token "$USER_TOKEN" --plugin http://127.0.0.1:8771

Or this generic form with an explicit model list:

    python sdk/python/scripts/register_modes.py \
      --tb http://127.0.0.1:12580 --token "$USER_TOKEN" \
      --plugin http://127.0.0.1:8770 --models fuse,fuse-vote

The token is tb's **UserToken** (the admin plane; `config.json.user_token` in
the tb config dir), not the gateway token used for `/tingly/*` calls.
Stdlib only.
"""

import argparse
import json
import sys
import urllib.error
import urllib.request


def request(base, path, token, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(
        base.rstrip("/") + path,
        data=data,
        method=method,
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {token}"},
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            return json.load(resp)
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode("utf-8", "replace")
        raise SystemExit(f"{method} {path} -> HTTP {exc.code}: {detail}") from exc


def main(argv=None, default_models: str | None = None, default_name: str = "tingly-modes",
         default_plugin: str = "http://127.0.0.1:8770"):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--tb", required=True, help="tb base URL, e.g. http://127.0.0.1:12580")
    parser.add_argument("--token", required=True, help="tb UserToken (admin plane)")
    parser.add_argument("--plugin", default=default_plugin, help="modes plugin base URL")
    parser.add_argument("--name", default=default_name, help="provider name in tb")
    parser.add_argument("--api-style", default="openai", choices=["openai", "anthropic"])
    parser.add_argument("--anthropic-base", help="Dual endpoint Anthropic base URL (optional)")
    parser.add_argument("--scenario", default="openai", help="tb scenario for the rules")
    parser.add_argument("--models", default=default_models,
                        help="comma-separated plugin model names to route")
    args = parser.parse_args(argv)

    if not args.models:
        parser.error("--models is required (or use register_fuse.py / register_advisor.py)")
    models = [m.strip() for m in args.models.split(",") if m.strip()]
    if not models:
        raise SystemExit("--models must name at least one model")

    provider = {
        "name": args.name,
        "api_base": args.plugin.rstrip("/") + "/v1",
        "api_style": args.api_style,
        "no_key_required": True,
        # tb's Anthropic client refuses an empty key even when none is checked.
        "token": "not-required" if args.api_style == "anthropic" else "",
    }
    if args.anthropic_base:
        provider["api_base_anthropic"] = args.anthropic_base.rstrip("/")

    created = request(args.tb, "/api/v2/providers", args.token, method="POST", body=provider)
    uuid = created["data"]["uuid"]
    print(f"provider {uuid}: {provider['name']} -> {provider['api_base']}")

    discovered = request(args.tb, f"/api/v2/provider-models/{uuid}", args.token, method="POST")
    available = json.dumps(discovered)
    for model in models:
        if model not in available:
            print(f"warning: {model!r} was not in the discovered models of {uuid}", file=sys.stderr)

    for model in models:
        rule = {
            "scenario": args.scenario,
            "request_model": model,
            "response_model": model,
            "active": True,
            "services": [{"provider": uuid, "model": model, "weight": 1, "active": True}],
        }
        request(args.tb, "/api/v1/rule", args.token, method="POST", body=rule)
        print(f"rule: {args.scenario} {model} -> {uuid}/{model}")

    print(f"done. call /tingly/{args.scenario}/v1/chat/completions with model=<one of {models}>")


if __name__ == "__main__":
    main()
