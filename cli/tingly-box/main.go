// Tingly Box CLI - Kong-based implementation

package main

import (
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	_ "time/tzdata" // Embed timezone data for static builds

	"github.com/alecthomas/kong"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/command"
	"github.com/tingly-dev/tingly-box/pkg/fs"
	tinfer "github.com/tingly-dev/tingly-infer"
)

var (
	version   = "dev"
	gitCommit = "unknown"
	buildTime = "unknown"
	goVersion = "unknown"
	platform  = "unknown"
)

// CLI is the main Kong CLI structure
type CLI struct {
	ConfigDir string `kong:"flag,name='config-dir',help='Configuration directory'"`
	Verbose   bool   `kong:"flag,name='verbose',short='v',help='Verbose output'"`
	PProf     bool   `kong:"flag,name='pprof',help='Run with pprof in :6060'"`
	Source    string `kong:"flag,name='source',help='How tingly-box was launched (binary, npx, npm); used to match the shortcut it creates/refreshes to the install method'"`

	// Server commands
	Start   command.StartCmdKong   `kong:"cmd,help='Start the server'"`
	Stop    command.StopCmdKong    `kong:"cmd,help='Stop the server'"`
	Status  command.StatusCmdKong  `kong:"cmd,help='Show status'"`
	Restart command.RestartCmdKong `kong:"cmd,help='Restart the server'"`
	Open    command.OpenCmdKong    `kong:"cmd,help='Open web UI'"`
	VModel  command.VModelCmdKong  `kong:"cmd,name='vmodel',help='Run a standalone virtual-model API from JSON/YAML definitions'"`

	// Create a double-click shortcut (desktop / start menu) to launch Tingly Box
	Shortcut command.ShortcutCmdKong `kong:"cmd,help='Create a desktop/start-menu shortcut to launch Tingly Box'"`

	// Provider / rule management: pure CI surface, one operation per
	// invocation, never interactive — see provider_cmd.go / rule_cmd.go.
	Provider command.ProviderCmdKong `kong:"cmd,help='Manage providers (list/add/get/update/delete)'"`
	Rule     command.RuleCmdKong     `kong:"cmd,help='Manage routing rules (list/add/update/delete/export/import)'"`

	// Agent commands
	Agent command.AgentCmdKong `kong:"cmd,help='Agent configuration'"`

	// OAuth
	OAuth command.OAuthCmdKong `kong:"cmd,name='oauth',help='OAuth authentication'"`

	// Tingly-box token management (auth + model, view / refresh)
	Token command.TokenCmdKong `kong:"cmd,name='token',help='View or refresh tingly-box auth/model tokens'"`

	// Claude Code
	Profile command.ProfileCmdKong `kong:"cmd,aliases='use',help='Launch Claude Code (profile default, or a named profile) and manage profiles'"`
	// Removed: only points at `profile`.
	CC command.CCmdKong `kong:"cmd,hidden,help='Removed: use tingly-box profile default / profile <name>'"`

	// Other commands
	Swagger    command.SwaggerCmdKong    `kong:"cmd,hidden,help='Generate OpenAPI schema'"`
	Quota      command.QuotaCmdKong      `kong:"cmd,help='Quota information'"`
	Image      command.ImageCmdKong      `kong:"cmd,help='Maintain locally saved generated images'"`
	Bot        command.BotCmdKong        `kong:"cmd,help='Manage IM bots (chat with Claude Code from Telegram, Feishu, ...)'"`
	TUI        command.TUICmdKong        `kong:"cmd,name='tui',help='Interactive console (QuickStart / Provider / Rule / Agent)'"`
	Quickstart command.QuickstartCmdKong `kong:"cmd,name='quickstart',hidden,help='Jump straight to the QuickStart wizard'"`

	// System log streaming/inspection
	Log command.LogCmdKong `kong:"cmd,name='log',help='View system logs (real-time follow by default, use --once for one-shot)'"`

	// MCP builtin (hidden)
	MCPBuiltin command.MCPBuiltinCmdKong `kong:"cmd,name='mcp-builtin',hidden,help='Start the builtin MCP server (internal use)'"`

	// Version
	Version command.VersionCmdKong `kong:"cmd,help='Show version'"`
}

// newAppManager builds the command host for this process. It resolves the
// config directory now but defers everything else: AppConfig — and with it
// the config tree, tingly.db and every store's migration — is built on the
// first command call that asks for it, and a command that never asks never
// opens the database (see app.AppManager). That is what keeps `version`,
// `stop`, `log`, `open` on a running server and the server-spawned
// `mcp-builtin` from becoming a second SQLite writer next to the server
// (#1912). A failed build prints the same error the eager path printed and
// exits.
func newAppManager(configDir string) (*app.AppManager, error) {
	if configDir != "" {
		expanded, err := fs.ExpandConfigDir(configDir)
		if err != nil {
			return nil, err
		}
		configDir = expanded
	}
	am := app.NewLazyAppManager(configDir, func(err error) {
		fmt.Fprintf(os.Stderr, "Error: Failed to initialize config: %v\n", err)
		os.Exit(1)
	})
	am.SetVersion(version)
	return am, nil
}

func main() {
	// If this process was re-executed as a supervised llama.cpp worker
	// (CPUOptions.Isolation), become the worker and exit before the CLI starts.
	tinfer.MaybeRunWorker()

	command.BuildVersion = version
	command.BuildGitCommit = gitCommit
	command.BuildBuildTime = buildTime
	command.BuildGoVersion = goVersion
	command.BuildPlatform = platform

	var cli CLI

	// Parse CLI. NoExpandSubcommands keeps `--help` showing only the next
	// level of subcommands rather than walking every leaf — so
	// `tingly-box --help` lists `provider` / `rule` (not `provider add` etc.),
	// and `tingly-box provider --help` lists list/add/get/update/delete
	// rather than expanding each one's own flags.
	parser, err := kong.New(&cli,
		kong.Vars{
			"version":   version,
			"gitCommit": gitCommit,
			"buildTime": buildTime,
			"goVersion": goVersion,
			"platform":  platform,
		},
		kong.ConfigureHelp(kong.HelpOptions{NoExpandSubcommands: true}),
		kong.Help(func(options kong.HelpOptions, ctx *kong.Context) error {
			// Print default Kong help
			if err := kong.DefaultHelpPrinter(options, ctx); err != nil {
				return err
			}
			return nil
		}),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to initialize parser: %v\n", err)
		os.Exit(1)
	}

	// A bare `tingly-box` shows help instead of a parse error: the CLI is a
	// toolbox, and starting/restarting the server stays an explicit action
	// (`tingly-box start`). Only the npx shim, where invocation itself
	// expresses "run it now", injects a default command.
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"--help"}
	}

	ctx, parseErr := parser.Parse(args)
	if parseErr != nil {
		parser.Errorf("%v", parseErr)
		os.Exit(1)
	}

	if cli.PProf {
		go func() {
			_ = http.ListenAndServe("127.0.0.1:6060", nil)
		}()
	}

	// Setup verbose logging
	if cli.Verbose {
		logrus.SetLevel(logrus.TraceLevel)
	}

	appManager, err := newAppManager(cli.ConfigDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to initialize config: %v\n", err)
		os.Exit(1)
	}

	// Run the selected command. command.LaunchSource carries how this process
	// was invoked (binary/npx/npm, from --source) so `shortcut`, `start`,
	// and `restart` can generate/refresh a launcher matching the install method.
	if err := ctx.Run(appManager, command.LaunchSource(cli.Source)); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
