"""Real-tb e2e for the fuse provider (examples/fuse_mode.py).

One provider, only fuse presets, against a real tb and the config-driven
Python test provider (examples/test_vmodel.py: a plain message, an `ls` tool
call, and a thinking `ls` tool call). See ``modes_e2e.py`` for the topology
and the isolation guarantees. Skipped unless ``TINGLY_TB_BIN`` is set.
"""

import unittest

from modes_e2e import ModesE2E, TB_BIN, plugin_path


@unittest.skipUnless(TB_BIN, "set TINGLY_TB_BIN to a tb binary to run the end-to-end test")
class EndToEndFuse(ModesE2E):
    PLUGIN_PATH = plugin_path("fuse_mode.py")
    PLUGIN_NAME = "modes-e2e-fuse"
    PLUGIN_MODELS = ("fuse", "fuse-vote", "fuse-judge")
    # Roster order matters for vote/judge ties; the vmodel delays decide
    # `first` (message 0ms < tool 300ms < thinking 600ms).
    PLUGIN_ENV = {
        "TINGLY_FUSE_MODELS": "rand-thinking,rand-tool,rand-message",
        "TINGLY_FUSE_JUDGE": "judge",
        "TINGLY_FUSE_TIMEOUT": "20",
    }

    def message(self, body):
        return body["choices"][0]["message"]

    def assert_thinking_tool_call(self, body):
        message = self.message(body)
        self.assertTrue(message.get("tool_calls"), f"no tool call: {message}")
        call = message["tool_calls"][0]
        self.assertEqual(call["id"], "call_test_ls")
        self.assertEqual(call["function"]["name"], "ls")
        self.assertEqual(call["function"]["arguments"], '{"command":"ls"}')
        self.assertEqual(message.get("reasoning_content"), "list the directory first")

    def test_fuse_first_returns_the_fast_message(self):
        self.assertEqual(self.content(self.chat("fuse")), "Random assistant message.")

    def test_fuse_vote_keeps_the_whole_thinking_tool_call(self):
        # rand-thinking and rand-tool agree on the ls call (2 votes vs 1);
        # roster order makes rand-thinking win, reasoning intact.
        self.assert_thinking_tool_call(self.chat("fuse-vote"))

    def test_fuse_judge_selects_the_thinking_candidate(self):
        # The judge (a mock returning {"choice": 0}) picks the first roster
        # candidate, rand-thinking; its tool call and reasoning survive.
        self.assert_thinking_tool_call(self.chat("fuse-judge"))


if __name__ == "__main__":
    unittest.main()
