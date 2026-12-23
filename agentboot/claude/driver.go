package claude

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// Driver implements agentboot.AgentDriver for Claude Code CLI.
// It is responsible for binary discovery, CLI argument construction,
// and environment preparation. It does NOT communicate with the running process.
type Driver struct {
	mu             sync.RWMutex
	config         Config
	skipPerms      bool
	cliPath        string
	discovery      *CLIDiscovery
	forceAvailable bool
	// flags caches which flags each binary's --help lists (see listsFlag).
	flags sync.Map // flagKey -> bool
}

// NewDriver creates a new Claude Driver.
func NewDriver(config Config) *Driver {
	cliPath := strings.TrimSpace(config.CLIPath)
	if cliPath == "" {
		cliPath = "claude"
	}
	discovery := NewCLIDiscovery()
	discovery.SetPreference(config.UseBundled, config.UseGlobal)
	return &Driver{
		config:    config,
		cliPath:   cliPath,
		discovery: discovery,
	}
}

// Type returns the agent type.
func (d *Driver) Type() agentboot.AgentType {
	return agentboot.AgentTypeClaude
}

// SetForceAvailable bypasses binary-presence checks. Tests inject a
// process.Factory that does not spawn the real claude binary; in that case
// IsAvailable should return true regardless of what's on disk.
func (d *Driver) SetForceAvailable(v bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.forceAvailable = v
}

// IsAvailable checks whether the Claude Code CLI binary is present and usable.
func (d *Driver) IsAvailable() bool {
	d.mu.RLock()
	if d.forceAvailable {
		d.mu.RUnlock()
		return true
	}
	discovery := d.discovery
	cliPath := d.cliPath
	d.mu.RUnlock()

	if cliPath != "" && cliPath != "claude" && cliPath != "anthropic" {
		_, err := discovery.ValidateClaudeCodeCLI(context.Background(), cliPath)
		return err == nil
	}

	variant, err := discovery.FindClaudeCLI(context.Background())
	if err != nil {
		return false
	}

	d.mu.Lock()
	d.cliPath = variant.Path
	d.mu.Unlock()
	return true
}

// SetSkipPermissions enables or disables the --dangerously-skip-permissions flag.
func (d *Driver) SetSkipPermissions(enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.skipPerms = enabled
}

// SetCLIPath overrides the path to the Claude CLI binary.
func (d *Driver) SetCLIPath(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if strings.TrimSpace(path) != "" {
		d.cliPath = path
	}
}

