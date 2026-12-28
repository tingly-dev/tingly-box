#!/usr/bin/env python3
"""Logging proxy for capturing Claude Code auto-mode traffic (safeguards / safeguard_results).

It forwards every request to --upstream (default https://api.anthropic.com), relays the reply
unchanged (streaming kept), and writes a redacted JSONL log. See README.md in this directory.

Redaction happens BEFORE anything reaches disk:
  * headers: authorization, proxy-authorization, x-api-key, cookie, set-cookie and any header
    whose name contains token/secret/key/session-ingress are replaced with "<redacted>"
  * any string anywhere in a body or event that looks like a credential (sk-ant-..., Bearer ...,
    JWT-like eyJ...) is replaced with "<redacted>"
The request is forwarded with its real credentials; they are never logged.

Stdlib only. Use --dry-run to check the setup without contacting the upstream.
"""
import argparse, http.client, http.server, json, os, re, ssl, sys, threading, time, urllib.parse

HEADER_SECRET = re.compile(r"(authorization|x-api-key|cookie|token|secret|key|session-ingress)", re.I)
VALUE_SECRET = re.compile(r"(sk-ant-[A-Za-z0-9_\-]{8,}|Bearer\s+[A-Za-z0-9._\-]{8,}|eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}(\.[A-Za-z0-9_\-]*)?)")
HOP = {"connection", "keep-alive", "proxy-connection", "transfer-encoding", "te", "trailer", "upgrade", "content-length", "host", "accept-encoding"}


def scrub_value(v):
    if isinstance(v, str):
        return VALUE_SECRET.sub("<redacted>", v)
    if isinstance(v, list):
        return [scrub_value(x) for x in v]
    if isinstance(v, dict):
        return {k: scrub_value(x) for k, x in v.items()}
    return v


def scrub_headers(h):
    return {k: ("<redacted>" if HEADER_SECRET.search(k) else VALUE_SECRET.sub("<redacted>", v)) for k, v in h.items()}


def parse_json(b):
    try:
        return json.loads(b)
    except Exception:
        return None


def parse_sse(b):
    evs = []
    for frame in b.replace("\r\n", "\n").split("\n\n"):
        name, data = None, ""
        for line in frame.split("\n"):
            if line.startswith("event:"):
                name = line[6:].strip()
            elif line.startswith("data:"):
                data += line[5:].lstrip(" ")
        if data:
            j = parse_json(data)
            evs.append({"event": name, "data": j if j is not None else data})
    return evs


def find_key(o, key, path=""):
    out = []
    if isinstance(o, dict):
        for k, v in o.items():
            if k == key:
                out.append((path + "/" + k, v))
            out += find_key(v, key, path + "/" + k)
    elif isinstance(o, list):
        for i, v in enumerate(o):
            out += find_key(v, key, f"{path}[{i}]")
    return out


class Recorder:
    def __init__(self, outdir):
        os.makedirs(outdir, mode=0o700, exist_ok=True)
        self.lock = threading.Lock()
        self.cap = os.path.join(outdir, "captures.jsonl")
        self.hits = os.path.join(outdir, "safeguards-findings.jsonl")
        self.n = 0

    def _append(self, path, rec):
        fd = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o600)
        with os.fdopen(fd, "a") as f:
            f.write(json.dumps(rec, ensure_ascii=False) + "\n")

    def write(self, rec, findings):
        with self.lock:
            self.n += 1
            rec["seq"] = self.n
            self._append(self.cap, rec)
            if findings:
                self._append(self.hits, {"seq": self.n, "path": rec["path"], "findings": findings})


