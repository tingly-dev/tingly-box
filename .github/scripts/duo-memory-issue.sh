#!/usr/bin/env bash
# Keeps one open tracking issue for the scheduled memory check (memory.yml):
#
#   failure  → comment on the open issue, or open one if there is none
#   success  → comment on the open issue and close it (no issue: nothing)
#
# The issue is found by its exact title, so a red night after a red night adds
# a comment instead of a new issue, and a fix closes it on the next green run.
#
# Usage:
#   duo-memory-issue.sh <failure|success> <summary.md>
#
# Env: GH_TOKEN (issues: write), GITHUB_REPOSITORY, GITHUB_SERVER_URL,
# GITHUB_RUN_ID, GITHUB_SHA. DRY_RUN=1 prints the gh calls instead.
set -euo pipefail

OUTCOME="${1:?usage: duo-memory-issue.sh <failure|success> <summary.md>}"
SUMMARY="${2:?usage: duo-memory-issue.sh <failure|success> <summary.md>}"

TITLE="Scheduled memory regression check is failing"
RUN_URL="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"

gh_() {
    if [ "${DRY_RUN:-}" = "1" ]; then
        echo "gh $*"
    else
        gh "$@"
    fi
}

existing=$(gh issue list --repo "$GITHUB_REPOSITORY" --state open --limit 50 \
    --search "in:title \"$TITLE\"" --json number,title \
    --jq "map(select(.title == \"$TITLE\")) | .[0].number // empty")

body_file=$(mktemp)
trap 'rm -f "$body_file"' EXIT

case "$OUTCOME" in
failure)
    {
        echo "Run: $RUN_URL (commit \`${GITHUB_SHA:0:12}\`)"
        echo
        if [ -s "$SUMMARY" ]; then cat "$SUMMARY"; else echo "No summary was produced; see the run log."; fi
        echo
        echo "Artifacts on the run: per-route timeline CSVs, per-instance heap profiles"
        echo "(\`duo-<route>-<tb>-{baseline,final}.pb.gz\`) and the JSON report."
        echo "How to read them: \`cli/harness/README.md\` → Tier Duo → Scheduled memory check."
    } >"$body_file"
    if [ -n "$existing" ]; then
        gh_ issue comment "$existing" --repo "$GITHUB_REPOSITORY" --body-file "$body_file"
    else
        gh_ issue create --repo "$GITHUB_REPOSITORY" --title "$TITLE" --body-file "$body_file"
    fi
    ;;
success)
    if [ -n "$existing" ]; then
        echo "Passing again: $RUN_URL (commit \`${GITHUB_SHA:0:12}\`)." >"$body_file"
        gh_ issue comment "$existing" --repo "$GITHUB_REPOSITORY" --body-file "$body_file"
        gh_ issue close "$existing" --repo "$GITHUB_REPOSITORY"
    fi
    ;;
*)
    echo "unknown outcome: $OUTCOME" >&2
    exit 2
    ;;
esac
