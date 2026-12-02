"""Shared setup for the real-tb fuse/advisor e2e tests.

Not collected on its own (the file name does not start with ``test_``). Each
test module subclasses :class:`ModesE2E` and sets the plugin class attributes.

Topology (everything on 127.0.0.1, in a throwaway directory):

    test client ──► tb gateway ──► one mode plugin (in this process)
                        │                 │ .tb.chat(...)
                        │                 ▼
                        │            tb gateway (scenario `custom`)
                        │                 │
                        │                 ▼
                        │            rules: cand-a, cand-b, worker, advisor
                        │                 │
                        ▼                 ▼
                 rule: <preset>      `tingly-box vmodel --config` (mock/sequence)

The vmodel side is fully scripted, so no real model or credential is used and
no request leaves loopback. The gateway runs with its own `--config-dir` and a
throwaway `HOME`/XDG/TMPDIR; the user's ~/.tingly-box and ~/.claude are never
read or written.
"""

import importlib.util
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import unittest
import time

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from helpers import post_json, serve_in_background  # noqa: E402

TB_BIN = os.environ.get("TINGLY_TB_BIN")

VMODEL_YAML = """\
- id: cand-a
  kind: mock
  mock: {content: "A wins"}
- id: cand-b
  kind: mock
  mock: {content: "B wins", delay: 300ms}
- id: worker
  kind: sequence
  sequence:
    steps:
      - {status: 200, content: "worker draft"}
      - {status: 200, content: "worker final after advice"}
    on_exhaust: clamp
- id: advisor
  kind: mock
  mock:
    content: '{"assessment": "ok", "recommendation": "do X"}'
"""

DOWNSTREAM = ("cand-a", "cand-b", "worker", "advisor")


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def wait_for(predicate, timeout: float, what: str):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            value = predicate()
        except (OSError, ValueError):
            value = None
        if value:
            return value
        time.sleep(0.1)
    raise TimeoutError(f"timed out waiting for {what}")


