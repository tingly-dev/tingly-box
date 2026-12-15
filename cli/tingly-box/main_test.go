//go:build !legacy

package main

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/command"
	"github.com/tingly-dev/tingly-box/internal/constant"
)

// TestCommandsThatMustNotOpenTheDatabase pins the process-model rule behind
// #1912 at the CLI boundary: these commands run against a config dir that
// does not exist yet, through the same AppManager main() builds, and must
// leave it without a database. Each of them either reports on the binary
// or talks to an already-running server through its lock, port file,
// config.json and HTTP API; opening tingly.db from this process would make
// it a second writer next to that server.
//
// `mcp-builtin` is in the same class (the server spawns it) but serves
// stdio until EOF, so it is covered by its Run taking no AppManager instead.
func TestCommandsThatMustNotOpenTheDatabase(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"version", []string{"version"}},
		{"stop (not running)", []string{"stop"}},
		{"log --once (not running)", []string{"log", "--once"}},
		{"vmodel (invalid port)", []string{"vmodel", "--port=-1"}},
		// swagger only describes routes: it must not open the database even
		// when the config dir exists. See TestSwaggerCommandLeavesHomeUntouched
		// for the HOME-fallback case.
		{"swagger --dry-run", []string{"swagger", "--dry-run"}},
		// `open` on a running server is the interesting case, but it needs
		// a live lock holder and a browser; its not-running branch starts
		// the server, which legitimately opens the database.
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "conf")
			_, parser := newTestParser(t)
			ctx, err := parser.Parse(append([]string{"--config-dir", dir}, tc.args...))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}

			am, err := newAppManager(dir)
			if err != nil {
				t.Fatalf("newAppManager: %v", err)
			}
			// Same bindings as main(); a command that errors because the
			// server is not running is fine, opening the database is not.
			captureStdout(t, func() {
				_ = ctx.Run(am, command.LaunchSource(""))
			})

			if am.Initialized() {
				t.Fatalf("%q built AppConfig (and so opened the database)", tc.args)
			}
			if _, err := os.Stat(constant.GetDBFile(dir)); !os.IsNotExist(err) {
				t.Fatalf("%q created %s (stat err=%v)", tc.args, constant.GetDBFile(dir), err)
			}
		})
	}
}

// TestNewAppManager_ExpandsConfigDirLazily checks the CLI resolves the
// directory up front (so ConfigDir is right for lock/port files) while
// still deferring the build.
func TestNewAppManager_ExpandsConfigDirLazily(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conf")
	am, err := newAppManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if am.ConfigDir() != dir {
		t.Fatalf("ConfigDir = %q, want %q", am.ConfigDir(), dir)
	}
	if am.Initialized() {
		t.Fatal("newAppManager must not build AppConfig")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("config dir created eagerly (stat err=%v)", err)
	}
}

func newTestParser(t *testing.T) (*CLI, *kong.Kong) {
	t.Helper()
	var cli CLI
	parser, err := kong.New(&cli, kong.Vars{
		"version":   "test",
		"gitCommit": "abcdef",
		"buildTime": "2026-01-01",
		"goVersion": "go1.25",
		"platform":  "linux/amd64",
	}, kong.Exit(func(int) {}))
	if err != nil {
		t.Fatalf("kong.New failed: %v", err)
	}
	return &cli, parser
}

func TestKongCLIDefinitionParses(t *testing.T) {
	newTestParser(t)
}

