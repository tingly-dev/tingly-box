#!/usr/bin/env python3
"""Soak / stress run of a real tingly-box (tb) binary for memory growth (OOM).

What it does
  1. Starts mock_upstream.py (Anthropic + OpenAI + DeepSeek web-tool mock).
  2. Starts `tb start --no-daemon` with an ISOLATED HOME and config dir under
     --out (never touches ~/.tingly-box), DEEPSEEK_BASE_URL pointed at the mock.
  3. Configures it over its own HTTP API: providers -> mock, three rules:
       stress-plain   anthropic scenario, plain proxy
       stress-web     anthropic scenario, rule flag web_tool (Server Tool round)
       stress-openai  openai scenario, plain proxy
  4. Drives mixed traffic for --duration seconds with --workers threads
     (streaming / non-streaming, --body-mb conversations, web-tool rounds,
     dashboard reads: usage stats/timeseries/records, request log list+detail).
  5. Every --sample-every seconds records post-GC heap (/api/v1/debug/memstats?gc=true),
     goroutines, process RSS and child processes (RSS + count) to samples.csv,
     and saves heap profiles (/api/v1/debug/pprof/heap?gc=true) at warmup end,
     at the middle and at the end (plus :6060 goroutine dumps when --pprof).
  6. Prints a verdict: least-squares slope of post-GC heap / RSS over the
     post-warmup samples (MB per 1k requests and MB per minute).

Usage
  python3 tests/stress/soak.py --tb-bin ./tb --out runs/main --duration 600
  python3 tests/stress/soak.py --tb-bin ./tb --out runs/x --dry-run   # print plan only
  python3 tests/stress/soak.py ... --mix web=1                        # only web-tool traffic
"""

import argparse
import csv
import json
import os
import random
import signal
import subprocess
import sys
import threading
import time
from pathlib import Path

import requests
from loguru import logger
from tqdm import tqdm

HERE = Path(__file__).resolve().parent

DEFAULT_MIX = "plain_stream=3,plain=2,web_stream=3,web=2,openai_stream=1,openai=1,dash=1"


# ----------------------------------------------------------------- helpers

def parse_mix(spec):
    mix = {}
    for part in spec.split(","):
        if not part.strip():
            continue
        k, _, v = part.partition("=")
        mix[k.strip()] = float(v or 1)
    unknown = set(mix) - set(KINDS)
    if unknown:
        raise SystemExit(f"unknown traffic kinds {sorted(unknown)}; known: {sorted(KINDS)}")
    return mix


def conversation(body_kb, turns=8):
    """Alternating user/assistant history totalling ~body_kb, Claude-Code shaped."""
    per = max(1, body_kb * 1024 // turns)
    chunk = ("x" * 63 + "\n") * (per // 64 + 1)
    msgs = []
    for i in range(turns - 1):
        role = "user" if i % 2 == 0 else "assistant"
        msgs.append({"role": role, "content": [{"type": "text", "text": f"turn {i} {random.random()} " + chunk[:per]}]})
    msgs.append({"role": "user", "content": [{"type": "text", "text": "Search the web for the answer."}]})
    return msgs


def proc_rss_kb(pid):
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1])
    except OSError:
        pass
    return 0


def descendants(pid):
    """All descendant pids of pid (from /proc/*/stat ppid links)."""
    children = {}
    for d in os.listdir("/proc"):
        if not d.isdigit():
            continue
        try:
            with open(f"/proc/{d}/stat") as f:
                fields = f.read().rsplit(")", 1)[1].split()
            children.setdefault(int(fields[1]), []).append(int(d))
        except (OSError, IndexError, ValueError):
            continue
    out, stack = [], [pid]
    while stack:
        for c in children.get(stack.pop(), []):
            out.append(c)
            stack.append(c)
    return out


def lstsq_slope(xs, ys):
    n = len(xs)
    if n < 2:
        return 0.0
    mx, my = sum(xs) / n, sum(ys) / n
    den = sum((x - mx) ** 2 for x in xs)
    return 0.0 if den == 0 else sum((x - mx) * (y - my) for x, y in zip(xs, ys)) / den


# ----------------------------------------------------------------- tb wiring

