package command

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/pkg/browser"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/appconfig"
	"github.com/tingly-dev/tingly-box/internal/command/options"
	"github.com/tingly-dev/tingly-box/internal/command/readiness"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/lock"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/server"
	"github.com/tingly-dev/tingly-box/internal/usecase"
	"github.com/tingly-dev/tingly-box/pkg/daemon"
	"github.com/tingly-dev/tingly-box/pkg/network"
)

// ============== Kong Command Structures ==============

// ServerFlagsKong are the flags that configure the gateway itself. They are
// shared by every entry point that can start one: the CLI's start / restart /
// open (through StartCmdKong) and the GUI binary's root command
// (gui/wails3/main.go), so a server flag added here reaches both.
//
// Host has no default on purpose: the CLI binds every interface when it is
// empty (Docker relies on that), while the GUI pins it to localhost itself.
type ServerFlagsKong struct {
	Port        int    `kong:"flag,name='port',short='p',help='Server port'"`
	Host        string `kong:"flag,name='host',help='Server host'"`
	EnableUI    bool   `kong:"flag,name='ui',short='u',default='true',help='Enable web UI'"`
	EnableDebug bool   `kong:"flag,name='debug',help='Enable debug mode'"`
	// ProjectsDir is where Projects keeps its database and thread worktrees.
	ProjectsDir string `kong:"flag,name='projects-dir',help='Projects data directory, remembered for later starts (default: <config-dir>-project)'"`
}

// Resolve merges these flags into rest (the caller's own flags, e.g. daemon
// or log file) and resolves the result against the config: an explicit
// --debug wins over the config's debug setting, a zero --port falls back to
// the config and a non-zero one overrides it for this run.
func (f ServerFlagsKong) Resolve(appConfig *appconfig.AppConfig, rest options.StartFlags) options.StartServerOptions {
	rest.Port = f.Port
	rest.Host = f.Host
	rest.EnableUI = f.EnableUI
	rest.EnableDebug = f.EnableDebug
	rest.ProjectsDir = f.ProjectsDir
	return options.ResolveStartOptions(newKongShimCmd(f.EnableDebug), rest, appConfig)
}

// StartCmdKong is the Kong version of start command
type StartCmdKong struct {
	ServerFlagsKong
	EnableOpenBrowser    bool   `kong:"flag,name='browser',default='true',help='Auto-open browser'"`
	EnableStyleTransform bool   `kong:"flag,name='adapter',default='true',help='Enable API style transform'"`
	Daemon               bool   `kong:"flag,name='daemon',default='true',negatable,help='Run in the background (default; pass --no-daemon for foreground)'"`
	LogFile              string `kong:"flag,name='log-file',help='Log file path'"`
	EnableShortcut       bool   `kong:"flag,name='shortcut',help='Also create/refresh a desktop shortcut for next time'"`
	// StartTimeout caps how long this launcher waits for the server's health
	// endpoint. 0 uses TINGLY_BOX_START_TIMEOUT or the built-in default.
	StartTimeout time.Duration `kong:"flag,name='start-timeout',help='Max wait for the server health endpoint (default 60s, or $TINGLY_BOX_START_TIMEOUT)'"`
	// Wait keeps waiting past StartTimeout while the server is still
	// starting, instead of reporting "still starting" and exiting.
	Wait bool `kong:"flag,name='wait',help='Keep waiting past --start-timeout while the server is still starting'"`
}

// resolveOptions converts the parsed Kong flags into resolved server options.
// portOverride, when non-zero, replaces the flag port (restart uses it to
// continue on the live port).
func (s *StartCmdKong) resolveOptions(appConfig *appconfig.AppConfig, portOverride int) options.StartServerOptions {
	server := s.ServerFlagsKong
	if portOverride != 0 {
		server.Port = portOverride
	}
	return server.Resolve(appConfig, options.StartFlags{
		EnableOpenBrowser:    s.EnableOpenBrowser,
		EnableStyleTransform: s.EnableStyleTransform,
		Daemon:               s.Daemon,
		LogFile:              s.LogFile,
		StartTimeout:         s.StartTimeout,
		KeepWaiting:          s.Wait,
	})
}