// Prepare builds a LaunchSpec for the given prompt and execution options.
func (d *Driver) Prepare(ctx context.Context, prompt string, opts agentboot.ExecutionOptions) (*process.LaunchSpec, error) {
	d.mu.RLock()
	config := d.config
	skipPerms := d.skipPerms
	d.mu.RUnlock()

	format := opts.OutputFormat
	if format == "" {
		format = agentboot.OutputFormatStreamJSON
	}

	args, err := d.buildArgs(format, prompt, opts, config, skipPerms)
	if err != nil {
		return nil, err
	}

	binary, err := d.resolveBinary(ctx)
	if err != nil {
		return nil, err
	}
	if opts.PromptSuggestions && format == agentboot.OutputFormatStreamJSON && d.listsFlag(ctx, binary, flagPromptSuggestions) {
		args = append(args, flagPromptSuggestions)
	}

	logrus.Infof("claude code cmd: %s %s", binary, strings.Join(args, " "))

	command := append([]string{binary}, args...)

	// Build environment
	cleanEnv, envErr := d.discovery.GetCleanEnv(ctx)
	if envErr != nil {
		logrus.Debugf("Failed to get clean env: %v", envErr)
		cleanEnv = os.Environ()
	}
	env := cleanEnv
	if opts.Entrypoint != "" {
		env = MergeEnv(env, []string{FormatEnv(EnvClaudeEntrypoint, opts.Entrypoint)})
	}
	if len(config.CustomEnv) > 0 {
		env = MergeEnv(env, config.CustomEnv)
	}
	// Per-execution env overrides (e.g. gateway routing for remote control).
	if len(opts.Env) > 0 {
		env = MergeEnv(env, opts.Env)
	}
	if opts.EagerHostTools {
		// Claude Code defers MCP discovery behind ToolSearch unless told not to.
		env = MergeEnv(env, []string{FormatEnv(EnvEnableToolSearch, "false")})
	}
	if opts.ResumeInterruptedTurn {
		env = MergeEnv(env, []string{FormatEnv(EnvResumeInterruptedTurn, "1")})
	}
	if format == agentboot.OutputFormatStreamJSON {
		// The CLI's own state reports, compared with ours (agent_state.go).
		env = MergeEnv(env, []string{FormatEnv(envEmitSessionStateEvents, "1")})
	}

	// Build the initial prompt channel (stream-json mode injects a user message into stdin)
	var initialInput <-chan any
	if format == agentboot.OutputFormatStreamJSON {
		builder := NewStreamPromptBuilder()
		if prompt == "" {
			// Recovery launch (ResumeInterruptedTurn): we inject no message
			// of our own — the CLI replays the interrupted turn from its
			// transcript. Stdin must stay open: an immediate EOF would end
			// a --print stream-json process before it recovers anything.
			// The runner's own shutdown path closes stdin when the turn
			// (or the session) ends.
			initialInput = make(chan any)
		} else {
			builder.AddUserMessage(prompt)
			ch := builder.Close()
			// Convert chan map[string]any to chan any
			anyC := make(chan any, 100)
			go func() {
				defer close(anyC)
				for m := range ch {
					anyC <- m
				}
			}()
			initialInput = anyC
		}
	}

	// Resolve working directory
	workDir := ""
	if strings.TrimSpace(opts.ProjectPath) != "" {
		if stat, err := os.Stat(opts.ProjectPath); err != nil {
			return nil, fmt.Errorf("invalid project path: %w", err)
		} else if !stat.IsDir() {
			return nil, os.ErrInvalid
		}
		workDir = opts.ProjectPath
	}

	return &process.LaunchSpec{
		Command:      command,
		Env:          env,
		WorkDir:      workDir,
		InitialInput: initialInput,
		Stderr:       opts.Stderr,
	}, nil
}

// resolveBinary returns the path to the Claude CLI binary, using discovery.
func (d *Driver) resolveBinary(ctx context.Context) (string, error) {
	d.mu.RLock()
	cliPath := d.cliPath
	discovery := d.discovery
	forceAvailable := d.forceAvailable
	d.mu.RUnlock()

	if cliPath != "" && cliPath != "claude" && cliPath != "anthropic" {
		if forceAvailable {
			return cliPath, nil
		}
		if _, err := discovery.ValidateClaudeCodeCLI(ctx, cliPath); err != nil {
			return "", fmt.Errorf("invalid Claude Code CLI path %q: %w", cliPath, err)
		}
		return cliPath, nil
	}

	variant, err := discovery.FindClaudeCLI(ctx)
	if err != nil {
		return "", fmt.Errorf("claude CLI not found: %w", err)
	}

	d.mu.Lock()
	d.cliPath = variant.Path
	d.mu.Unlock()

	return variant.Path, nil
}

