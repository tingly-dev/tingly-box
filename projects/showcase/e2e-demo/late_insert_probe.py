"""Insert a message while the real Claude Code coordinator generates its final
answer, against a scripted local model.

Claude Code reads the message only after that turn's result and answers it in
a turn it starts by itself. That turn must have the Projects tools: the model
calls list_threads and the probe fails on "No coordinator turn is active.".

Usage: python3 late_insert_probe.py CLAUDE_CLI TINGLY_PROJECT
Runs with a temporary data directory and HOME; no upstream API key needed.
"""
import json, os, shutil, socket, subprocess, sys, tempfile, time, urllib.request
from pathlib import Path

def port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0)); return s.getsockname()[1]

def request(url, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=10) as r:
        return json.load(r)

PICK = '''def pick(req):
    import time as _t
    tools = [t.get("name", "") for t in req.get("tools") or []]
    msgs = req["messages"]
    last = msgs[-1]
    every = " | ".join(text_of(m.get("content", "")) for m in msgs if m["role"] == "user")
    LOG.write("REQ last=" + json.dumps(text_of(last.get("content", "")) if not tool_results(last) else "<tool results>")[:300] + "\\n"); LOG.flush()
    if tool_results(last):
        res = tool_results(last)
        body = " ".join(text_of(r.get("content", "")) if not isinstance(r.get("content"), str) else r["content"] for r in res)
        LOG.write("TOOLRESULT error=%s %s\\n" % (any(r.get("is_error") for r in res), body[:200])); LOG.flush()
        if any(r.get("is_error") for r in res):
            return "coordinator", [("text", "TOOLS REFUSED: " + body[:120])]
        return "coordinator", [("text", "Late answer, with tools.")]
    t = text_of(last["content"])
    if "late question" in t:
        name = next((n for n in tools if n.endswith("__list_threads")), None)
        return "coordinator", [("tool", name, {})]
    if "slow probe" in t:
        _t.sleep(4)
        return "coordinator", [("text", "First answer.")]
    return "coordinator", [("text", "ok")]

'''

def main():
    claude, app = map(os.path.abspath, sys.argv[1:3])
    mock_src = Path(__file__).parent / "mock_anthropic.py"
    temp = Path(tempfile.mkdtemp(prefix="late-insert-", dir=os.environ.get("TMPDIR")))
    src = Path(mock_src).read_text()
    a, b = src.index("def pick(req):"), src.index("class H(")
    (temp / "mock.py").write_text(src[:a] + PICK + src[b:])
    mp, sp = port(), port()
    log = temp / "mock.log"
    home = temp / "home"; home.mkdir()
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "TMPDIR": str(temp), "CLAUDE_CLI_PATH": claude, "CLAUDE_CONFIG_DIR": str(temp / "claude-config"),
           "DISABLE_TELEMETRY": "1", "DISABLE_ERROR_REPORTING": "1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1", "NO_PROXY": "127.0.0.1,localhost", "no_proxy": "127.0.0.1,localhost"}
    slog = (temp / "server.log").open("w+")
    model = subprocess.Popen([sys.executable, str(temp / "mock.py"), str(mp), str(log)])
    server = subprocess.Popen([app, "--port", str(sp), "--data-dir", str(temp / "data")], env=env, stdout=slog, stderr=subprocess.STDOUT)
    base = f"http://127.0.0.1:{sp}/api/v1"
    try:
        for _ in range(100):
            try: request(base + "/health"); break
            except Exception: time.sleep(.1)
        request(base + "/settings", "PUT", {"api_style": "anthropic", "base_url": f"http://127.0.0.1:{mp}", "api_key": "test-key", "default_model": "claude-sonnet-4-6"})
        th = request(base + "/projects", "POST", {"name": "Probe"})["main_thread_id"]
        def events(): return request(base + f"/projects/threads/{th}/events?limit=200")["events"]
        def wait(pred, secs=60):
            for _ in range(secs * 10):
                ev = events()
                if pred(ev): return ev
                time.sleep(.1)
            raise RuntimeError("timeout: " + json.dumps([(e["kind"], e.get("content", "")[:80]) for e in ev]))
        request(base + f"/projects/threads/{th}/messages", "POST", {"content": "warm up"})
        wait(lambda ev: any(e["kind"] == "assistant" and e.get("content") == "ok" for e in ev))
        time.sleep(1)
        request(base + f"/projects/threads/{th}/messages", "POST", {"content": "slow probe"})
        # The model is generating its final answer (4 s): insert now.
        time.sleep(2.5)
        r = request(base + f"/projects/threads/{th}/messages", "POST", {"content": "late question", "mode": "insert"})
        print("insert response kind/payload:", r.get("kind"), r.get("payload"))
        ev = wait(lambda ev: any(e["kind"] == "assistant" and ("Late answer" in e.get("content", "") or "TOOLS REFUSED" in e.get("content", "")) for e in ev))
        time.sleep(1)
        ev = events()
        for e in ev:
            print("EVENT", e["kind"], json.dumps(e.get("content", ""))[:160])
        if not any(e["kind"] == "assistant" and "Late answer, with tools." in e.get("content", "") for e in ev):
            print("MOCK LOG:\n" + log.read_text())
            sys.exit("FAIL: the late message was answered without the coordinator's tools")
        print("real Claude Code: a late inserted message is answered with the Projects tools")
    finally:
        server.terminate(); model.terminate()
        server.wait(timeout=10); model.wait(timeout=10)
        shutil.rmtree(temp, ignore_errors=True)


if __name__ == "__main__":
    main()
