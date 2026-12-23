#!/usr/bin/env python3
"""Coverage of Projects by feature area, from one or more Go cover profiles.

usage: projects-coverage-areas.py [--json] [--files] PROFILE...

Profiles may overlap (several test binaries with -coverpkg, a live harness run
with GOCOVERDIR converted by `go tool covdata textfmt`): a block counts as
covered when any profile ran it. Areas are lists of files; a file can sit in
more than one area. Prints one row per area (covered/total statements) and,
with --files, the least covered files of each area.
"""
import json
import re
import sys
from collections import defaultdict

P = "github.com/tingly-dev/tingly-box/projects/internal/project/"
AB = "github.com/tingly-dev/tingly-box/agentboot/"

# Areas of Projects behaviour worth driving end to end. Edit with the code.
AREAS = {
    "coordinator tools": [P + f for f in ("coordinator_tools.go", "coordinator_mcp.go", "tools.go", "tool_server.go", "session_tools_mcp.go")],
    "decision cards": [P + f for f in ("decision.go", "coordinator_auto_answer.go", "chat_answer.go")],
    "propose / auto-start": [P + f for f in ("autostart.go", "suggest_actions.go", "suggest_im.go")],
    # links*.go holds create_pr, merge, the stack checks and the refresher.
    "github / stacked PRs": [P + f for f in ("github_tools.go", "github.go", "github_gate.go", "github_repos.go", "pr_diff.go")] + [P + "links"],
    "liveness / background tasks": [P + f for f in ("background.go", "stalled.go")],
    "session import": [P + f for f in ("local_sessions.go",)],
    "sent files": [P + f for f in ("published_file.go", "published_files.go", "coordinator_files.go")],
    "next-prompt suggestions": [P + f for f in ("next_prompt.go",)],
    "notify / cite / user-said": [P + f for f in ("notify_tool.go", "coordinator_notify.go", "cite.go", "relay.go", "envelope.go")],
    "schedules": [P + f for f in ("scheduler.go", "schedule_run.go", "schedule_time.go", "coordinator_schedule_tools.go")],
    "worktree / shared layout": [P + f for f in ("layout.go", "launch.go", "git.go", "git_access.go", "sandbox.go", "thread_cleanup.go")],
    "turns / stop / resume": [P + f for f in ("worker_turn.go", "queue.go", "restart.go", "threads.go", "coordinator_session.go", "coordinator_insert.go", "coordinator_hold.go", "send_modes.go")],
    "permissions": [P + f for f in ("permission_tool.go", "approval.go")],
    "agentboot engine": [AB + "engine/"],
    "agentboot claude process": [AB + "claude/", AB + "process/", AB + "persistent_session.go", AB + "runner_execute.go", AB + "conductor.go"],
}
SCOPES = {"projects/internal/project": P, "projects (all)": "github.com/tingly-dev/tingly-box/projects/", "agentboot (all)": AB}

LINE = re.compile(r"^(.+):(\d+)\.(\d+),(\d+)\.(\d+) (\d+) (\d+)$")


def load(paths):
    blocks = {}  # (file, span) -> [stmts, hit]
    for path in paths:
        with open(path) as f:
            for line in f:
                m = LINE.match(line.strip())
                if not m:
                    continue
                key = (m[1], m[2], m[3], m[4], m[5])
                stmts, hit = int(m[6]), int(m[7]) > 0
                b = blocks.setdefault(key, [stmts, False])
                b[1] = b[1] or hit
    files = defaultdict(lambda: [0, 0])
    for (file, *_), (stmts, hit) in blocks.items():
        files[file][1] += stmts
        if hit:
            files[file][0] += stmts
    return files


def sums(files, prefixes):
    cov = tot = 0
    for f, (c, t) in files.items():
        if any(f == p or (p.endswith("/") and f.startswith(p)) or (not p.endswith(".go") and f.startswith(p)) for p in prefixes):
            cov, tot = cov + c, tot + t
    return cov, tot


def main(argv):
    as_json = "--json" in argv
    show_files = "--files" in argv
    paths = [a for a in argv if not a.startswith("--")]
    if not paths:
        print(__doc__, file=sys.stderr)
        return 2
    files = load(paths)
    rows = []
    for name, prefixes in list(SCOPES.items()) + list(AREAS.items()):
        if isinstance(prefixes, str):
            prefixes = [prefixes]
        cov, tot = sums(files, prefixes)
        rows.append({"area": name, "covered": cov, "total": tot, "pct": round(100 * cov / tot, 1) if tot else 0.0})
    if as_json:
        json.dump(rows, sys.stdout, indent=1)
        print()
        return 0
    print(f"{'area':32} {'covered':>8} {'total':>6} {'pct':>6}")
    for r in rows:
        print(f"{r['area']:32} {r['covered']:8} {r['total']:6} {r['pct']:5.1f}%")
    if show_files:
        for name, prefixes in AREAS.items():
            fs = sorted((c / t if t else 0, f, c, t) for f, (c, t) in files.items() if any(f == p or (not p.endswith(".go") and f.startswith(p)) for p in prefixes))
            print(f"\n{name}:")
            for pct, f, c, t in fs[:6]:
                print(f"  {100 * pct:5.1f}% {c:4}/{t:<4} {f.rsplit('/', 2)[-2] + '/' + f.rsplit('/', 1)[-1]}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
