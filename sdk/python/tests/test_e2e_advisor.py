"""Real-tb e2e for the advisor provider (examples/advisor_mode.py).

One provider, only advisor presets, against a real tb and a scripted
`tingly-box vmodel` downstream. See ``modes_e2e.py`` for the topology and the
isolation guarantees. Skipped unless ``TINGLY_TB_BIN`` is set.
"""

import unittest

from modes_e2e import ModesE2E, TB_BIN, plugin_path


@unittest.skipUnless(TB_BIN, "set TINGLY_TB_BIN to a tb binary to run the end-to-end test")
class EndToEndAdvisor(ModesE2E):
    PLUGIN_PATH = plugin_path("advisor_mode.py")
    PLUGIN_NAME = "modes-e2e-advisor"
    PLUGIN_MODELS = ("advisor", "advisor-strict")
    PLUGIN_ENV = {
        "TINGLY_ADVISOR_WORKER": "worker",
        "TINGLY_ADVISOR_MODEL": "advisor",
        "TINGLY_ADVISOR_TIMEOUT": "20",
    }

    def test_advisor_refines_the_worker_before_final(self):
        # worker sequence: call 1 "worker draft", call 2 "worker final after
        # advice"; seeing the second proves the advisor path ran and refined.
        self.assertEqual(self.content(self.chat("advisor")), "worker final after advice")


if __name__ == "__main__":
    unittest.main()