func (s *StartCmdKong) Run(appManager *app.AppManager, source LaunchSource) error {
	if s.EnableShortcut {
		refreshShortcut(source)
	}

	opts := s.resolveOptions(appManager.AppConfig(), 0)
	return startServer(appManager, opts, source)
}

// StopCmdKong is the Kong version of stop command
type StopCmdKong struct{}

func (s *StopCmdKong) Run(appManager *app.AppManager) error {
	return doStopServer(appManager)
}

// StopRunningServer stops the server holding configDir's single-instance lock
// (CLI, npx or GUI), exactly as `stop` does — a no-op if none is running. It
// reads only the lock file, never the database, so a launcher that wants to
// take over (the GUI's "stop it and restart as app") can use it before building
// AppConfig.
func StopRunningServer(configDir string) error {
	fileLock := lock.NewFileLock(configDir)
	if !fileLock.IsLocked() {
		return nil
	}
	return stopServerWithFileLock(fileLock)
}

// StatusCmdKong is the Kong version of status command
type StatusCmdKong struct{}

func (s *StatusCmdKong) Run(appManager *app.AppManager) error {
	return runStatusCmd(appManager)
}

// RestartCmdKong is the Kong version of restart command
type RestartCmdKong struct {
	StartCmdKong
	// Kept as a hidden no-op: `restart` no longer asks for confirmation (the
	// verb itself is the intent), but the npx entrypoint, the Docker pm2
	// wrapper and user scripts still pass -y.
	Yes bool `kong:"flag,name='yes',short='y',hidden"`
}

func (r *RestartCmdKong) Run(appManager *app.AppManager, source LaunchSource) error {
	if r.EnableShortcut {
		refreshShortcut(source)
	}

	appConfig := appManager.AppConfig()
	fileLock := lock.NewFileLock(appConfig.ConfigDir())
	wasRunning := fileLock.IsLocked()

	// Read the live port once, BEFORE stopping — stopping removes the runtime
	// port file.
	runningPort := 0
	if wasRunning {
		runningPort = appManager.GetRuntimeServerPort()
	}

	// Typing `restart` already expresses the intent, so there is no second
	// confirmation — the command stops the running server (interrupting any
	// in-flight AI requests) and starts it again.
	//
	// A real restart continues on the port the server is actually running on,
	// not the config default. That port may have come from `--port` at start
	// time and is intentionally never persisted, so without this a bare
	// `restart` would silently relocate the server and break clients (cc /
	// profile / an open web UI) pointed at the live port. An explicit `--port`
	// still wins.
	restartPort := r.Port
	preservedPort := restartPort == 0 && wasRunning
	if preservedPort {
		restartPort = runningPort
	}

	if wasRunning {
		fmt.Println("Stopping current server...")
		if err := stopServerWithFileLock(fileLock); err != nil {
			return fmt.Errorf("failed to stop the running server; it may still be serving — %w", err)
		}
		fmt.Println("Server stopped successfully")
	} else {
		fmt.Println("Server was not running, starting it...")
	}

	// Make the preserved port and how to override it visible, so the "sticky"
	// port is never invisible state (see .design/runtime-port-file.md).
	if preservedPort {
		fmt.Printf("Continuing on the running port %d (pass --port to change it; run 'stop' then 'start' for the default).\n", restartPort)
	}

	opts := r.resolveOptions(appManager.AppConfig(), restartPort)
	err := startServer(appManager, opts, source)
	if err != nil && wasRunning {
		// The old server is already gone, so there is nothing to roll back to;
		// say so plainly instead of leaving the user thinking something is up.
		return fmt.Errorf("the previous server was stopped, but the new one failed to start — no server is running now. Fix the cause and run 'tingly-box start': %w", err)
	}
	return err
}

// OpenCmdKong opens the web UI
type OpenCmdKong struct {
	// Embed StartCmdKong to share server flags
	StartCmdKong
}