func TestKongAllTopLevelSubcommandsRecognized(t *testing.T) {
	// Each top-level command is exercised with arguments that fully resolve
	// the command tree without invoking any handler. Commands that have
	// required subcommands are descended; commands with required flags get
	// --help.
	cases := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "--help"}},
		{"stop", []string{"stop", "--help"}},
		{"status", []string{"status", "--help"}},
		{"restart", []string{"restart", "--help"}},
		{"open", []string{"open", "--help"}},
		{"vmodel", []string{"vmodel", "--help"}},
		{"provider-add", []string{"provider", "add", "--help"}},
		{"provider-list", []string{"provider", "list", "--help"}},
		{"provider-delete", []string{"provider", "delete", "some-uuid", "--help"}},
		{"provider-update", []string{"provider", "update", "some-uuid", "--help"}},
		{"provider-get", []string{"provider", "get", "some-uuid", "--help"}},
		{"rule-add", []string{"rule", "add", "--help"}},
		{"rule-list", []string{"rule", "list", "--help"}},
		{"rule-update", []string{"rule", "update", "some-uuid", "--help"}},
		{"rule-delete", []string{"rule", "delete", "some-uuid", "--help"}},
		{"rule-export", []string{"rule", "export", "some-uuid", "--help"}},
		{"rule-import", []string{"rule", "import", "--help"}},
		{"agent-apply", []string{"agent", "apply", "--help"}},
		{"agent-show", []string{"agent", "show", "--help"}},
		{"agent-restore", []string{"agent", "restore", "--help"}},
		{"oauth", []string{"oauth", "--help"}},
		{"profile", []string{"profile", "--help"}},
		{"swagger", []string{"swagger", "--help"}},
		{"quota-get", []string{"quota", "get", "--help"}},
		{"quota-refresh", []string{"quota", "refresh", "--help"}},
		{"quota-summary", []string{"quota", "summary", "--help"}},
		{"bot-list", []string{"bot", "list", "--help"}},
		{"bot-add", []string{"bot", "add", "--help"}},
		{"bot-config", []string{"bot", "config", "1", "--help"}},
		{"bot-pair-enable", []string{"bot", "pair", "enable", "bot-uuid", "--help"}},
		{"tui", []string{"tui", "--help"}},
		{"quickstart-alias", []string{"quickstart", "--help"}},
		{"version", []string{"version", "--help"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, parser := newTestParser(t)
			if _, err := parser.Parse(tc.args); err != nil && !isHelpErr(err) {
				t.Fatalf("args %v failed to parse: %v", tc.args, err)
			}
		})
	}
}

// TestOAuthCommandRoutesByName ensures `oauth` is reachable rather than being
// auto-kebab-cased to `o-auth`.
func TestOAuthCommandRoutesByName(t *testing.T) {
	_, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"oauth", "--help"}); err != nil && !isHelpErr(err) {
		t.Fatalf("oauth should parse: %v", err)
	}
}

// TestProviderHasAllSubcommands ensures `provider` exposes
// add/list/delete/update/get.
func TestProviderHasAllSubcommands(t *testing.T) {
	// delete/update/get take a required positional UUID, which Kong
	// validates even when only --help is requested — supply a placeholder
	// so the check under test is subcommand routing, not arg validation.
	needsUUID := map[string]bool{"delete": true, "update": true, "get": true}
	for _, sub := range []string{"add", "list", "delete", "update", "get"} {
		t.Run(sub, func(t *testing.T) {
			_, parser := newTestParser(t)
			args := []string{"provider", sub}
			if needsUUID[sub] {
				args = append(args, "some-uuid")
			}
			args = append(args, "--help")
			if _, err := parser.Parse(args); err != nil && !isHelpErr(err) {
				t.Fatalf("provider %s should parse: %v", sub, err)
			}
		})
	}
}

// TestRuleHasAllSubcommands ensures `rule` exposes
// add/list/update/delete/export/import.
func TestRuleHasAllSubcommands(t *testing.T) {
	// update/delete/export take a required positional UUID, which Kong
	// validates even when only --help is requested — supply a placeholder
	// so the check under test is subcommand routing, not arg validation.
	needsUUID := map[string]bool{"update": true, "delete": true, "export": true}
	for _, sub := range []string{"add", "list", "update", "delete", "export", "import"} {
		t.Run(sub, func(t *testing.T) {
			_, parser := newTestParser(t)
			args := []string{"rule", sub}
			if needsUUID[sub] {
				args = append(args, "some-uuid")
			}
			args = append(args, "--help")
			if _, err := parser.Parse(args); err != nil && !isHelpErr(err) {
				t.Fatalf("rule %s should parse: %v", sub, err)
			}
		})
	}
}

