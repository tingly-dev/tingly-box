"""Regression test for the root Taskfile's build orchestration.

Runs `task build` / `task web:build:dev` in a sandbox with fake pnpm/go on
PATH (no installs, no real compilation) and asserts the frontend commands,
asset embedding and CLI output name stay wired up, and that unchanged steps
are skipped on a rerun. Note: go-task's built-in shell cannot run pnpm's
shebang-less fallback launcher (it passes a bare argv[0], so the launcher
cannot resolve its own file) — that happens when the global pnpm install was
set up with its install.js script blocked (e.g. newer npm's allowScripts). A
healthy pnpm is a native binary and bare `pnpm` works.
"""

import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]

# The fake binary `go build -o` writes: `<bin> swagger` writes openapi.json.
FAKE_BINARY = '#!/bin/sh\nprintf "bin %s\\n" "$*" >> "$BUILD_TEST_LOG"\necho "{}" > openapi.json\n'


@unittest.skipUnless(shutil.which("task"), "Go Task is required")
class TaskBuildTest(unittest.TestCase):
    def setUp(self):
        self._dir = tempfile.TemporaryDirectory(prefix="tingly-task-build-")
        self.root = root = Path(self._dir.name)
        taskfiles = subprocess.check_output(
            ["git", "ls-files", "*Taskfile*.yml"], cwd=ROOT, text=True
        ).splitlines()
        for name in taskfiles:
            target = root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, target)
        (root / "frontend/src").mkdir(parents=True)
        (root / "frontend/src/main.tsx").write_text("v1")
        (root / "frontend/package.json").write_text("{}")
        (root / "internal/web/dist").mkdir(parents=True)
        (root / "internal/web/dist/PLACEHOLDER.md").write_text("placeholder")
        (root / "tools").mkdir()
        (root / "launchers").mkdir()
        self.log = root / "commands.log"

        # A normal shebang'd launcher: bare `pnpm` resolves to it fine.
        launcher = root / "launchers" / "pnpm"
        launcher.write_text(
            '#!/bin/sh\n'
            'printf "pnpm %s\\n" "$*" >> "$BUILD_TEST_LOG"\n'
            'case "$1" in\n'
            '  install) mkdir -p node_modules; touch node_modules/.modules.yaml ;;\n'
            '  gen:api) mkdir -p src/client; cat ../openapi.json > src/client/schema.d.ts ;;\n'
            # Like the real scripts: only the production build precompresses.
            '  build) rm -rf dist; mkdir -p dist/assets; printf ui > dist/index.html;'
            ' printf br > dist/assets/app.js.br ;;\n'
            '  build:dev) rm -rf dist; mkdir -p dist/assets; printf dev > dist/index.html ;;\n'
            'esac\n'
        )
        launcher.chmod(0o755)
        (root / "tools" / "pnpm").symlink_to("../launchers/pnpm")
        go = root / "tools" / "go"
        go.write_text(
            '#!/bin/sh\n'
            'printf "go %s\\n" "$*" >> "$BUILD_TEST_LOG"\n'
            'case "$1" in\n'
            '  run) echo "{}" > openapi.json ;;\n'
            '  build)\n'
            '    while [ "$#" -gt 0 ]; do\n'
            '      if [ "$1" = -o ]; then shift; printf \'%s\' "$FAKE_BINARY" > "$1"; chmod +x "$1"; break; fi\n'
            '      shift\n'
            '    done ;;\n'
            'esac\n'
        )
        go.chmod(0o755)
        self.env = dict(os.environ, PATH=f"{root / 'tools'}:{os.environ['PATH']}",
                        BUILD_TEST_LOG=str(self.log), CI="false", FAKE_BINARY=FAKE_BINARY)

    def tearDown(self):
        self._dir.cleanup()

    def run_task(self, *args):
        self.log.write_text("")
        result = subprocess.run(
            ["task", *args], cwd=self.root, env=self.env, text=True,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
        )
        self.assertEqual(result.returncode, 0, result.stdout)
        return self.log.read_text()

    def assert_built(self, commands, binary_name="tingly-box"):
        self.assertIn(f"-o ./build/{binary_name}", commands)
        self.assertTrue((self.root / "build" / binary_name).is_file())
        self.assertFalse((self.root / "build/tingly-box-gui").exists())
        self.assertEqual((self.root / "internal/web/dist/index.html").read_text(), "ui")
        self.assertTrue((self.root / "internal/web/dist/PLACEHOLDER.md").is_file())

    def test_build_with_path_resolving_pnpm_launcher(self):
        commands = self.run_task("build")
        self.assertIn("pnpm install\n", commands)
        self.assertIn("pnpm gen:api\n", commands)
        self.assertIn("pnpm build\n", commands)
        # openapi.json comes from the binary built first.
        self.assertIn("bin swagger\n", commands)
        self.assertNotIn("go run", commands)
        self.assert_built(commands)

        # Unchanged frontend: no pnpm at all, the UI is still embedded.
        for _ in range(20):
            commands = self.run_task("build")
            self.assertNotIn("pnpm", commands)
            self.assert_built(commands)

    def test_frontend_change_rebuilds_bundle(self):
        self.run_task("build")
        (self.root / "frontend/src/main.tsx").write_text("v2")
        commands = self.run_task("build")
        self.assertNotIn("pnpm install", commands)
        self.assertIn("pnpm build\n", commands)
        self.assert_built(commands)

    def test_dev_build_then_build_rebuilds_production_bundle(self):
        self.run_task("build")
        commands = self.run_task("web:build:dev")
        self.assertIn("pnpm build:dev\n", commands)
        self.assertEqual((self.root / "internal/web/dist/index.html").read_text(), "dev")
        commands = self.run_task("build")
        self.assertIn("pnpm build\n", commands)
        self.assert_built(commands)

    def test_custom_binary_name(self):
        commands = self.run_task("build", "CLI_BIN_NAME=custom-cli")
        self.assertIn("bin swagger\n", commands)
        # Not a git checkout: no commit time to stamp, and no wall clock
        # (it would make every link differ).
        self.assertIn("-X main.buildTime=unknown ", commands)
        self.assert_built(commands, "custom-cli")

    def test_cross_compile_takes_openapi_from_go_run(self):
        commands = self.run_task("build", "OS=linux", "ARCH=arm64")
        self.assertIn("go run ./cli/tingly-box swagger\n", commands)
        self.assertNotIn("bin swagger", commands)
        self.assert_built(commands)


if __name__ == "__main__":
    unittest.main()