func (o *OpenCmdKong) Run(appManager *app.AppManager, source LaunchSource) error {
	fileLock := lock.NewFileLock(appManager.ConfigDir())

	if fileLock.IsLocked() {
		// The server is up: everything needed to open it (live port, user
		// token) is in the runtime files and config.json, so stay out of
		// the database the server is using.
		port := appManager.GetRuntimeServerPort()
		host := o.Host
		if host == "" {
			host = "localhost"
		}
		resolvedHost := network.ResolveHost(host)

		webUIURL := fmt.Sprintf("http://%s:%d/", resolvedHost, port)
		if token := appconfig.UserTokenFromFile(appManager.ConfigDir()); token != "" {
			webUIURL = fmt.Sprintf("http://%s:%d/login/%s", resolvedHost, port, token)
		}

		fmt.Printf("Opening web UI: %s\n", webUIURL)
		return openBrowserURL(webUIURL)
	}

	fmt.Println("Server is not running, starting it...")
	opts := o.resolveOptions(appManager.AppConfig(), 0)
	return startServer(appManager, opts, source)
}

// VersionCmdKong is the Kong version of version command.
//
// Run takes no *app.AppManager on purpose: printing build metadata must not
// touch the config directory, let alone the database. Docker's HEALTHCHECK
// used to run this every 30s, and before AppManager became lazy that was a
// second SQLite writer next to the server (#1912).
type VersionCmdKong struct{}

func (v *VersionCmdKong) Run() error {
	fmt.Printf("Tingly Box CLI\n")
	fmt.Printf("Version:    %s\n", BuildVersion)
	fmt.Printf("Git Commit: %s\n", BuildGitCommit)
	fmt.Printf("Build Time: %s\n", BuildBuildTime)
	fmt.Printf("Go Version: %s\n", BuildGoVersion)
	fmt.Printf("Platform:   %s\n", BuildPlatform)
	return nil
}

// SwaggerCmdKong generates OpenAPI schema
//
// It is a pure generator: it never asks appManager for the config, so it
// reads no ~/.tingly-box, opens no database, runs no migrations and starts
// no bots or listeners (see server.GenerateOpenAPI). The only file it writes
// is the output.
type SwaggerCmdKong struct {
	Output string `kong:"flag,name='output',short='o',help='Output file path'"`
	Stdout bool   `kong:"flag,name='stdout',help='Write to stdout'"`
	DryRun bool   `kong:"flag,name='dry-run',help='Generate the schema and report what would be written, without writing it'"`
}

func (s *SwaggerCmdKong) Run() error {
	return runSwagger(s.Output, s.Stdout, s.DryRun, os.Stdout, os.Stderr)
}

// Build information set by cli/tingly-box/main_kong.go at startup.
var (
	BuildVersion   = "dev"
	BuildGitCommit = "unknown"
	BuildBuildTime = "unknown"
	BuildGoVersion = "unknown"
	BuildPlatform  = "unknown"
)

// newKongShimCmd builds a cobra.Command whose only purpose is to satisfy
// options.ResolveStartOptions, which probes cmd.Flags().Changed("debug") to
// give an explicit --debug priority over the config file value. Kong has
// already done flag parsing; we register --debug here and Set it iff the
// caller passed it, so Changed() returns the right answer.
func newKongShimCmd(debugSet bool) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.Flags().Bool("debug", false, "")
	if debugSet {
		_ = cmd.Flags().Set("debug", "true")
	}
	return cmd
}