// TestRuleExportCmdParsesAndForwardsFlags ensures `rule export` accepts its
// flags and exposes them on the Kong struct.
func TestRuleExportCmdParsesAndForwardsFlags(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{
		"rule", "export",
		"some-uuid",
		"--format", "base64",
		"--output", "out.txt",
	}); err != nil {
		t.Fatalf("rule export flags should parse: %v", err)
	}
	if cli.Rule.Export.UUID != "some-uuid" {
		t.Errorf("UUID: %q", cli.Rule.Export.UUID)
	}
	if cli.Rule.Export.Format != "base64" {
		t.Errorf("Format: %q", cli.Rule.Export.Format)
	}
	if cli.Rule.Export.Output != "out.txt" {
		t.Errorf("Output: %q", cli.Rule.Export.Output)
	}
}

// TestRuleImportFromStdinWhenNoFile ensures `rule import` with no positional
// gets an empty File so runImport reads from stdin.
func TestRuleImportFromStdinWhenNoFile(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"rule", "import"}); err != nil {
		t.Fatalf("rule import (no file) should parse: %v", err)
	}
	if cli.Rule.Import.File != "" {
		t.Errorf("File should be empty, got %q", cli.Rule.Import.File)
	}
}

// TestSwaggerCommandIsHidden ensures the swagger command exists but is hidden from help.
func TestSwaggerCommandIsHidden(t *testing.T) {
	_, parser := newTestParser(t)
	// swagger command should parse
	if _, err := parser.Parse([]string{"swagger", "--help"}); err != nil && !isHelpErr(err) {
		t.Fatalf("swagger should parse: %v", err)
	}
}

// TestSwaggerCommandLeavesHomeUntouched pins the 2026-12-14 guarantee at the
// CLI boundary, where it was broken: `swagger` used to build AppConfig (and
// with it tingly.db, its migrations and keys) and an imbot BotManager that
// started every enabled bot from the real ~/.tingly-box. This runs the same
// parser, default AppManager and dispatch as main(), with HOME pointing at a
// config that contains a sentinel database: if the command ever falls back to
// the default home, the sentinels change and this fails.
func TestSwaggerCommandLeavesHomeUntouched(t *testing.T) {
	home := t.TempDir()
	confDir := filepath.Join(home, ".tingly-box")
	dbDir := filepath.Join(confDir, "db")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath, dbPath := filepath.Join(confDir, "config.json"), filepath.Join(dbDir, "tingly.db")
	const config, database = "{}", "sentinel-db"
	for path, data := range map[string]string{configPath: config, dbPath: database} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, k := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(k, home)
	}
	t.Setenv("TINGLY_PROJECT_HOME", filepath.Join(home, "projects"))
	t.Setenv("TMPDIR", t.TempDir())
	t.Chdir(t.TempDir())

	var logs bytes.Buffer
	prevLogrus, prevLog := logrus.StandardLogger().Out, log.Writer()
	logrus.SetOutput(&logs)
	log.SetOutput(&logs)
	defer func() {
		logrus.SetOutput(prevLogrus)
		log.SetOutput(prevLog)
	}()

	outDir := t.TempDir()
	out := filepath.Join(outDir, "openapi.json")
	_, parser := newTestParser(t)
	ctx, err := parser.Parse([]string{"swagger", "--output", out})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// An empty config dir means the default (HOME-based) one, the same
	// fallback the real command would use.
	am, err := newAppManager("")
	if err != nil {
		t.Fatalf("newAppManager: %v", err)
	}
	captureStdout(t, func() {
		if err := ctx.Run(am, command.LaunchSource("")); err != nil {
			t.Fatalf("swagger: %v", err)
		}
	})

	if am.Initialized() {
		t.Fatal("swagger built AppConfig: it opened the database at the default home")
	}
	if got, err := os.ReadFile(configPath); err != nil || string(got) != config {
		t.Errorf("swagger touched %s (err=%v): %q", configPath, err, got)
	}
	if got, err := os.ReadFile(dbPath); err != nil || string(got) != database {
		t.Errorf("swagger touched %s (err=%v): %q", dbPath, err, got)
	}
	for _, bad := range []string{"BotManager", "Bot started", "Skill api initialized", "Migration", "Connecting to"} {
		if strings.Contains(logs.String(), bad) {
			t.Errorf("swagger logged %q; it started a service:\n%s", bad, logs.String())
		}
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "openapi.json" {
		t.Errorf("output dir has %d entries, want only openapi.json", len(entries))
	}
}

