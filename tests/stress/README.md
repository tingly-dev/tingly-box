# tests/stress — memory soak for a real tb binary

Reproduces and measures memory growth (OOM tendency) of tingly-box on its own,
with no real model spend. Complements `harness duo` (`.design/harness-duo.md`),
which measures the per-request retention slope over the beta→OpenAI routes;
this soak drives the real `tb start` binary with mixed traffic for minutes,
including the Anthropic passthrough, the Web Tool (Server Tool) round, and the
dashboard reads.

| File | What |
|------|------|
| `mock_upstream.py` | Anthropic Messages + OpenAI Chat + DeepSeek web-tool mock on one port. Answers a declared web tool with a `tool_use` so the gateway runs its tool round. |
| `soak.py` | Starts the mock and `tb` (isolated HOME + config dir under `--out`), configures providers/rules over the API, drives traffic, samples post-GC heap / goroutines / RSS / child processes, saves heap profiles, prints slopes and the idle heap after traffic stops. |
| `build_at.sh` | Builds tb at a commit (detached worktree under `$TMPDIR`, out-of-tree go.work, libs/ from the main checkout) for comparing commits. |

```bash
# build a commit (committed state only; the bisect worktree is reused across calls)
tests/stress/build_at.sh $(git rev-parse HEAD) $TMPDIR/tb
python3 tests/stress/soak.py --tb-bin $TMPDIR/tb --out $TMPDIR/runs/x --dry-run
python3 tests/stress/soak.py --tb-bin $TMPDIR/tb --out $TMPDIR/runs/x --duration 600 --body-kb 1024
python3 tests/stress/soak.py ... --mix web_stream=1,web=1      # only Web Tool rounds
go tool pprof -top $TMPDIR/tb $TMPDIR/runs/x/heap-end.pb.gz     # what is retained when idle
```

Reading the result: under load the post-GC heap includes in-flight requests;
the signal is `idle_after_stop.heap_mb` (retained with nothing in flight) and
the heap slope over the post-warmup samples. Kinds: `plain_stream plain
web_stream web openai_stream openai dash`. Each run needs a fresh `--out`.
Python deps: `requests tqdm loguru`.