// runStatusCmd extracts status logic
func runStatusCmd(appManager *app.AppManager) error {
	providers := usecase.NewProviderUseCase(appManager.GetGlobalConfig()).List().Providers
	appConfig := appManager.AppConfig()
	fileLock := lock.NewFileLock(appConfig.ConfigDir())
	serverRunning := fileLock.IsLocked()
	globalConfig := appManager.GetGlobalConfig()

	fmt.Println("=== Tingly Box Status ===")
	fmt.Printf("Server Status: ")
	if serverRunning {
		fmt.Printf("Running\n")
		port := appManager.GetRuntimeServerPort()
		fmt.Printf("Port: %d\n", port)
		fmt.Printf("OpenAI Style API Endpoint: http://localhost:%d/tingly/openai/v1/chat/completions\n", port)
		fmt.Printf("Anthropic Style API Endpoint: http://localhost:%d/tingly/anthropic/v1/messages\n", port)
		if globalConfig.HasUserToken() {
			fmt.Printf("Web UI: http://localhost:%d/login/%s\n", port, globalConfig.GetUserToken())
		} else {
			fmt.Printf("Web UI: http://localhost:%d/\n", port)
		}
	} else {
		fmt.Printf("Stopped\n")
	}

	fmt.Printf("\nAuthentication:\n")
	if globalConfig.HasModelToken() {
		fmt.Printf("  Model API Key: Configured (sk-tingly- format)\n")
	} else {
		fmt.Printf("  Model API Key: Not configured (will auto-generate on start)\n")
	}

	fmt.Printf("\nConfigured Providers: %d\n", len(providers))
	if len(providers) > 0 {
		fmt.Println("Providers:")
		for _, provider := range providers {
			status := "Disabled"
			if provider.Enabled {
				status = "Enabled"
			}
			fmt.Printf("  - %s (%s) [%s]: %s\n", provider.Name, provider.APIBase, provider.APIStyle, status)
		}
	}

	cfg := appConfig.GetGlobalConfig()
	rules := cfg.Rules
	fmt.Printf("\nConfigured Rules: %d\n", len(rules))
	if len(rules) > 0 {
		fmt.Println("Rules:")
		for _, rule := range rules {
			status := "Inactive"
			if rule.Active {
				status = "Active"
			}
			serviceCount := len(rule.GetServices())
			fmt.Printf("  - %s -> %s: %s (%d services)\n", rule.RequestModel, rule.ResponseModel, status, serviceCount)
		}
	}

	return nil
}

// runSwagger generates the OpenAPI schema and writes it to stdout or output
// (default openapi.json). With dryRun it only reports what it would write.
func runSwagger(output string, stdout, dryRun bool, out, errOut io.Writer) error {
	spec, err := server.GenerateOpenAPI()
	if err != nil {
		logrus.WithError(err).Error("swagger: failed to generate OpenAPI schema")
		return fmt.Errorf("failed to generate OpenAPI schema: %w", err)
	}

	if stdout {
		if dryRun {
			fmt.Fprintf(errOut, "Dry run: would write %d bytes of OpenAPI schema to stdout\n", len(spec))
			return nil
		}
		fmt.Fprintln(out, spec)
		return nil
	}
	if output == "" {
		output = "openapi.json"
	}
	if dryRun {
		fmt.Fprintf(errOut, "Dry run: would write %d bytes of OpenAPI schema to %s\n", len(spec), output)
		return nil
	}
	if err := os.WriteFile(output, []byte(spec), 0644); err != nil {
		logrus.WithError(err).WithField("output", output).Error("swagger: failed to write OpenAPI schema")
		return fmt.Errorf("failed to write to file %s: %w", output, err)
	}
	fmt.Fprintf(errOut, "OpenAPI schema written to: %s\n", output)
	return nil
}

// ============== Business Logic Functions ==============

const (
	// URL templates for displaying to users
	webUITpl      = "http://localhost:%d/"
	webUILoginTpl = "http://localhost:%d/login/%s"
)

// instanceTokenEnv carries the readiness instance token from a daemon parent
// to its re-exec'd child. The child echoes it on its health endpoint, and the
// parent requires it back, so a restart cannot mistake a still-dying old
// server on the same port for the new one.
const instanceTokenEnv = "_TINGLY_BOX_INSTANCE_TOKEN"

// Bounds for stopping a running server. The graceful phase gives the server
// time to close its listener (and MCP sources) after SIGTERM; the force phase
// is the last resort before stop reports that the process would not die.
// Variables, not constants, so tests can shorten them.
var (
	stopGracePeriod = 10 * time.Second
	stopForcePeriod = 5 * time.Second
)

const stopPollInterval = 150 * time.Millisecond

// waitLockReleased polls until the single-instance lock is released or the
// timeout elapses. The OS releases a flock when the holder dies, so this is
// also the process-exited signal.
func waitLockReleased(fileLock *lock.FileLock, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !fileLock.IsLocked() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(stopPollInterval)
	}
}

// finishStop cleans up a server's runtime files and, when the port is known,
// waits for the socket to be released so an immediate restart can re-bind
// without a race.
func finishStop(fileLock *lock.FileLock, port int) error {
	_ = fileLock.RemoveRuntimeFiles()
	if port > 0 {
		if err := network.WaitForPortAvailable(port, 3*time.Second); err != nil {
			return fmt.Errorf("server stopped but port %d is still not available: %w", port, err)
		}
	}
	return nil
}