class TB:
    def __init__(self, args):
        self.args = args
        self.base = f"http://127.0.0.1:{args.port}"
        self.out = Path(args.out).resolve()
        self.home = self.out / "home"
        self.cfg = self.out / "cfg"
        self.proc = None
        self.user_token = self.model_token = None
        self.s = requests.Session()

    def start(self):
        self.home.mkdir(parents=True, exist_ok=True)
        env = dict(os.environ)
        env.update({
            "HOME": str(self.home),
            "DEEPSEEK_BASE_URL": f"http://127.0.0.1:{self.args.mock_port}/deepseek",
            "TINGLY_BOX_START_TIMEOUT": "120s",
        })
        cmd = [self.args.tb_bin, "start", "--no-daemon", "--port", str(self.args.port),
               "--config-dir", str(self.cfg)]
        if self.args.pprof:
            cmd.append("--pprof")
        log = open(self.out / "tb.log", "w")
        logger.info("starting tb: {}", " ".join(cmd))
        self.proc = subprocess.Popen(cmd, env=env, stdout=log, stderr=subprocess.STDOUT,
                                     stdin=subprocess.DEVNULL, start_new_session=True)
        deadline = time.time() + 120
        while time.time() < deadline:
            if self.proc.poll() is not None:
                raise SystemExit(f"tb exited early ({self.proc.returncode}); see {self.out / 'tb.log'}")
            try:
                if self.s.get(self.base + "/api/v1/info/health", timeout=2).ok:
                    break
            except requests.RequestException:
                pass
            time.sleep(0.5)
        else:
            raise SystemExit("tb did not become healthy in 120s")
        conf = json.loads((self.cfg / "config.json").read_text())
        self.user_token, self.model_token = conf["user_token"], conf["model_token"]
        logger.info("tb healthy at {} (pid {})", self.base, self.proc.pid)

    def stop(self):
        if self.proc and self.proc.poll() is None:
            os.killpg(self.proc.pid, signal.SIGTERM)
            try:
                self.proc.wait(20)
            except subprocess.TimeoutExpired:
                os.killpg(self.proc.pid, signal.SIGKILL)

    def api(self, method, path, version="v1", **kw):
        h = {"Authorization": "Bearer " + self.user_token}
        r = self.s.request(method, f"{self.base}/api/{version}{path}", headers=h, timeout=60, **kw)
        if not r.ok:
            raise RuntimeError(f"{method} {path}: {r.status_code} {r.text[:300]}")
        return r

    def configure(self):
        mock = f"http://127.0.0.1:{self.args.mock_port}"
        uuids = {}
        for name, base, style in [("stress-anthropic", mock + "/anthropic", "anthropic"),
                                  ("stress-openai", mock + "/openai/v1", "openai")]:
            r = self.api("POST", "/providers", version="v2", json={"name": name, "api_base": base, "api_style": style,
                                                      "token": "sk-mock", "enabled": True})
            data = r.json().get("data") or {}
            uuids[name] = data.get("uuid") or data.get("UUID") or name
        lb = {"type": "random", "params": {}}

        def rule(uuid, scenario, provider, flags=None):
            body = {"uuid": uuid, "scenario": scenario, "request_model": uuid, "response_model": "mock-model",
                    "services": [{"provider": uuids[provider], "model": "mock-model", "weight": 1,
                                  "active": True, "time_window": 300}],
                    "lb_tactic": lb, "active": True}
            if flags:
                body["flags"] = flags
            self.api("POST", "/rule", json=body)

        rule("stress-plain", "anthropic", "stress-anthropic")
        rule("stress-web", "anthropic", "stress-anthropic", {"web_tool": "mcp_web_search,mcp_web_fetch"})
        rule("stress-openai", "openai", "stress-openai")
        try:
            self.api("PUT", "/webtool/setup", json={
                "backends": {"mcp_web_search": "deepseek", "mcp_web_fetch": "deepseek"},
                "keys": {"DEEPSEEK_API_KEY": "sk-mock-deepseek"}})
        except RuntimeError as e:  # older builds (bisecting) have no Web Tool setup API
            logger.error("web tool setup unavailable, web traffic will not run a tool round: {}", e)
        logger.info("configured providers {} and rules stress-plain/stress-web/stress-openai", uuids)

    def memstats(self):
        for _ in range(5):
            r = self.s.get(self.base + "/api/v1/debug/memstats?gc=true",
                           headers={"Authorization": "Bearer " + self.user_token}, timeout=30)
            m = r.json()
            if m.get("gc_forced"):
                return m
            time.sleep(1.1)  # forced GC is throttled to 1/s
        return m

    def heap_profile(self, path):
        for _ in range(5):
            r = self.s.get(self.base + "/api/v1/debug/pprof/heap?gc=true",
                           headers={"Authorization": "Bearer " + self.user_token}, timeout=60)
            if r.status_code == 429:
                time.sleep(1.1)
                continue
            r.raise_for_status()
            Path(path).write_bytes(r.content)
            return
        logger.error("heap profile throttled, skipped {}", path)

    def goroutine_dump(self, path):
        if not self.args.pprof:
            return
        try:
            r = requests.get("http://127.0.0.1:6060/debug/pprof/goroutine?debug=1", timeout=30)
            Path(path).write_text(r.text)
        except requests.RequestException as e:
            logger.error("goroutine dump failed: {}", e)


# ----------------------------------------------------------------- traffic

