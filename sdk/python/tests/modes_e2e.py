"""Shared setup for the real-tb fuse/advisor e2e tests.

Not collected on its own (the file name does not start with ``test_``). Each
test module subclasses :class:`ModesE2E` and sets the plugin class attributes.

Topology (everything on 127.0.0.1, in a throwaway directory):

    test client ──► tb gateway ──► one mode plugin (in this process)
                        │                 │ .tb.chat(...)
                        │                 ▼
                        │            tb gateway (scenario `custom`)
                        │                 │
                        ▼                 ▼
                 rule: <preset>      rules: rand-message, rand-tool,
                                     rand-thinking, judge, worker, advisor
                                          │
                                          ▼
                         examples/test_vmodel.py (a config-driven
                         Python provider; message / ls tool call / thinking+ls)

The downstream is a Python provider, not `tingly-box vmodel`, so this test
needs only the tb binary (``TINGLY_TB_BIN``). No real model or credential is
used, no request leaves loopback, and the gateway runs with its own
`--config-dir` and a throwaway `HOME`/XDG/TMPDIR; the user's ~/.tingly-box and
~/.claude are never read or written.
"""

import importlib.util
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from helpers import post_json, serve_in_background  # noqa: E402

TB_BIN = os.environ.get("TINGLY_TB_BIN")

# The config the Python test vmodel is started with. Each model pins one
# response shape (or a two-step program); the delays make fuse `first`
# deterministic. reasoning is the `reasoning_content` spelling.
TEST_VMODEL_CONFIG = {
    "responses": {
        "message": {"content": "Random assistant message."},
        "tool_call": {"tool": {"name": "ls", "arguments": {"command": "ls"}}},
        "thinking_tool_call": {
            "thinking": "list the directory first",
            "tool": {"name": "ls", "arguments": {"command": "ls"}},
        },
    },
    "models": {
        "rand-message": ["message"],
        "rand-tool": [{"type": "tool_call", "delay_ms": 300}],
        "rand-thinking": [{"type": "thinking_tool_call", "delay_ms": 600}],
        "judge": [{"type": "message", "content": '{"choice": 0}'}],
        "worker": [
            {"type": "message", "content": "worker draft"},
            {"type": "message", "content": "worker final after advice"},
        ],
        "advisor": [{
            "type": "message",
            "content": '{"assessment": "ok", "recommendation": "do X"}',
        }],
    },
}

DOWNSTREAM = tuple(TEST_VMODEL_CONFIG["models"])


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
        cls.test_vmodel = None
        cls.plugin = None
        try:
            cls.start_test_vmodel()
            cls.start_gateway()
            cls.register_downstream()
            cls.start_plugin()
            cls.register_plugin()
        except BaseException:
            cls.tearDownClass()
            raise

    @classmethod
    def tearDownClass(cls):
        for srv in (cls.plugin, cls.test_vmodel):
            if srv is not None and getattr(srv, "_httpd", None) is not None:
                srv._httpd.shutdown()
        if cls.tb is not None and cls.tb.poll() is None:
            cls.tb.terminate()
            try:
                cls.tb.wait(timeout=10)
            except subprocess.TimeoutExpired:
                cls.tb.kill()
        log = getattr(cls, "tb_log", None)
        if log is not None:
            log.close()
        shutil.rmtree(getattr(cls, "dir", ""), ignore_errors=True)
        if getattr(cls, "_saved_env", None) is not None:
            os.environ.clear()
            os.environ.update(cls._saved_env)

    # --- setup -------------------------------------------------------------

    @classmethod
    def start_test_vmodel(cls):
        """Start the config-driven Python provider from examples/test_vmodel.py."""
        path = os.path.join(cls.dir, "test_vmodel.json")
        with open(path, "w") as f:
            json.dump(TEST_VMODEL_CONFIG, f)
        spec = importlib.util.spec_from_file_location("modes_e2e_test_vmodel", plugin_path("test_vmodel.py"))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        cls.test_vmodel = module.build_server(module.load_config(path))
        cls.test_vmodel_base = serve_in_background(cls.test_vmodel)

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
            "name": f"{cls.PLUGIN_NAME}-test-vmodel", "api_base": cls.test_vmodel_base + "/v1",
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
        return body["choices"][0]["message"].get("content") or ""


def plugin_path(name: str) -> str:
    return os.path.join(os.path.dirname(__file__), "..", "examples", name)