// serverProcessForStop resolves the running server for stopping: the PID and
// port recorded by the lock and a process handle. done is true when nothing is
// running (stale runtime files already cleaned); err is set when the server is
// running but cannot be signalled. Shared by the per-OS stop implementations,
// which differ only in the signal sequence.
func serverProcessForStop(fileLock *lock.FileLock) (pid, port int, process *os.Process, done bool, err error) {
	if !fileLock.IsLocked() {
		_ = fileLock.RemoveRuntimeFiles()
		return 0, 0, nil, true, nil
	}
	pid, err = fileLock.GetPID()
	if err != nil {
		return 0, 0, nil, false, fmt.Errorf("server holds the lock but its PID is unreadable (%v); stop it manually", err)
	}
	// Read the live port before stopping; stopping removes the port file.
	port, _ = fileLock.ReadPort()
	process, err = os.FindProcess(pid)
	if err != nil {
		return 0, 0, nil, false, fmt.Errorf("failed to find server process %d: %w", pid, err)
	}
	return pid, port, process, false, nil
}

// BannerConfig holds configuration for banner display
type BannerConfig struct {
	Port         int
	Host         string
	EnableUI     bool
	GlobalConfig *serverconfig.Config
	IsDaemon     bool
}

// printBanner prints the server access banner
func printBanner(cfg BannerConfig) {
	if !cfg.EnableUI {
		resolvedHost := network.ResolveHost(cfg.Host)
		fmt.Printf("API endpoint: http://%s:%d/v1/chat/completions\n", resolvedHost, cfg.Port)
		return
	}

	var (
		primary   = lipgloss.Color("#3B82F6")
		success   = lipgloss.Color("#06B6D4")
		muted     = lipgloss.Color("#64748B")
		highlight = lipgloss.Color("#60A5FA")
	)

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(primary)
	versionStyle := lipgloss.NewStyle().Foreground(muted)
	labelStyle := lipgloss.NewStyle().Foreground(muted)
	urlStyle := lipgloss.NewStyle().Foreground(success)
	tokenStyle := lipgloss.NewStyle().Foreground(highlight)
	hintStyle := lipgloss.NewStyle().Foreground(muted).Italic(true)

	webUI := fmt.Sprintf(webUITpl, cfg.Port)
	if cfg.GlobalConfig.HasUserToken() {
		webUI = fmt.Sprintf(webUILoginTpl, cfg.Port, cfg.GlobalConfig.GetUserToken())
	}

	// No box: a wide left accent bar keeps the block recognisable without
	// breaking when the (long) login URL is wider than the terminal.
	bar := lipgloss.NewStyle().Foreground(primary).Render("\u2588\u2588\u2588") + "  "

	rows := []string{
		titleStyle.Render("Tingly-Box") + "  " + versionStyle.Render(formatVersion(BuildVersion)),
		labelStyle.Render("WebUI   ") + urlStyle.Render(webUI),
	}
	if cfg.GlobalConfig.HasUserToken() {
		rows = append(rows, labelStyle.Render("Token   ")+tokenStyle.Render(cfg.GlobalConfig.GetUserToken()))
	}
	rows = append(rows, hintStyle.Render("Open the WebUI to get started"))

	// lipgloss v2 always emits full-colour ANSI; its Println downsamples it to
	// the terminal's colour profile and strips it when stdout is not a TTY.
	fmt.Println()
	for _, row := range rows {
		lipgloss.Println(bar + row)
	}

	if cfg.IsDaemon {
		fmt.Println("Server is running in background. Use 'tingly-box stop' / 'tb stop' to stop.")
	}
}