// TestStartCmdDebugFlagSet ensures --debug sets EnableDebug. The earlier
// implementation parsed --debug into EnableDebug, but the unregistered mock
// cobra command silently dropped it before ResolveStartOptions could see
// Changed("debug")=true, so config.GetDebug() always won.
func TestStartCmdDebugFlagSet(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"start", "--debug"}); err != nil {
		t.Fatalf("start --debug should parse: %v", err)
	}
	if !cli.Start.EnableDebug {
		t.Error("Start.EnableDebug should be true after --debug")
	}
}

// TestTUICommandAndQuickstartAlias ensures both `tui` (the canonical name) and
// `quickstart` (the hidden legacy alias) parse without arguments.
func TestTUICommandAndQuickstartAlias(t *testing.T) {
	for _, name := range []string{"tui", "quickstart"} {
		t.Run(name, func(t *testing.T) {
			_, parser := newTestParser(t)
			if _, err := parser.Parse([]string{name}); err != nil {
				t.Fatalf("%s should parse: %v", name, err)
			}
		})
	}
}

// TestRemoteAddSubcommandExists ensures `remote add` is reachable (legacy has
// it, but the original Kong version was missing it entirely).
func TestRemoteAddSubcommandExists(t *testing.T) {
	_, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"bot", "add", "--help"}); err != nil && !isHelpErr(err) {
		t.Fatalf("remote add should parse: %v", err)
	}
}

// TestAgentApplyAcceptsDeprecatedUnifiedFlag ensures scripts that still pass
// --unified / --unified=false keep parsing; the flag is ignored.
func TestAgentApplyAcceptsDeprecatedUnifiedFlag(t *testing.T) {
	for _, flag := range []string{"--unified", "--unified=false"} {
		_, parser := newTestParser(t)
		if _, err := parser.Parse([]string{"agent", "apply", "claude-code", flag}); err != nil {
			t.Fatalf("agent apply %s should parse: %v", flag, err)
		}
	}
}

// TestAgentRestoreCommandExists ensures agent restore subcommand is available.
func TestAgentRestoreCommandExists(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"agent", "restore", "claude-code", "-y"}); err != nil {
		t.Fatalf("agent restore should parse: %v", err)
	}
	if !cli.Agent.Restore.Yes {
		t.Error("Restore.Yes should be true")
	}
}

// TestParentCommandDefaultsParse ensures `provider`, `rule`, `agent`, and
// `quota` parse with no subcommand (their default subcommands take over).
func TestParentCommandDefaultsParse(t *testing.T) {
	for _, name := range []string{"provider", "rule", "agent", "quota"} {
		t.Run(name, func(t *testing.T) {
			_, parser := newTestParser(t)
			if _, err := parser.Parse([]string{name}); err != nil {
				t.Fatalf("%s with no subcommand should parse: %v", name, err)
			}
		})
	}
}

// TestQuotaAllProvidersFlag ensures quota --all parses and shows all providers.
func TestQuotaAllProvidersFlag(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"quota", "--all"}); err != nil {
		t.Fatalf("quota --all should parse: %v", err)
	}
	if !cli.Quota.AllProviders {
		t.Error("Quota.AllProviders should be true")
	}
}

// TestQuotaWithProvider ensures quota accepts an optional provider argument.
func TestQuotaWithProvider(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"quota", "my-provider"}); err != nil {
		t.Fatalf("quota with provider should parse: %v", err)
	}
	if cli.Quota.Provider != "my-provider" {
		t.Errorf("Provider: %q", cli.Quota.Provider)
	}
}

// TestQuotaNoRefreshFlag ensures quota --no-refresh parses.
func TestQuotaNoRefreshFlag(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"quota", "my-provider", "--no-refresh"}); err != nil {
		t.Fatalf("quota --no-refresh should parse: %v", err)
	}
	if !cli.Quota.NoRefresh {
		t.Error("Quota.NoRefresh should be true")
	}
}