def make_handler(args, rec):
    up = urllib.parse.urlparse(args.upstream)

    class H(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *a):
            pass

        def _handle(self):
            t0 = time.time()
            body = self.rfile.read(int(self.headers.get("content-length") or 0))
            req_headers = {k.lower(): v for k, v in self.headers.items()}
            is_msg = self.path.split("?")[0].startswith("/v1/messages") and "count_tokens" not in self.path
            req_json = parse_json(body) if body else None
            record = {"ts": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "method": self.command, "path": self.path,
                      "req_headers": scrub_headers(req_headers)}
            findings = []
            if isinstance(req_json, dict):
                sg = req_json.get("safeguards")
                if sg is not None:
                    findings.append({"where": "request.safeguards", "value": scrub_value(sg)})
                record["req_summary"] = {"model": req_json.get("model"), "stream": req_json.get("stream"),
                                         "max_tokens": req_json.get("max_tokens"),
                                         "tools": [t.get("name") for t in req_json.get("tools", []) if isinstance(t, dict)],
                                         "n_messages": len(req_json.get("messages", []))}
                if is_msg:
                    record["req_body"] = scrub_value(req_json)
            if "anthropic-beta" in req_headers:
                findings.append({"where": "request.anthropic-beta", "value": req_headers["anthropic-beta"]})

            if args.dry_run:
                out = json.dumps({"type": "error", "error": {"type": "api_error", "message": "capture_proxy --dry-run: not forwarded"}}).encode()
                self.send_response(502); self.send_header("content-type", "application/json")
                self.send_header("content-length", str(len(out))); self.end_headers(); self.wfile.write(out)
                record.update(status=502, dry_run=True)
                rec.write(record, findings)
                return

            fwd = {k: v for k, v in req_headers.items() if k not in HOP}
            fwd["host"] = up.netloc
            fwd["content-length"] = str(len(body))
            fwd["accept-encoding"] = "identity"
            if up.scheme == "https":
                conn = http.client.HTTPSConnection(up.hostname, up.port or 443, timeout=600, context=ssl.create_default_context())
            else:
                conn = http.client.HTTPConnection(up.hostname, up.port or 80, timeout=600)
            try:
                conn.request(self.command, self.path, body=body or None, headers=fwd)
                resp = conn.getresponse()
            except Exception as e:
                out = json.dumps({"type": "error", "error": {"type": "api_error", "message": f"proxy upstream error: {type(e).__name__}"}}).encode()
                self.send_response(502); self.send_header("content-length", str(len(out))); self.end_headers(); self.wfile.write(out)
                record.update(status=502, error=type(e).__name__)
                rec.write(record, findings)
                return
            self.send_response(resp.status)
            resp_headers = {k.lower(): v for k, v in resp.getheaders()}
            for k, v in resp_headers.items():
                if k not in HOP:
                    self.send_header(k, v)
            self.send_header("transfer-encoding", "chunked")
            self.end_headers()
            chunks = []
            try:
                while True:
                    c = resp.read1(8192) if hasattr(resp, "read1") else resp.read(8192)
                    if not c:
                        break
                    chunks.append(c)
                    self.wfile.write(f"{len(c):x}\r\n".encode() + c + b"\r\n")
                    self.wfile.flush()
                self.wfile.write(b"0\r\n\r\n")
            except (BrokenPipeError, ConnectionResetError):
                record["client_aborted"] = True
            finally:
                conn.close()
            raw = b"".join(chunks).decode("utf-8", "replace")
            record.update(status=resp.status, resp_headers=scrub_headers(resp_headers), duration_s=round(time.time() - t0, 2))
            ctype = resp_headers.get("content-type", "")
            if is_msg or "json" in ctype or "event-stream" in ctype:
                if "event-stream" in ctype:
                    evs = parse_sse(raw)
                    record["resp_events"] = scrub_value(evs)
                    parsed = evs
                else:
                    parsed = parse_json(raw)
                    record["resp_body"] = scrub_value(parsed) if parsed is not None else scrub_value(raw[:2000])
                for p, v in find_key(parsed, "safeguard_results"):
                    findings.append({"where": "response" + p, "value": scrub_value(v)})
            rec.write(record, findings)

        do_POST = do_GET = do_PUT = do_DELETE = do_PATCH = _handle

    return H


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--port", type=int, default=18089)
    ap.add_argument("--upstream", default="https://api.anthropic.com")
    ap.add_argument("--out", default="capture-out", help="output dir (created 0700; files 0600)")
    ap.add_argument("--dry-run", action="store_true", help="do not contact the upstream; answer 502 (checks logging only)")
    args = ap.parse_args()
    rec = Recorder(args.out)
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", args.port), make_handler(args, rec))
    print(f"capture_proxy: 127.0.0.1:{args.port} -> {'(dry-run)' if args.dry_run else args.upstream}; logs in {os.path.abspath(args.out)}", file=sys.stderr)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