// formatVersion renders a build version for display: a bare release number
// ("1.4.2") gets a "v" prefix; anything else ("dev", "v1.4.2") is shown as-is.
func formatVersion(v string) string {
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

// openBrowserURL opens the given URL in the default browser
func openBrowserURL(url string) error {
	return browser.OpenURL(url)
}

// resolveStartOptions is implemented in platform-specific files:
// - server_windows.go for Windows (uses process.Kill())
// - server_unix.go for Unix-like systems (uses SIGTERM/SIGKILL)

func doStopServer(appManager *app.AppManager) error {
	// Lock file only: stopping must not open the database the server is
	// about to close.
	fileLock := lock.NewFileLock(appManager.ConfigDir())

	if !fileLock.IsLocked() {
		fmt.Println("Server is not running")
		return nil
	}

	fmt.Println("Stopping server...")
	if err := stopServerWithFileLock(fileLock); err != nil {
		return fmt.Errorf("failed to stop server: %w", err)
	}

	fmt.Println("Server stopped successfully")
	return nil
}

func waitForStartPort(port int) error {
	if network.IsPortAvailable(port) {
		return nil
	}
	fmt.Printf("Port %d is busy, waiting up to 3s for it to be released...\n", port)
	if err := network.WaitForPortAvailable(port, 3*time.Second); err != nil {
		return fmt.Errorf("cannot start on port %d: it is already in use by another process (stop it, or choose another port with --port): %w", port, err)
	}
	return nil
}

// startServer handles the server starting logic
func startServer(appManager *app.AppManager, opts options.StartServerOptions, source LaunchSource) error {
	return startServerWithHook(appManager, opts, source)
}

// startServerWithHook handles the server starting logic with optional setup hooks.
func startServerWithHook(appManager *app.AppManager, opts options.StartServerOptions, source LaunchSource, hooks ...func(*app.ServerManager) error) (retErr error) {
	appConfig := appManager.AppConfig()

	// Set logrus level based on debug flag
	if opts.EnableDebug {
		appConfig.SetDebug(true)
		logrus.SetLevel(logrus.DebugLevel)
		logrus.Info("Debug mode enabled - detailed logging will be shown")
	} else {
		logrus.SetLevel(logrus.InfoLevel)
	}

	// Determine log file path - always use log file with rotation
	logFile := opts.LogFile
	if logFile == "" {
		// Default to config directory
		logFile = appConfig.ConfigDir() + "/log/tingly-box.log"
	}

	// Create multi-mode logger (text + JSON)
	multiLoggerCfg := obs.DefaultMultiLoggerConfig(appConfig.ConfigDir())
	multiLoggerCfg.TextLogPath = logFile
	multiLogger, err := obs.NewMultiLogger(multiLoggerCfg)
	if err != nil {
		return fmt.Errorf("failed to initialize multi-mode logger: %w", err)
	}

	// Sync multiLogger level with logrus level based on debug flag
	if opts.EnableDebug {
		multiLogger.SetLevel(logrus.DebugLevel)
	}

	// Set up logrus to write to both stdout and file with rotation
	if opts.Daemon {
		// In daemon mode, only write to file
		logrus.SetOutput(multiLogger)
	} else {
		// In non-daemon mode, write to both stdout and file
		multiWriter := io.MultiWriter(os.Stdout, multiLogger)
		logrus.SetOutput(multiWriter)
	}

	// Add hook for JSON logging
	logrus.AddHook(obs.NewMultiLoggerHook(multiLogger, nil))

	logrus.Infof("Logging to file: %s (with rotation)", logFile)
	logrus.Infof("JSON logging to: %s (for frontend/API)", multiLoggerCfg.JSONLogPath)

	// A daemon child has no terminal (stderr is /dev/null), so the log file is
	// the only place its startup failure can be read — and the launching
	// parent points the user there.
	if opts.Daemon && daemon.IsDaemonProcess() {
		defer func() {
			if retErr != nil {
				logrus.Errorf("Server failed to start: %v", retErr)
			}
		}()
	}

	// ResolveStartOptions already applied the port. Avoid saving the entire
	// config again when the resolved value is already in effect.
	port := opts.Port
	if port == 0 {
		port = appConfig.GetServerPort()
	} else if port != appConfig.GetServerPort() {
		appConfig.SetServerPort(port)
	}

	// Create file lock
	fileLock := lock.NewFileLock(appConfig.ConfigDir())

	// Already running (checked BEFORE the port check): `start` never restarts
	// a running server — that would interrupt in-flight AI requests. All it
	// does is show access info and hint at `restart` on a version mismatch.
	if fileLock.IsLocked() {
		runningPort := appManager.GetRuntimeServerPort()
		runningVersion, _ := fileLock.ReadVersion() // "" = unknown (pre-version-file server)

		versionNote := " (version unknown)"
		if runningVersion != "" {
			versionNote = fmt.Sprintf(" (%s)", formatVersion(runningVersion))
		}
		fmt.Printf("Server is already running on port %d%s\n", runningPort, versionNote)
		// The lock is held from before the listener is up, so "running" alone
		// does not mean the URL works: confirm it before showing it. No token
		// here — we did not start this instance; any healthy tingly-box will do.
		return startWait{
			ProbeURL:    readiness.ProbeURL(opts.Host, runningPort),
			Timeout:     opts.StartTimeout,
			KeepWaiting: opts.KeepWaiting,
			LogPath:     logFile,
		}.confirm(func() {
			printBanner(BannerConfig{
				Port:         runningPort,
				Host:         opts.Host,
				EnableUI:     opts.EnableUI,
				GlobalConfig: appConfig.GetGlobalConfig(),
				IsDaemon:     false,
			})
			if runningVersion != "" && runningVersion != BuildVersion {
				fmt.Printf("This launcher is %s — run 'tingly-box restart' / 'tb restart' to switch the running server to it.\n", formatVersion(BuildVersion))
			} else {
				fmt.Println("Use 'tingly-box restart' / 'tb restart' to restart the server")
			}
			fmt.Println("Use 'tingly-box stop' / 'tb stop' to stop it")
		})
	}

	// Readiness identity: a background launcher generates a fresh token for the
	// child it is about to spawn (via the environment); a server process (the
	// re-exec'd daemon child or a foreground run) adopts the token it was
	// given, or makes its own for a direct foreground start.
	instanceToken := os.Getenv(instanceTokenEnv)
	daemonLauncher := opts.Daemon && !daemon.IsDaemonProcess()
	if daemonLauncher || instanceToken == "" {
		instanceToken = readiness.NewInstanceToken()
	}

	// Even with the lock free, the previous listener may still be closing.
	// finishStop cannot wait for it if the runtime port file was missing.
	probeStart := time.Now()
	if err := waitForStartPort(port); err != nil {
		return err
	}
	logrus.Debugf("Port %d probe took %s", port, time.Since(probeStart))

	// Background launch: this process only spawns the detached server and
	// waits for it. It deliberately holds no lock — the child takes the
	// single-instance lock itself — and prints access info only once the
	// child answers its health endpoint (or reports why it did not).
	if daemonLauncher {
		return launchDaemon(opts, port, logFile, appConfig, instanceToken)
	}

	// Acquire lock before starting server
	lockStart := time.Now()
	if err := fileLock.TryLock(); err != nil {
		return fmt.Errorf("failed to acquire lock: %w", err)
	}
	logrus.Debugf("Server lock acquisition took %s", time.Since(lockStart))
	fmt.Printf("Lock acquired: %s\n", fileLock.GetLockFilePath())

	// Record the actual listening port next to the PID lock so other CLI
	// processes (cc/profile/log/status/open) can discover it — the port is
	// intentionally not persisted in the config file. The lock owns this
	// runtime artifact and removes it on Unlock, so no per-exit-path cleanup
	// is needed here.
	if err := fileLock.WritePort(port); err != nil {
		logrus.Warnf("Failed to record server port: %v", err)
	}
	// And the listen host, so a CLI apply points clients at this server's
	// address (config.LocalBaseURLFor), not just its port.
	if err := fileLock.WriteHost(opts.Host); err != nil {
		logrus.Warnf("Failed to record server host: %v", err)
	}

	// Record the running version alongside the port, so a later launcher
	// (bare `tingly-box`, `start`) can tell whether this server already
	// matches its own version and skip a needless, request-killing restart.
	if err := fileLock.WriteVersion(BuildVersion); err != nil {
		logrus.Warnf("Failed to record server version: %v", err)
	}

	serverManager := app.NewServerManager(
		appConfig,
		server.WithDebug(opts.EnableDebug),
		server.WithUI(opts.EnableUI),
		server.WithOpenBrowser(opts.EnableOpenBrowser),
		server.WithHost(opts.Host),
		server.WithRecordDir(opts.RecordDir),
		server.WithProjectsDir(opts.ProjectsDir),
		server.WithMultiLogger(multiLogger),
		server.WithLaunchSource(string(source)),
		server.WithInstanceToken(instanceToken),
	)

	for _, hook := range hooks {
		if hook == nil {
			continue
		}
		if err := hook(serverManager); err != nil {
			fileLock.Unlock()
			return err
		}
	}

	// Setup signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	if opts.Daemon {
		// Daemon child: no terminal to print to.
		logrus.Infof("Server running in background (daemon mode) on port %d", port)
	} else {
		fmt.Printf("Server starting on port %d...\n", port)
	}

	// Start server in goroutine to keep it non-blocking
	serverErr := make(chan error, 1)
	startFailed := make(chan error, 1) // same result, for the readiness wait
	go func() {
		err := serverManager.Start()
		startFailed <- err
		serverErr <- err
	}()

	// stopAndUnlock stops the server — including its HTTP listener — BEFORE
	// releasing the lock/port file. IsLocked()/GetRuntimeServerPort() are how
	// other CLI invocations (notably `restart`, which reuses this port) tell
	// whether the server is actually still holding the port; releasing the
	// lock first made them report "stopped" while the old listener was still
	// bound, racing `restart`'s immediate re-bind attempt.
	stopAndUnlock := func() error {
		stopErr := serverManager.Stop()
		fileLock.Unlock()
		return stopErr
	}

	// Foreground: the banner (URL, token) waits until the server really
	// answers; the background child has nobody to tell, and its parent does
	// the confirming.
	var ready chan error
	if !opts.Daemon {
		ready = make(chan error, 1)
		go func() {
			ready <- startWait{
				ProbeURL:    readiness.ProbeURL(opts.Host, port),
				Token:       instanceToken,
				Exited:      startFailed,
				Timeout:     opts.StartTimeout,
				KeepWaiting: opts.KeepWaiting,
				LogPath:     logFile,
			}.confirm(func() {
				printBanner(BannerConfig{
					Port:         port,
					Host:         opts.Host,
					EnableUI:     opts.EnableUI,
					GlobalConfig: appConfig.GetGlobalConfig(),
					IsDaemon:     false,
				})
			})
		}()
	}

	// Wait for either server error, shutdown signal, or web UI stop request
	for {
		select {
		case err := <-ready:
			if err != nil {
				_ = stopAndUnlock()
				return fmt.Errorf("server failed to start: %w", err)
			}
			ready = nil
		case err := <-serverErr:
			// Release lock on error (also removes the runtime port file)
			fileLock.Unlock()
			return fmt.Errorf("server stopped unexpectedly: %w", err)
		case <-sigChan:
			fmt.Println("\nReceived shutdown signal, stopping server...")
			return stopAndUnlock()
		case <-server.GetShutdownChannel():
			fmt.Println("\nReceived stop request from web UI, stopping server...")
			return stopAndUnlock()
		}
	}
}