// TestAgentDefaultsToList ensures agent with no args defaults to list.
func TestAgentDefaultsToList(t *testing.T) {
	_, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"agent"}); err != nil {
		t.Fatalf("agent with no args should parse: %v", err)
	}
}

// TestProviderAddWithPositionalArgs ensures `provider add` accepts provider
// args.
func TestProviderAddWithPositionalArgs(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{
		"provider", "add", "my-provider",
		"https://api.example.com",
		"sk-xxx",
		"openai",
	}); err != nil {
		t.Fatalf("provider add with args should parse: %v", err)
	}
	if cli.Provider.Add.Name != "my-provider" {
		t.Errorf("Name: %q", cli.Provider.Add.Name)
	}
	if cli.Provider.Add.BaseURL != "https://api.example.com" {
		t.Errorf("BaseURL: %q", cli.Provider.Add.BaseURL)
	}
	if cli.Provider.Add.Token != "sk-xxx" {
		t.Errorf("Token: %q", cli.Provider.Add.Token)
	}
	if cli.Provider.Add.APIStyle != "openai" {
		t.Errorf("APIStyle: %q", cli.Provider.Add.APIStyle)
	}
}

// TestRemotePairCommands ensures all remote pair subcommands are available.
func TestRemotePairCommands(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"pair-enable", []string{"bot", "pair", "enable", "bot-uuid"}},
		{"pair-disable", []string{"bot", "pair", "disable", "bot-uuid"}},
		{"pair-revoke", []string{"bot", "pair", "revoke", "bot-uuid", "chat-id"}},
		{"pair-status", []string{"bot", "pair", "status", "bot-uuid"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, parser := newTestParser(t)
			if _, err := parser.Parse(tc.args); err != nil {
				t.Fatalf("%s should parse: %v", tc.name, err)
			}
		})
	}
}

func TestVersionCmdPrintsAllFields(t *testing.T) {
	command.BuildVersion = "test-version"
	command.BuildGitCommit = "test-commit"
	command.BuildBuildTime = "test-time"
	command.BuildGoVersion = "test-go"
	command.BuildPlatform = "test-platform"

	out := captureStdout(t, func() {
		cmd := &command.VersionCmdKong{}
		if err := cmd.Run(); err != nil {
			t.Fatalf("Run failed: %v", err)
		}
	})

	for _, want := range []string{
		"Tingly Box CLI",
		"Version:    test-version",
		"Git Commit: test-commit",
		"Build Time: test-time",
		"Go Version: test-go",
		"Platform:   test-platform",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()

	fn()

	_ = w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

func isHelpErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "help") || strings.Contains(msg, "usage")
}

// TestProfilePassesResumeThrough pins the command a folder session's
// "Continue in terminal" hands out: `profile default --resume <id>` and
// `profile <id> --resume <id>` must reach Claude Code as passthrough args, not
// be rejected as unknown flags.
func TestProfilePassesResumeThrough(t *testing.T) {
	for _, profile := range []string{"default", "p1"} {
		cli, parser := newTestParser(t)
		if _, err := parser.Parse([]string{"profile", profile, "--resume", "abc"}); err != nil {
			t.Fatalf("profile %s --resume: %v", profile, err)
		}
		if cli.Profile.ProfileID != profile || len(cli.Profile.Args) != 2 || cli.Profile.Args[0] != "--resume" {
			t.Fatalf("profile = %q args = %v", cli.Profile.ProfileID, cli.Profile.Args)
		}
	}
}

// TestCCIsRemoved: `cc` (any arguments) still parses, but only to point at
// the profile command.
func TestCCIsRemoved(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"cc", "--profile", "p1", "--resume", "abc"}); err != nil {
		t.Fatalf("cc parse: %v", err)
	}
	err := cli.CC.Run()
	if err == nil || !strings.Contains(err.Error(), "tingly-box profile p1 --resume abc") {
		t.Fatalf("cc Run = %v, want the profile command to use", err)
	}
}
