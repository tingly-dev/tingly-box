package command

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/lock"
	"github.com/tingly-dev/tingly-box/internal/shortcut"
)

// fakeUpdate fakes the external steps of updateRunner and records what they
// were asked to run.
type fakeUpdate struct {
	npmErr      error
	prefix      string
	prefixErr   error
	launcherErr error

	npmCalls     [][]string
	prefixCalls  int
	launcherName string
	launcherArgs []string
	out          bytes.Buffer
}

func (f *fakeUpdate) runner(source LaunchSource) *updateRunner {
	return &updateRunner{
		source: source,
		out:    &f.out,
		runNpm: func(args ...string) error {
			f.npmCalls = append(f.npmCalls, append([]string(nil), args...))
			return f.npmErr
		},
		npmPrefix: func() (string, error) {
			f.prefixCalls++
			if f.prefixErr != nil {
				return "", f.prefixErr
			}
			return f.prefix, nil
		},
		runLauncher: func(launcher string, args ...string) error {
			f.launcherName = launcher
			f.launcherArgs = append([]string(nil), args...)
			return f.launcherErr
		},
	}
}

// lockServer takes the single-instance lock the way a running server holds
// it, so update sees a running server without starting one.
func lockServer(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	fl := lock.NewFileLock(dir)
	if err := fl.TryLock(); err != nil {
		t.Fatalf("take lock: %v", err)
	}
	t.Cleanup(func() { _ = fl.Unlock() })
}

func TestUpdateRequiresNpmInstall(t *testing.T) {
	cases := []struct {
		name    string
		source  LaunchSource
		wantErr string
	}{
		{"no source (standalone binary)", "", "global npm install"},
		{"binary source", LaunchSource(shortcut.SourceBinary), "global npm install"},
		{"npx source", LaunchSource(shortcut.SourceNpx), "npx tingly-box@latest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeUpdate{}
			err := f.runner(tc.source).run(t.TempDir())
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("run() error = %v, want error containing %q", err, tc.wantErr)
			}
			if len(f.npmCalls) != 0 {
				t.Errorf("npm was run for a non-npm install: %v", f.npmCalls)
			}
			if f.launcherName != "" {
				t.Errorf("launcher was run for a non-npm install: %s %v", f.launcherName, f.launcherArgs)
			}
		})
	}
}

func TestUpdateInstallsAndRestartsRunningServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")
	lockServer(t, dir)

	f := &fakeUpdate{prefix: "/npm/prefix"}
	if err := f.runner(LaunchSource(shortcut.SourceNpm)).run(dir); err != nil {
		t.Fatalf("run: %v", err)
	}

	wantNpm := []string{"install", "-g", "--ignore-scripts", "--no-audit", "--no-fund", "tingly-box@latest"}
	if len(f.npmCalls) != 1 || !reflect.DeepEqual(f.npmCalls[0], wantNpm) {
		t.Errorf("npm calls = %v, want one call with %v", f.npmCalls, wantNpm)
	}
	if want := npmLauncher("/npm/prefix"); f.launcherName != want {
		t.Errorf("launcher = %q, want %q", f.launcherName, want)
	}
	wantArgs := []string{"--config-dir", dir, "restart"}
	if !reflect.DeepEqual(f.launcherArgs, wantArgs) {
		t.Errorf("launcher args = %v, want %v", f.launcherArgs, wantArgs)
	}
	if !strings.Contains(f.out.String(), "Restarting the running server") {
		t.Errorf("output does not say the server is restarting: %q", f.out.String())
	}
}

func TestUpdateWithoutRunningServerSkipsRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")

	f := &fakeUpdate{prefix: "/npm/prefix"}
	if err := f.runner(LaunchSource(shortcut.SourceNpm)).run(dir); err != nil {
		t.Fatalf("run: %v", err)
	}

	if len(f.npmCalls) != 1 {
		t.Errorf("npm calls = %v, want one install", f.npmCalls)
	}
	if f.prefixCalls != 0 || f.launcherName != "" {
		t.Errorf("restart was attempted without a running server: prefixCalls=%d launcher=%q", f.prefixCalls, f.launcherName)
	}
	if !strings.Contains(f.out.String(), "not running") {
		t.Errorf("output does not say the server is not running: %q", f.out.String())
	}
}

func TestUpdateStopsWhenNpmInstallFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")
	lockServer(t, dir)

	f := &fakeUpdate{npmErr: errors.New("boom"), prefix: "/npm/prefix"}
	err := f.runner(LaunchSource(shortcut.SourceNpm)).run(dir)
	if err == nil || !strings.Contains(err.Error(), "npm install failed") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("run() error = %v, want npm install failure wrapping boom", err)
	}
	if f.prefixCalls != 0 || f.launcherName != "" {
		t.Errorf("restart was attempted after a failed install: prefixCalls=%d launcher=%q", f.prefixCalls, f.launcherName)
	}
}

func TestUpdatePrefixFailurePointsAtManualRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")
	lockServer(t, dir)

	f := &fakeUpdate{prefixErr: errors.New("no npm")}
	err := f.runner(LaunchSource(shortcut.SourceNpm)).run(dir)
	if err == nil || !strings.Contains(err.Error(), "tb restart") || !strings.Contains(err.Error(), "npm global prefix") {
		t.Fatalf("run() error = %v, want prefix failure pointing at manual restart", err)
	}
	if f.launcherName != "" {
		t.Errorf("launcher was run without a prefix: %s", f.launcherName)
	}
}

func TestUpdateRestartFailurePointsAtManualRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")
	lockServer(t, dir)

	f := &fakeUpdate{prefix: "/npm/prefix", launcherErr: errors.New("exit status 1")}
	err := f.runner(LaunchSource(shortcut.SourceNpm)).run(dir)
	if err == nil || !strings.Contains(err.Error(), "restarting the server failed") || !strings.Contains(err.Error(), "tb restart") {
		t.Fatalf("run() error = %v, want restart failure pointing at manual restart", err)
	}
}

func TestLauncherRestartArgs(t *testing.T) {
	if got := launcherRestartArgs(constant.GetTinglyConfDir()); !reflect.DeepEqual(got, []string{"restart"}) {
		t.Errorf("default config dir: args = %v, want [restart]", got)
	}
	custom := filepath.Join(t.TempDir(), "conf")
	want := []string{"--config-dir", custom, "restart"}
	if got := launcherRestartArgs(custom); !reflect.DeepEqual(got, want) {
		t.Errorf("custom config dir: args = %v, want %v", got, want)
	}
}
