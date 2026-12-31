package command

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/lock"
	"github.com/tingly-dev/tingly-box/internal/shortcut"
)

// npmPackage is the globally installed npm package that provides the
// tingly-box / tb launcher.
const npmPackage = "tingly-box"

// UpdateCmdKong is the `update` (alias `upgrade`) command: installs the latest
// npm release and restarts a running server onto it — the
// `npm install -g tingly-box@latest` + `tb restart` pair in one command
// (#3454).
//
// It is deliberately npm-only. npx, Docker and standalone binaries have
// their own update stories, so the command says which one applies instead of
// installing something the running server would not pick up.
type UpdateCmdKong struct{}

func (u *UpdateCmdKong) Run(appManager *app.AppManager, source LaunchSource) error {
	return newUpdateRunner(source).run(appManager.ConfigDir())
}

// updateRunner holds the external steps of `update` as function fields, so
// tests can exercise the flow without npm, a second tingly-box install or a
// running server.
type updateRunner struct {
	source      LaunchSource
	out         io.Writer
	runNpm      func(args ...string) error
	npmPrefix   func() (string, error)
	runLauncher func(launcher string, args ...string) error
}

func newUpdateRunner(source LaunchSource) *updateRunner {
	return &updateRunner{
		source: source,
		out:    os.Stdout,
		runNpm: func(args ...string) error {
			return runAttached(updateExec(npmExecutable(), args...))
		},
		npmPrefix: func() (string, error) {
			var out bytes.Buffer
			cmd := updateExec(npmExecutable(), "prefix", "-g")
			cmd.Stdout = &out
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return "", err
			}
			return strings.TrimSpace(out.String()), nil
		},
		runLauncher: func(launcher string, args ...string) error {
			return runAttached(updateExec(launcher, args...))
		},
	}
}

func (r *updateRunner) run(configDir string) error {
	switch r.source {
	case shortcut.SourceNpm:
	case shortcut.SourceNpx:
		return fmt.Errorf("'tingly-box update' only updates a global npm install; this process was started via npx — run 'npx tingly-box@latest' instead")
	default:
		return fmt.Errorf("'tingly-box update' only updates a global npm install ('npm install -g %s'); this is a standalone binary — download the latest release from https://github.com/tingly-dev/tingly-box/releases", npmPackage)
	}

	fmt.Fprintf(r.out, "Installing the latest %s from npm...\n", npmPackage)
	// --ignore-scripts: the package and its platform packages ship no
	// lifecycle scripts, so there is nothing to run; --no-audit/--no-fund
	// keep the output to what changed. The user's npm registry config (e.g. a
	// mirror in .npmrc) applies as usual.
	if err := r.runNpm("install", "-g", "--ignore-scripts", "--no-audit", "--no-fund", npmPackage+"@latest"); err != nil {
		return fmt.Errorf("npm install failed: %w", err)
	}

	if !lock.NewFileLock(configDir).IsLocked() {
		fmt.Fprintln(r.out, "Updated tingly-box. The server is not running — run 'tingly-box start' / 'tb start' when you need it.")
		return nil
	}

	// Restart through the freshly installed launcher: this process is still
	// the previous version's binary, so restarting from here would just bring
	// the old version back. `restart` stops the old server, continues on the
	// port it was actually serving and starts the new daemon.
	prefix, err := r.npmPrefix()
	if err != nil {
		return fmt.Errorf("installed the latest tingly-box, but could not locate the npm global prefix to restart the server (%w); run 'tingly-box restart' / 'tb restart' to switch to the new version", err)
	}
	fmt.Fprintln(r.out, "Restarting the running server on the new version...")
	if err := r.runLauncher(npmLauncher(prefix), launcherRestartArgs(configDir)...); err != nil {
		return fmt.Errorf("installed the latest tingly-box, but restarting the server failed (%w); run 'tingly-box restart' / 'tb restart' to switch to the new version", err)
	}
	return nil
}

// launcherRestartArgs builds the new launcher's argv: `restart` carrying
// --config-dir only when this process used a non-default config directory,
// so the restart targets the server that is actually running.
func launcherRestartArgs(configDir string) []string {
	args := []string{"restart"}
	if configDir != "" && configDir != constant.GetTinglyConfDir() {
		args = append([]string{"--config-dir", configDir}, args...)
	}
	return args
}

func runAttached(cmd *exec.Cmd) error {
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// updateExec builds the command for an npm-provided executable. On Windows
// those are .cmd batch shims, which CreateProcess cannot start directly, so
// they run through cmd.exe.
func updateExec(name string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" && isBatchFile(name) {
		return exec.Command("cmd.exe", append([]string{"/d", "/c", name}, args...)...)
	}
	return exec.Command(name, args...)
}

func isBatchFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".cmd" || ext == ".bat"
}

func npmExecutable() string {
	if runtime.GOOS == "windows" {
		return "npm.cmd"
	}
	return "npm"
}

// npmLauncher is the tingly-box launcher `npm install -g` links into the npm
// global prefix.
func npmLauncher(prefix string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(prefix, "tingly-box.cmd")
	}
	return filepath.Join(prefix, "bin", "tingly-box")
}