def _anthropic(tb, model, stream, body_kb):
    body = {"model": model, "max_tokens": 1024, "stream": stream, "messages": conversation(body_kb),
            "system": [{"type": "text", "text": "You are a stress test."}]}
    h = {"x-api-key": tb.model_token, "anthropic-version": "2023-06-01", "content-type": "application/json"}
    r = tb.s.post(tb.base + "/tingly/anthropic/v1/messages", json=body, headers=h, stream=stream, timeout=180)
    n = 0
    for chunk in r.iter_content(8192):
        n += len(chunk)
    if r.status_code != 200:
        raise RuntimeError(f"anthropic {model} {r.status_code}: {r.text[:200]}")
    return n


def _openai(tb, stream, body_kb):
    msgs = [{"role": m["role"], "content": m["content"][0]["text"]} for m in conversation(body_kb)]
    body = {"model": "stress-openai", "stream": stream, "messages": msgs}
    r = tb.s.post(tb.base + "/tingly/openai/v1/chat/completions", json=body,
                  headers={"Authorization": "Bearer " + tb.model_token}, stream=stream, timeout=180)
    n = 0
    for chunk in r.iter_content(8192):
        n += len(chunk)
    if r.status_code != 200:
        raise RuntimeError(f"openai {r.status_code}: {r.text[:200]}")
    return n


def _dash(tb, _stream, _kb):
    paths = ["/usage/stats", "/usage/timeseries?interval=hour", "/usage/records?limit=50",
             "/usage/performance", "/requests?limit=50"]
    n = 0
    for p in paths:
        n += len(tb.api("GET", p).content)
    items = (tb.api("GET", "/requests?limit=5").json() or {})
    for it in (items.get("data") or items.get("requests") or [])[:2]:
        rid = it.get("id") or it.get("request_id")
        if rid:
            n += len(tb.api("GET", f"/requests/{rid}").content)
    return n


KINDS = {
    "plain_stream": lambda tb, kb: _anthropic(tb, "stress-plain", True, kb),
    "plain": lambda tb, kb: _anthropic(tb, "stress-plain", False, kb),
    "web_stream": lambda tb, kb: _anthropic(tb, "stress-web", True, kb),
    "web": lambda tb, kb: _anthropic(tb, "stress-web", False, kb),
    "openai_stream": lambda tb, kb: _openai(tb, True, kb),
    "openai": lambda tb, kb: _openai(tb, False, kb),
    "dash": lambda tb, kb: _dash(tb, None, kb),
}


