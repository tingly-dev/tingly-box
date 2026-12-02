"""Real-tb e2e for the advisor provider (examples/advisor_mode.py).

One advisor provider per worker shape, against a real tb and the config-driven
Python test provider. Each trigger (before_final / on_tools / always) is
tested with the worker it should fire on and the one it should skip; the direct
presets make an escalation visible as the advisor's recommendation in the
reply. See ``modes_e2e.py`` for the topology and the isolation guarantees.
Skipped unless ``TINGLY_TB_BIN`` is set.
"""

import importlib.util
import os
import unittest

from helpers import post_json, serve_in_background
from modes_e2e import ModesE2E, TB_BIN, plugin_path

ADVISOR = plugin_path("advisor_mode.py")
WORKERS = ("rand-message", "rand-tool", "rand-thinking", "worker")

# (request model the test calls, worker model, advisor preset)
RULES = (
    ("adv-msg-final", "rand-message", "advisor-direct"),
    ("adv-tool-final", "rand-tool", "advisor-direct"),
    ("adv-think-final", "rand-thinking", "advisor-direct"),
    ("adv-tool-ontools", "rand-tool", "advisor-tools-direct"),
    ("adv-msg-ontools", "rand-message", "advisor-tools-direct"),
    ("adv-msg-always", "rand-message", "advisor-always-direct"),
    ("adv-think-always", "rand-thinking", "advisor-always-direct"),
    ("adv-refine", "worker", "advisor"),
)


@unittest.skipUnless(TB_BIN, "set TINGLY_TB_BIN to a tb binary to run the end-to-end test")
class EndToEndAdvisor(ModesE2E):
    PLUGIN_PATH = ADVISOR
    PLUGIN_NAME = "modes-e2e-advisor"

    @classmethod
    def start_plugin(cls):
        # One in-process advisor provider per worker shape; the worker is
        # fixed per process via env, exactly as a user would configure it.
        cls.plugins = {}
        for worker in WORKERS:
            os.environ.update({
                "TINGLY_BASE_URL": cls.tb_base,
                "TINGLY_TOKEN": cls.gateway["Authorization"].split(" ", 1)[1],
                "TINGLY_ADVISOR_WORKER": worker,
                "TINGLY_ADVISOR_MODEL": "advisor",
                "TINGLY_ADVISOR_TIMEOUT": "20",
            })
            spec = importlib.util.spec_from_file_location(f"modes_e2e_advisor_{worker}", cls.PLUGIN_PATH)
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            cls.plugins[worker] = (module.srv, serve_in_background(module.srv))

    @classmethod
    def register_plugin(cls):
        providers = {}
        for worker in WORKERS:
            _, base = cls.plugins[worker]
            created = post_json(f"{cls.tb_base}/api/v2/providers", {
                "name": f"{cls.PLUGIN_NAME}-{worker}", "api_base": base + "/v1",
                "api_style": "openai", "no_key_required": True, "token": "",
            }, cls.admin)
            uuid = created["data"]["uuid"]
            post_json(f"{cls.tb_base}/api/v2/provider-models/{uuid}", {}, cls.admin)
            providers[worker] = uuid
        for request_model, worker, service_model in RULES:
            post_json(f"{cls.tb_base}/api/v1/rule", {
                "scenario": "openai", "request_model": request_model, "response_model": request_model,
                "active": True,
                "services": [{"provider": providers[worker], "model": service_model,
                              "weight": 1, "active": True}],
            }, cls.admin)

    @classmethod
    def tearDownClass(cls):
        for srv, _ in getattr(cls, "plugins", {}).values():
            if getattr(srv, "_httpd", None) is not None:
                srv._httpd.shutdown()
        cls.plugin = None
        super().tearDownClass()

    # --- tests -------------------------------------------------------------

    def message(self, body):
        return body["choices"][0]["message"]

    def test_before_final_escalates_a_message_worker(self):
        self.assertIn("do X", self.content(self.chat("adv-msg-final")))

    def test_before_final_skips_a_tool_worker(self):
        message = self.message(self.chat("adv-tool-final"))
        self.assertEqual(message["tool_calls"][0]["function"]["name"], "ls")
        self.assertNotIn("do X", message.get("content") or "")

    def test_before_final_skips_a_thinking_tool_worker(self):
        message = self.message(self.chat("adv-think-final"))
        self.assertEqual(message["tool_calls"][0]["function"]["name"], "ls")
        self.assertEqual(message.get("reasoning_content"), "list the directory first")

    def test_on_tools_escalates_a_tool_worker(self):
        self.assertIn("do X", self.content(self.chat("adv-tool-ontools")))

    def test_on_tools_skips_a_message_worker(self):
        self.assertEqual(self.content(self.chat("adv-msg-ontools")), "Random assistant message.")

    def test_always_escalates_a_message_worker(self):
        self.assertIn("do X", self.content(self.chat("adv-msg-always")))

    def test_always_escalates_a_thinking_worker(self):
        self.assertIn("do X", self.content(self.chat("adv-think-always")))

    def test_refine_returns_the_workers_final_action(self):
        # Worker sequence: draft, then "worker final after advice"; seeing the
        # second proves an escalation happened and refined through the worker.
        self.assertEqual(self.content(self.chat("adv-refine")), "worker final after advice")


if __name__ == "__main__":
    unittest.main()
