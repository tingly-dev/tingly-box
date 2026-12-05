#!/usr/bin/env bash
# Renders a `harness duo --json` report as a short Markdown summary: one row
# per memory route with each instance's post-GC retention slope (KB kept per
# request, the failure signal) next to the limit, plus churn, burst peak and
# RSS for context. Used by memory.yml for the step summary, the artifact and
# the tracking issue; works on any local report too.
#
# Usage:
#   duo-memory-summary.sh <report.json> <max-slope-kb>
#
# A missing or unparsable report (the harness died before emitting JSON) still
# yields a summary that says so, so a boot failure is not mistaken for a pass.
set -euo pipefail

REPORT="${1:?usage: duo-memory-summary.sh <report.json> <max-slope-kb>}"
LIMIT="${2:?usage: duo-memory-summary.sh <report.json> <max-slope-kb>}"

if ! jq -e '.memory | length > 0' "$REPORT" >/dev/null 2>&1; then
    echo "**Duo memory: no report.** The harness exited before writing a memory report (see the run log)."
    exit 0
fi

jq -r --argjson limit "$LIMIT" '
  def r1: . * 10 | round / 10;
  def r0: round;
  def verdict: if . > $limit then "**LEAK**" else "ok" end;
  (if .pass then "**Duo memory: PASS**" else "**Duo memory: FAIL**" end)
    + " (limit \($limit) KB/request per instance, post-GC)",
  "",
  "| route | body MB | batch | tb1 KB/req | tb2 KB/req | verdict | tb2 churn MB/req | tb2 burst peak MB | tb2 RSS base→peak→idle MB |",
  "|---|---|---|---|---|---|---|---|---|",
  (.memory[] |
    ([.tb1.retention_slope_kb_per_request, .tb2.retention_slope_kb_per_request] | max) as $worst |
    "| \(.route) | \(.body_bytes / 1048576 | r1) | \(.batch_requests) "
    + "| \(.tb1.retention_slope_kb_per_request | r1) | \(.tb2.retention_slope_kb_per_request | r1) "
    + "| \($worst | verdict) "
    + "| \(.tb2.alloc_churn_mb_per_request | r1) | \(.tb2.concurrent_peak_heap_mb | r0) "
    + "| \(.tb2.baseline_rss_mb | r0)→\(.tb2.peak_rss_mb | r0)→\(.tb2.final_rss_mb | r0) |")
' "$REPORT"