# ----------------------------------------------------------------- main

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--tb-bin", required=True, help="tingly-box binary to test")
    ap.add_argument("--out", required=True, help="run directory (isolated HOME/config live here)")
    ap.add_argument("--port", type=int, default=19080)
    ap.add_argument("--mock-port", type=int, default=19081)
    ap.add_argument("--duration", type=int, default=600, help="seconds of traffic")
    ap.add_argument("--warmup", type=int, default=60, help="seconds excluded from the slope")
    ap.add_argument("--sample-every", type=int, default=15)
    ap.add_argument("--workers", type=int, default=6)
    ap.add_argument("--body-kb", type=int, default=1024, help="conversation size per proxied request")
    ap.add_argument("--reply-kb", type=int, default=16)
    ap.add_argument("--tool-kb", type=int, default=32)
    ap.add_argument("--mix", default=DEFAULT_MIX, help=f"kind=weight list (default {DEFAULT_MIX})")
    ap.add_argument("--pprof", action="store_true", help="also start tb's :6060 pprof for goroutine dumps")
    ap.add_argument("--dry-run", action="store_true", help="print the plan and exit")
    args = ap.parse_args()
    mix = parse_mix(args.mix)
    out = Path(args.out).resolve()
    if args.dry_run:
        print(json.dumps({"tb_bin": args.tb_bin, "out": str(out), "isolated_home": str(out / "home"),
                          "config_dir": str(out / "cfg"), "port": args.port, "mock_port": args.mock_port,
                          "duration_s": args.duration, "warmup_s": args.warmup, "workers": args.workers,
                          "body_kb": args.body_kb, "mix": mix}, indent=2))
        return
    real = (Path.home() / ".tingly-box").resolve()
    if Path.home().resolve() == out or out == real or real in out.parents:
        raise SystemExit("refusing to run inside the real ~/.tingly-box")
    if (out / "cfg").exists():
        raise SystemExit(f"{out} already holds a tb config from an earlier run; use a fresh --out")
    out.mkdir(parents=True, exist_ok=True)
    logger.add(out / "soak.log")

    mock = subprocess.Popen([sys.executable, str(HERE / "mock_upstream.py"), "--port", str(args.mock_port),
                             "--reply-kb", str(args.reply_kb), "--tool-kb", str(args.tool_kb)],
                            stdout=open(out / "mock.log", "w"), stderr=subprocess.STDOUT)
    tb = TB(args)
    stop = threading.Event()
    counts = {k: 0 for k in mix}
    errors = {k: 0 for k in mix}
    lock = threading.Lock()
    try:
        time.sleep(0.5)
        tb.start()
        tb.configure()

        kinds, weights = list(mix), list(mix.values())

        def worker():
            while not stop.is_set():
                k = random.choices(kinds, weights)[0]
                try:
                    KINDS[k](tb, args.body_kb)
                    with lock:
                        counts[k] += 1
                except Exception as e:  # noqa: BLE001
                    with lock:
                        errors[k] += 1
                        if errors[k] <= 3 or errors[k] % 100 == 0:
                            logger.error("{} failed ({}x): {}", k, errors[k], e)
                    time.sleep(0.2)

        threads = [threading.Thread(target=worker, daemon=True) for _ in range(args.workers)]
        for t in threads:
            t.start()

        f = open(out / "samples.csv", "w", newline="")
        w = csv.writer(f)
        w.writerow(["t_s", "requests", "errors", "heap_alloc_mb", "heap_inuse_mb", "heap_sys_mb", "heap_objects",
                    "goroutines", "rss_mb", "children", "children_rss_mb"])
        t0 = time.time()
        rows = []
        profiled = set()
        with tqdm(total=args.duration, unit="s", desc="soak") as bar:
            while True:
                el = time.time() - t0
                m = tb.memstats()
                kids = descendants(tb.proc.pid)
                with lock:
                    nreq, nerr = sum(counts.values()), sum(errors.values())
                row = [round(el, 1), nreq, nerr, m["heap_alloc_bytes"] / 2**20, m["heap_inuse_bytes"] / 2**20,
                       m["heap_sys_bytes"] / 2**20, m["heap_objects"], m["num_goroutine"],
                       proc_rss_kb(tb.proc.pid) / 1024, len(kids), sum(proc_rss_kb(k) for k in kids) / 1024]
                w.writerow([f"{v:.2f}" if isinstance(v, float) else v for v in row])
                f.flush()
                rows.append(row)
                for tag, at in (("warm", args.warmup), ("mid", (args.warmup + args.duration) / 2)):
                    if el >= at and tag not in profiled:
                        profiled.add(tag)
                        tb.heap_profile(out / f"heap-{tag}.pb.gz")
                        tb.goroutine_dump(out / f"goroutine-{tag}.txt")
                bar.set_postfix(req=nreq, err=nerr, heap=f"{row[3]:.0f}M", rss=f"{row[8]:.0f}M", gor=row[7], kids=len(kids))
                bar.n = min(args.duration, int(el))
                bar.refresh()
                if el >= args.duration:
                    break
                time.sleep(max(0, args.sample_every - (time.time() - t0 - el)))
        stop.set()
        for t in threads:
            t.join(200)
        time.sleep(2)
        tb.heap_profile(out / "heap-end.pb.gz")
        tb.goroutine_dump(out / "goroutine-end.txt")
        final = tb.memstats()
        try:
            mock_stats = requests.get(f"http://127.0.0.1:{args.mock_port}/stats", timeout=5).json()
        except requests.RequestException:
            mock_stats = {}

        post = [r for r in rows if r[0] >= args.warmup] or rows
        reqs = [r[1] for r in post]
        mins = [r[0] / 60 for r in post]
        summary = {
            "duration_s": args.duration, "workers": args.workers, "body_kb": args.body_kb, "mix": mix,
            "requests": counts, "errors": errors, "mock_upstream": mock_stats,
            "heap_mb_first_last": [round(post[0][3], 1), round(post[-1][3], 1)],
            "rss_mb_first_last": [round(post[0][8], 1), round(post[-1][8], 1)],
            "goroutines_first_last": [post[0][7], post[-1][7]],
            "children_first_last": [post[0][9], post[-1][9]],
            "heap_slope_mb_per_1k_req": round(lstsq_slope(reqs, [r[3] for r in post]) * 1000, 3),
            "heap_slope_mb_per_min": round(lstsq_slope(mins, [r[3] for r in post]), 3),
            "rss_slope_mb_per_min": round(lstsq_slope(mins, [r[8] for r in post]), 3),
            "goroutine_slope_per_min": round(lstsq_slope(mins, [r[7] for r in post]), 3),
            "idle_after_stop": {"heap_mb": round(final["heap_alloc_bytes"] / 2**20, 1),
                                "goroutines": final["num_goroutine"],
                                "rss_mb": round(proc_rss_kb(tb.proc.pid) / 1024, 1)},
        }
        (out / "summary.json").write_text(json.dumps(summary, indent=2))
        print(json.dumps(summary, indent=2))
    finally:
        stop.set()
        tb.stop()
        mock.terminate()


if __name__ == "__main__":
    main()