class ModesE2E(unittest.TestCase):
    # Subclasses set these.
    PLUGIN_PATH = ""              # examples/fuse_mode.py or advisor_mode.py
    PLUGIN_NAME = ""              # provider name in tb
    PLUGIN_MODELS = ()            # plugin model names to route
    PLUGIN_ENV = {}               # env the example reads (model names, timeout)

    @classmethod
    def setUpClass(cls):
        cls._saved_env = dict(os.environ)
        cls.dir = tempfile.mkdtemp(prefix=f"tingly-{cls.PLUGIN_NAME}-e2e-")
        cls.home = os.path.join(cls.dir, "home")
        os.makedirs(os.path.join(cls.home, ".claude"), exist_ok=True)
        with open(os.path.join(cls.home, ".claude.json"), "w") as f:
            f.write('{"hasCompletedOnboarding":true}')
        os.makedirs(os.path.join(cls.dir, "tmp"), exist_ok=True)
        cls.env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
            "HOME": cls.home,
            "TMPDIR": os.path.join(cls.dir, "tmp"),
            "XDG_CONFIG_HOME": os.path.join(cls.home, ".config"),
            "XDG_CACHE_HOME": os.path.join(cls.home, ".cache"),
            "XDG_DATA_HOME": os.path.join(cls.home, ".local", "share"),
            "XDG_STATE_HOME": os.path.join(cls.home, ".local", "state"),
            "LANG": "C.UTF-8",
            "NO_PROXY": "*", "no_proxy": "*",
        }
        cls.tb = None
        cls.vmodel = None
        cls.plugin = None
        try:
            cls.start_vmodel()
            cls.start_gateway()
            cls.register_downstream()
            cls.start_plugin()
            cls.register_plugin()
        except BaseException:
            cls.tearDownClass()
            raise

    @classmethod
    def tearDownClass(cls):
        if cls.plugin is not None and getattr(cls.plugin, "_httpd", None) is not None:
            cls.plugin._httpd.shutdown()
        for proc in (cls.tb, cls.vmodel):
            if proc is not None and proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.kill()
        log = getattr(cls, "tb_log", None)
        if log is not None:
            log.close()
        shutil.rmtree(getattr(cls, "dir", ""), ignore_errors=True)
        if getattr(cls, "_saved_env", None) is not None:
            os.environ.clear()
            os.environ.update(cls._saved_env)

    # --- setup -------------------------------------------------------------

    @classmethod
    def start_vmodel(cls):
        path = os.path.join(cls.dir, "models.yaml")
        with open(path, "w") as f:
            f.write(VMODEL_YAML)
        port = free_port()
        cls.vmodel = subprocess.Popen(
            [TB_BIN, "vmodel", "--config", path, "--host", "127.0.0.1",
             "--port", str(port), "--json"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=cls.env, cwd=cls.dir,
        )
        line = cls.vmodel.stdout.readline().decode()
        if cls.vmodel.poll() is not None:
            raise RuntimeError(f"tingly-box vmodel exited: {line}")
        cls.vmodel_base = json.loads(line)["openai_base_url"]

    @classmethod
    def start_gateway(cls):
        port = free_port()
        cls.tb_port = port
        cls.tb_base = f"http://127.0.0.1:{port}"
        cls.confdir = os.path.join(cls.dir, "tb-config")
        cls.tb_log = open(os.path.join(cls.dir, "tb.log"), "wb")
        cls.tb = subprocess.Popen(
            [TB_BIN, "--config-dir", cls.confdir, "start", "--no-daemon",
             "--port", str(port), "--host", "127.0.0.1", "--browser=false"],
            stdout=cls.tb_log, stderr=subprocess.STDOUT, env=cls.env, cwd=cls.dir,
        )
        config = wait_for(cls._read_config, 60, "tb to listen and write its tokens")
        cls.admin = {"Authorization": f"Bearer {config['user_token']}"}
        cls.gateway = {"Authorization": f"Bearer {config['model_token']}"}

    @classmethod
    def _read_config(cls):
        if cls.tb.poll() is not None:
            raise RuntimeError(f"tb exited with {cls.tb.returncode}; see {cls.tb_log.name}")
        with open(os.path.join(cls.confdir, "config.json")) as f:
            config = json.load(f)
        if not (config.get("user_token") and config.get("model_token")):
            return None
        with socket.create_connection(("127.0.0.1", cls.tb_port), timeout=1):
            pass
        return config

    @classmethod
    def register_downstream(cls):
        provider = post_json(f"{cls.tb_base}/api/v2/providers", {
            "name": f"{cls.PLUGIN_NAME}-vmodel", "api_base": cls.vmodel_base,
            "api_style": "openai", "no_key_required": True, "token": "",
        }, cls.admin)
        cls.vmodel_uuid = provider["data"]["uuid"]
        post_json(f"{cls.tb_base}/api/v2/provider-models/{cls.vmodel_uuid}", {}, cls.admin)
        for model in DOWNSTREAM:
            post_json(f"{cls.tb_base}/api/v1/rule", {
                "scenario": "custom", "request_model": model, "response_model": model,
                "active": True,
                "services": [{"provider": cls.vmodel_uuid, "model": model, "weight": 1, "active": True}],
            }, cls.admin)

    @classmethod
    def start_plugin(cls):
        os.environ.update({
            "TINGLY_BASE_URL": cls.tb_base,
            # The plugin calls back through the gateway plane, so it needs the
            # gateway (model) token, not the admin one.
            "TINGLY_TOKEN": cls.gateway["Authorization"].split(" ", 1)[1],
            **cls.PLUGIN_ENV,
        })
        spec = importlib.util.spec_from_file_location(f"modes_e2e_{cls.PLUGIN_NAME}", cls.PLUGIN_PATH)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        cls.plugin = module.srv
        cls.plugin_base = serve_in_background(cls.plugin)

    @classmethod
    def register_plugin(cls):
        provider = post_json(f"{cls.tb_base}/api/v2/providers", {
            "name": cls.PLUGIN_NAME, "api_base": cls.plugin_base + "/v1",
            "api_style": "openai", "no_key_required": True, "token": "",
        }, cls.admin)
        cls.plugin_uuid = provider["data"]["uuid"]
        discovered = post_json(f"{cls.tb_base}/api/v2/provider-models/{cls.plugin_uuid}", {}, cls.admin)
        for model in cls.PLUGIN_MODELS:
            assert model in json.dumps(discovered), f"{model} not discovered: {discovered}"
            post_json(f"{cls.tb_base}/api/v1/rule", {
                "scenario": "openai", "request_model": model, "response_model": model,
                "active": True,
                "services": [{"provider": cls.plugin_uuid, "model": model, "weight": 1, "active": True}],
            }, cls.admin)

    # --- test helpers ------------------------------------------------------

    def chat(self, model: str, text: str = "do the task") -> dict:
        return post_json(
            f"{self.tb_base}/tingly/openai/v1/chat/completions",
            {"model": model, "messages": [{"role": "user", "content": text}]},
            self.gateway,
        )

    def content(self, body: dict) -> str:
        return body["choices"][0]["message"]["content"]


def plugin_path(name: str) -> str:
    return os.path.join(os.path.dirname(__file__), "..", "examples", name)