// buildArgs constructs the CLI arguments for a Claude execution.
func (d *Driver) buildArgs(
	format agentboot.OutputFormat,
	prompt string,
	opts agentboot.ExecutionOptions,
	config Config,
	skipPerms bool,
) ([]string, error) {
	commonOpts := CommonOptions{
		Model:                opts.Model,
		FallbackModel:        opts.FallbackModel,
		Effort:               opts.Effort,
		MaxTurns:             opts.MaxTurns,
		CustomSystemPrompt:   opts.CustomSystemPrompt,
		AppendSystemPrompt:   opts.AppendSystemPrompt,
		Tools:                opts.Tools,
		SettingSources:       opts.SettingSources,
		AllowedTools:         allowedTools(opts),
		DisallowedTools:      disallowedTools(opts),
		MCPServers:           opts.MCPServers,
		MCPConfigPath:        opts.MCPConfigPath,
		StrictMcpConfig:      opts.StrictMcpConfig,
		PermissionMode:       opts.PermissionMode,
		SettingsPath:         opts.SettingsPath,
		AddDirs:              opts.AddDirs,
		PermissionPromptTool: opts.PermissionPromptTool,

		AdditionalMCPConfigPaths: opts.AdditionalMCPConfigPaths,
	}

	withOutputStyle(&commonOpts, opts.OutputStyle)

	// Auto-enable stdio permission protocol for stream-json mode.
	if format == agentboot.OutputFormatStreamJSON && commonOpts.PermissionPromptTool == "" {
		commonOpts.PermissionPromptTool = "stdio"
	}

	// When the stdio prompter is attached, AskUserQuestion must carry an ask
	// rule or the CLI answers the question itself (see ensureInteractiveAskRules).
	// The merge covers whichever settings source is active — per-run opts or
	// config — and the merged document replaces both so exactly one --settings
	// reaches the CLI.
	if commonOpts.PermissionPromptTool == "stdio" {
		base := commonOpts.SettingsPath
		if base == "" {
			base = config.SettingsPath
		}
		if merged := ensureInteractiveAskRules(base); merged != base {
			commonOpts.SettingsPath = merged
			config.SettingsPath = ""
		}
	}

	// Session/resume handling. A fork resumes its source and saves the copy
	// under its own id.
	fork := opts.ForkFrom != "" && opts.SessionID != ""
	if fork {
		commonOpts.Resume = opts.ForkFrom
	} else if opts.SessionID != "" {
		if opts.Resume || config.ContinueConversation {
			commonOpts.Resume = opts.SessionID
		}
	} else if config.ResumeSessionID != "" {
		commonOpts.Resume = config.ResumeSessionID
	}

	args := BuildCommonArgs(config, commonOpts)

	if fork {
		if opts.ForkAt != "" {
			args = append(args, "--resume-session-at", opts.ForkAt)
		}
		args = append(args, "--fork-session", "--session-id", opts.SessionID)
	} else if opts.SessionID != "" && !opts.Resume && !config.ContinueConversation {
		// Non-resume session ID.
		args = append(args, "--session-id", opts.SessionID)
	}

	// Format-specific flags.
	switch format {
	case agentboot.OutputFormatStreamJSON:
		args = append(args, "--output-format", "stream-json", "--verbose")
		if prompt != "" && commonOpts.PermissionPromptTool == "" {
			args = append(args, "--print", prompt)
		} else {
			args = append(args, "--print", "")
			// The CLI echoes each user message as it takes it up: the only
			// sign of when a message written into a running turn was read
			// (KindInputRead).
			args = append(args, "--input-format", "stream-json", "--replay-user-messages")
		}
	case agentboot.OutputFormatText:
		args = append(args, "--print", "--output-format", "text")
		if prompt != "" {
			args = append(args, prompt)
		}
	default:
		return nil, fmt.Errorf("invalid output format: %s", format)
	}

	// The CLI refuses --dangerously-skip-permissions outright when running as
	// root/sudo, so isRoot() drops the flag here — with no substitute. As of
	// this writing nothing calls SetSkipPermissions in product code, so this
	// is a no-op today; if a future caller wires skipPerms up under a root
	// deployment, add "--permission-prompts none" (or an equivalent) in this
	// branch instead of silently doing nothing.
	if skipPerms && !isRoot() {
		args = append(args, "--dangerously-skip-permissions")
	}

	return args, nil
}

func isRoot() bool {
	return os.Getuid() == 0
}

// withOutputStyle ends the session's system prompt with style: after a
// replaced prompt (--system-prompt) when there is one, else after what is
// appended to Claude Code's own. Claude Code's native outputStyle setting is
// not used: in 2.1.337 a native style reaches the model as a <system-reminder>
// user message rather than the system prompt, its built-in styles are written
// for coding sessions, and a custom one must be a file under the repository's
// or the user's .claude/output-styles (projects/.design/output-style.md).
func withOutputStyle(opts *CommonOptions, style string) {
	if style == "" {
		return
	}
	join := func(prompt string) string {
		if prompt == "" {
			return style
		}
		return prompt + "\n\n" + style
	}
	if opts.CustomSystemPrompt != "" {
		opts.CustomSystemPrompt = join(opts.CustomSystemPrompt)
		return
	}
	opts.AppendSystemPrompt = join(opts.AppendSystemPrompt)
}
