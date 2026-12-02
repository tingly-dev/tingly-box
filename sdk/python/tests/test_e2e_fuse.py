"""Real-tb e2e for the fuse provider (examples/fuse_mode.py).

One provider, only fuse presets, against a real tb and a scripted
`tingly-box vmodel` downstream. See ``modes_e2e.py`` for the topology and the
isolation guarantees. Skipped unless ``TINGLY_TB_BIN`` is set.
"""

import unittest

from modes_e2e import ModesE2E, TB_BIN, plugin_path


@unittest.skipUnless(TB_BIN, "set TINGLY_TB_BIN to a tb binary to run the end-to-end test")
class EndToEndFuse(ModesE2E):
    PLUGIN_PATH = plugin_path("fuse_mode.py")
    PLUGIN_NAME = "modes-e2e-fuse"
    PLUGIN_MODELS = ("fuse", "fuse-vote")
    PLUGIN_ENV = {"TINGLY_FUSE_MODELS": "cand-a,cand-b", "TINGLY_FUSE_TIMEOUT": "20"}

    def test_fuse_first_returns_the_fast_candidate(self):
        # cand-b has a 300ms delay, so first-completion is cand-a.
        self.assertEqual(self.content(self.chat("fuse")), "A wins")

    def test_fuse_vote_tie_falls_back_to_model_order(self):
        # a and b split the vote 1-1; the first model in the roster wins.
        self.assertEqual(self.content(self.chat("fuse-vote")), "A wins")


if __name__ == "__main__":
    unittest.main()
