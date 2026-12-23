package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBaselineReusesSummaryAndPreservesPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell wrapper")
	}
	root := filepath.Join(t.TempDir(), "repository with spaces")
	scripts := filepath.Join(root, "scripts")
	bin := filepath.Join(root, "bin")
	for _, dir := range []string{scripts, bin} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	source, err := os.ReadFile("../../tests/harness-baseline.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scripts, "harness-baseline.sh")
	if err := os.WriteFile(script, source, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go", "claude", "codex", "opencode"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	harness := filepath.Join(bin, "fake harness")
	// The stub captures argv and creates the CSV that later runs must reuse.
	stub := `#!/bin/sh
printf '%s\n' CALL "$@" >> "$HARNESS_BASELINE_TEST_LOG"
while [ "$#" -gt 0 ]; do
    if [ "$1" = --summary ]; then : > "$2"; break; fi
    shift
done
`
	if err := os.WriteFile(harness, []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "providers with spaces.yaml")
	if err := os.WriteFile(config, nil, 0600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "args.log")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HARNESS_BIN", harness)
	t.Setenv("HARNESS_BASELINE_TEST_LOG", log)
	for _, flags := range [][]string{nil, {"--only-failing"}, {"--resume"}} {
		args := append([]string{script, "--real", config, "--extra", "--timeout 5m"}, flags...)
		cmd := exec.Command("sh", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v\n%s", flags, err, out)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "CALL\n")[1:]
	if len(calls) != 6 {
		t.Fatalf("expected 6 invocations, got %d: %s", len(calls), data)
	}
	var summary string
	for i, call := range calls {
		args := strings.Split(strings.TrimSpace(call), "\n")
		for j, arg := range args {
			if arg == "--summary" {
				if summary == "" {
					summary = args[j+1]
				} else if summary != args[j+1] {
					t.Fatalf("summary changed: %s -> %s", summary, args[j+1])
				}
			}
		}
		has := func(flag string) bool {
			for _, arg := range args {
				if arg == flag {
					return true
				}
			}
			return false
		}
		if !has("--timeout") || !has("5m") {
			t.Fatalf("extra arguments lost: %v", args)
		}
		if i%2 == 1 && !has(config) {
			t.Fatalf("config path split: %v", args)
		}
		if i == 2 && (has("--resume") || has("--only-failing")) {
			t.Fatalf("mock smoke must still run during real-provider retry: %v", args)
		}
		if i == 3 && !has("--only-failing") {
			t.Fatalf("real retry lost filter: %v", args)
		}
		if i >= 4 && !has("--resume") {
			t.Fatalf("resume flag lost: %v", args)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, ".tmp", "harness"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected one run and latest symlink, got %v", entries)
	}
}
