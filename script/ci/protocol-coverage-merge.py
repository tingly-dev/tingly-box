#!/usr/bin/env python3
"""Merge Go coverage profiles (set/count/atomic) and print coverage per package.

usage: protocol-coverage-merge.py PROFILE... — a block counts as covered if any profile covered it.
Prints one row per profile too, so the contribution of each source is visible.
"""
import collections
import sys

MODULE = "github.com/tingly-dev/tingly-box/"


def read(path):
    blocks = {}
    with open(path) as fh:
        for line in fh:
            if line.startswith("mode:") or not line.strip():
                continue
            key, stmts, count = line.rsplit(" ", 2)
            # `go test` over several packages repeats a block once per test binary (mostly with count 0):
            # a block is covered if any occurrence is.
            blocks[key] = (int(stmts), int(count) > 0 or blocks.get(key, (0, False))[1])
    return blocks


def per_pkg(blocks):
    total, hit = collections.Counter(), collections.Counter()
    for key, (stmts, covered) in blocks.items():
        pkg = key.rsplit(":", 1)[0].rsplit("/", 1)[0].removeprefix(MODULE)
        total[pkg] += stmts
        if covered:
            hit[pkg] += stmts
    return total, hit


def main(paths):
    profiles = [read(p) for p in paths]
    merged = {}
    for blocks in profiles:
        for key, (stmts, covered) in blocks.items():
            merged[key] = (stmts, covered or merged.get(key, (stmts, False))[1])
    rows = [(p.rsplit("/", 1)[-1], *per_pkg(b)) for p, b in zip(paths, profiles)]
    rows.append(("merged", *per_pkg(merged)))
    names = sorted(rows[-1][1])
    head = "".join(f"{n:>12}" for n, _, _ in rows)
    print(f"{'package':<46}{head}")
    for pkg in names:
        cells = "".join(f"{100 * h[pkg] / t[pkg]:>11.1f}%" if t[pkg] else f"{'-':>12}" for _, t, h in rows)
        print(f"{pkg:<46}{cells}")
    cells = "".join(f"{100 * sum(h.values()) / sum(t.values()):>11.1f}%" for _, t, h in rows)
    print(f"{'TOTAL':<46}{cells}")


if __name__ == "__main__":
    main(sys.argv[1:])