// launchDaemon starts the detached background server and returns only once it
// is reachable. The access info is printed here, after the health endpoint
// answers, so `start` never shows a URL that cannot be opened yet; if the
// child dies or never comes up the error says so and points at the log, and
// the command exits non-zero instead.
//
// token is a fresh per-launch readiness token: the child echoes it on the
// health endpoint and this parent requires it back, so an older instance that
// is still shutting down on the same port can never be mistaken for the child.
func launchDaemon(opts options.StartServerOptions, port int, logFile string, appConfig *appconfig.AppConfig, token string) error {
	fmt.Printf("Starting server on port %d...\n", port)

	// Pin the resolved port so the re-exec'd child binds the same port instead
	// of re-resolving from its own args (which omit a preserved/config port
	// and would drift to the default).
	child, err := daemon.SpawnProcess(
		[]string{instanceTokenEnv + "=" + token},
		"--port", strconv.Itoa(port),
	)
	if err != nil {
		return fmt.Errorf("failed to daemonize: %w", err)
	}

	return startWait{
		ProbeURL:    readiness.ProbeURL(opts.Host, port),
		Token:       token,
		Exited:      child.Exited,
		Timeout:     opts.StartTimeout,
		KeepWaiting: opts.KeepWaiting,
		LogPath:     logFile,
		PID:         child.PID,
	}.confirm(func() {
		printBanner(BannerConfig{
			Port:         port,
			Host:         opts.Host,
			EnableUI:     opts.EnableUI,
			GlobalConfig: appConfig.GetGlobalConfig(),
			IsDaemon:     true,
		})
	})
}
