#!/usr/bin/env bash
# Test the runner and the lib.sh helpers the frontend checks use, offline in a
# few seconds: worker_budget, vitest_shard / first_shard, no_tmp_leaks, and `run` against
# fixture checks (a failing check fails the run with exit 1 and its log, a
# skip does not, and the next run starts the longest check first).
# CI: verify-ci.yml (actionlint + shellcheck job).
# paths: script/ci/lib.sh script/ci/run
. "$(dirname "$0")/../lib.sh" "$@"
[ -n "$DRY_RUN" ] && { log "dry run: would test worker_budget, vitest_shard and run on fixture checks"; exit 0; }

fails=0
eq() { # eq WHAT WANT GOT
  if [ "$2" = "$3" ]; then printf 'ok   %s\n' "$1"; else printf 'FAIL %s: want %q, got %q\n' "$1" "$2" "$3"; fails=$((fails + 1)); fi
}

# worker_budget CORES LOAD SHARE
eq "budget: idle 80 cores, 1 check → cap 8" 8 "$(worker_budget 80 1.5 1)"
eq "budget: 80 cores at load 60, 2 checks → 5" 5 "$(worker_budget 80 60 2)"
eq "budget: overloaded host → floor 2" 2 "$(worker_budget 80 120 1)"
eq "budget: 4 cores idle → floor 2" 2 "$(worker_budget 4 0.1 1)"
eq "budget: share 0 counts as 1" 8 "$(worker_budget 80 0 0)"

eq "workers: CI_WORKERS wins" "--maxWorkers=3" "$(CI_WORKERS=3 workers_flag --maxWorkers)"
eq "workers: nothing in CI" "" "$(CI=true CI_WORKERS='' workers_flag --maxWorkers)"
got="$(CI='' CI_WORKERS='' CI_NOTE_FILE=/dev/null CI_WORKER_SHARE=1 workers_flag --maxWorkers 2>/dev/null)"
[[ $got =~ ^--maxWorkers=[2-8]$ ]] && got=in-range
eq "workers: local default within 2..8" in-range "$got"

eq "shard: unset → nothing" "" "$(CI_SHARD='' vitest_shard)"
eq "shard: 2/2" "--shard=2/2" "$(CI_SHARD=2/2 vitest_shard)"
for bad in 0/2 3/2 x 1/ 1-2; do
  rc=0; (CI_SHARD="$bad" vitest_shard) >/dev/null 2>&1 || rc=$?
  eq "shard: '$bad' is rejected" 1 "$rc"
done
rc=0; (CI_SHARD=1/2 first_shard) || rc=$?; eq "first_shard: 1/2" 0 "$rc"
rc=0; (CI_SHARD='' first_shard) || rc=$?; eq "first_shard: unsharded" 0 "$rc"
rc=0; (CI_SHARD=2/2 first_shard) || rc=$?; eq "first_shard: 2/2" 1 "$rc"

scratch="$(mktemp -d "${TMPDIR:-/tmp}/ci-lib-check.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT

# no_tmp_leaks: a clean command passes, a leak fails, the command's own exit
# code wins, and the scratch TMPDIR is gone in every case.
leaks="$scratch/leaks"
mkdir -p "$leaks"
rc=0; (TMPDIR="$leaks" no_tmp_leaks bash -c 'd="$(mktemp -d)"; rm -rf "$d"') 2>/dev/null || rc=$?
eq "no_tmp_leaks: a clean command passes" 0 "$rc"
rc=0; (TMPDIR="$leaks" no_tmp_leaks bash -c 'mktemp -d >/dev/null') 2>/dev/null || rc=$?
eq "no_tmp_leaks: a leak fails" 1 "$rc"
rc=0; (TMPDIR="$leaks" no_tmp_leaks bash -c 'mktemp -d >/dev/null; exit 7') 2>/dev/null || rc=$?
eq "no_tmp_leaks: the command's failure wins" 7 "$rc"
eq "no_tmp_leaks: its TMPDIR is removed" "" "$(ls -A "$leaks")"

# run against fixture checks, with its own durations store.
fx="$scratch/checks"
mkdir -p "$fx" "$scratch/cache"
fixture() { # fixture NAME BODY
  printf '#!/usr/bin/env bash\n# fixture %s\n%s\n' "$1" "$2" >"$fx/$1.sh"
  chmod +x "$fx/$1.sh"
}
fixture a-short 'echo short'
fixture b-long 'sleep 2; echo long'
fixture c-fail 'echo "planted failure"; exit 1'
fixture d-skip 'echo "missing thing" >"$CI_SKIP_FILE"; exit 3'
# Test checks are the ones with a line starting workers="$(workers_flag (as
# frontend-test); f-mention only names it, like this file.
share_body='workers_flag() { :; }
workers="$(workers_flag)"
echo "share=$CI_WORKER_SHARE"'
fixture e-share "$share_body"
fixture e-share2 "$share_body"
fixture f-mention 'echo "workers_flag is only mentioned here"'
fx_log() { cat "$(sed -n 's/.*logs in \([^)]*\)).*/\1/p' "$scratch/out")/$1.log" 2>/dev/null; }
has() { if grep -q "$1" "$scratch/out"; then echo yes; else echo no; fi; }
run_fx() { TMPDIR="$scratch" CI='' CI_MODE=quick CI_CHECKS_DIR="$fx" CI_CACHE_DIR="$scratch/cache" "$ROOT/script/ci/run" "$@" >"$scratch/out" 2>&1; }

rc=0; run_fx a-short b-long -j 1 || rc=$?
eq "run: passing checks exit 0" 0 "$rc"
rc=0; run_fx a-short d-skip || rc=$?
eq "run: a skip does not fail the run" 0 "$rc"
eq "run: the skip is listed" yes "$(has '^skip .*d-skip')"
rc=0; run_fx a-short c-fail b-long || rc=$?
eq "run: a failing check fails the run" 1 "$rc"
eq "run: the failed check's log is printed" yes "$(has 'planted failure')"
eq "run: the other checks still run" yes "$(has '^ok .*b-long')"
rm -rf "$scratch/cache/durations" # no recorded times: c-fail starts first
rc=0; run_fx c-fail b-long --stop -j 1 || rc=$?
eq "run --stop: exit 1" 1 "$rc"
eq "run --stop: the rest is not run" yes "$(has '^not run .*b-long')"

# Record b-long 2s, a-short 0s; the next run starts b-long first.
run_fx a-short b-long -j 1 || true
run_fx a-short b-long -j 1 || true
eq "run: longest first by the last time" "▶ b-long" "$(grep -m1 '^▶' "$scratch/out")"
eq "run: the summary keeps the given order" "a-short" \
  "$(sed -n '/^status/{n;p;q}' "$scratch/out" | awk '{print $2}')"
# A new check (no recorded time) goes first.
fixture 0-new 'echo new'
run_fx a-short b-long 0-new -j 1 || true
eq "run: an unknown check starts first" "▶ 0-new" "$(grep -m1 '^▶' "$scratch/out")"

# Two test checks and a mention: CI_WORKER_SHARE=2; with -j 1 it is 1.
run_fx e-share e-share2 f-mention || true
eq "run: CI_WORKER_SHARE counts the test checks" "share=2" "$(fx_log e-share)"
run_fx e-share e-share2 f-mention -j 1 || true
eq "run: CI_WORKER_SHARE is at most -j" "share=1" "$(fx_log e-share)"

[ "$fails" = 0 ] || die "$fails case(s) failed"
log "all cases passed"
