package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/internal/protocoltest"
)

// AgentCmd runs an agent CLI (claude, codex, opencode) end-to-end through the
// tingly-box gateway. Use --mock for a virtual upstream or --providers <file> for
// real providers; exactly one of the two modes must be selected.
type AgentCmd struct {
	Mock        bool          `kong:"name='mock',help='Virtual-model mode: run against an in-process mock upstream'"`
	Providers   string        `kong:"name='providers',aliases='config',help='Real-provider mode: path to the providers file (YAML); --config is a deprecated alias'"`
	Prompt      string        `kong:"name='prompt',help='Prompt to send (overrides positional arg and default)'"`
	Summary     string        `kong:"name='summary',default='harness-summary.csv',help='Path to CSV summary file (per-row results, written durably)'"`
	OutputDir   string        `kong:"name='output-dir',help='Directory for full output files (default: harness-output/)'"`
	Resume      bool          `kong:"name='resume',help='Resume — skip every (agent,entry) already recorded in the summary file'"`
	OnlyFailing bool          `kong:"name='only-failing',help='Only re-run (agent,entry) pairs whose latest summary row is FAIL/TIMEOUT. Real-provider mode only; mutually exclusive with --resume.'"`
	Filter      []string      `kong:"name='filter',sep=',',help='Only run providers whose name matches (case-insensitive, comma-separated). Real-provider mode only.'"`
	Timeout     time.Duration `kong:"name='timeout',short='t',default='2m',help='Per-entry timeout for the agent CLI invocation (e.g. 30s, 2m). 0 disables.'"`
	AgentType   string        `kong:"arg,optional,name='agent',help='Agent type: claude | codex | opencode | batch'"`
	Args        []string      `kong:"arg,optional,name='prompt-args',help='Optional positional prompt parts (joined with spaces)'"`
}

// Help returns the long usage for `harness agent --help`.
func (*AgentCmd) Help() string {
	return `Agent argument:

  claude | codex | opencode   Run a single agent
  batch                       Run every supported agent in sequence. Each agent
                              uses its own default prompt unless --prompt or a
                              positional prompt is provided. All agents run even
                              if one fails; the command exits non-zero if any
                              agent failed.

Two modes, selected by an explicit flag:

  --mock                 Virtual-model mode
    Spins up an in-process gateway wired to a virtual upstream (mock responses)
    and runs the real agent CLI against it. Exercises protocol translation and
    rule matching without touching any real upstream.

  --providers <file>     Real-provider mode (--config is a deprecated alias)
    Reads a list of real providers from a YAML providers file. For each provider
    and model combination, spins up an isolated gateway, registers the provider,
    binds the built-in rule (builtin:claude_code:cc / builtin:codex:default / builtin:opencode:default)
    to a Service pointing at that provider+model, and runs the agent CLI against
    the gateway. Reports pass/fail per entry.

Exactly one of --mock or --providers must be supplied.

Providers file format — YAML (.yaml/.yml):
  providers:
    - name: "my-provider"
      baseurl: "https://api.anthropic.com"
      apikey: "sk-ant-..."
      api_style: "anthropic"
      models:
        - "claude-3-5-sonnet-20241022"
        - "claude-3-5-opus-20241022"

Examples:
  # Virtual-model mode
  harness agent claude   --mock
  harness agent claude   --mock "What is 2+2?"
  harness agent opencode --mock "Hello, world!"
  harness agent batch    --mock

  # Real-provider mode
  harness agent claude --providers providers.yaml
  harness agent codex  --providers providers.yaml "What is 2+2?"
  harness agent batch  --providers providers.yaml

  # Resume an interrupted run (skips every (agent,entry) already in the CSV)
  harness agent batch --providers providers.yaml --resume

  # Run only specific entries by name (real-provider mode)
  harness agent claude --providers providers.yaml --filter acme,beta
  harness agent batch  --providers providers.yaml --filter acme

Persistence:
  Every run appends per-row results to harness-summary.csv in the working
  directory (override with --summary <file>). Full prompt and output are written
  to separate markdown files in harness-output/ (override with --output-dir <dir>).
  Rows are flushed immediately, so partial progress survives Ctrl-C / crashes.
  With --resume, any (agent,entry) pair already recorded in the summary file
  is skipped. Output IDs use UUIDs, so no ID state management is needed.

Timeouts:
  Each per-entry agent CLI invocation is capped by --timeout (default 2m). On
  timeout the child process is killed and the row is recorded with status
  TIMEOUT in the summary. Pass --timeout 0 to disable.

Generate a config template with: harness init-config`
}

// Run executes the agent subcommand.
func (a *AgentCmd) Run() (runErr error) {
	agentName := a.AgentType
	if agentName == "" {
		return fmt.Errorf("agent type is required (claude | codex | opencode | batch)")
	}
	if !strings.EqualFold(agentName, "batch") {
		agentName = string(parseAgentType(agentName))
		if agentName == "" {
			return fmt.Errorf("unknown agent: %q", a.AgentType)
		}
	}
	if a.Timeout < 0 {
		return fmt.Errorf("--timeout must be non-negative")
	}
	prompt := a.Prompt
	if prompt == "" && len(a.Args) > 0 {
		prompt = strings.Join(a.Args, " ")
	}

	switch {
	case a.Mock && a.Providers != "":
		return fmt.Errorf("--mock and --providers are mutually exclusive; pick exactly one")
	case !a.Mock && a.Providers == "":
		return fmt.Errorf("must specify a mode: --mock (virtual upstream) or --providers <file> (real providers)")
	}

	if a.OnlyFailing && a.Resume {
		return fmt.Errorf("--only-failing and --resume are mutually exclusive")
	}
	if a.OnlyFailing && a.Mock {
		fmt.Printf("⚠️  --only-failing is ignored in --mock mode (no named entries)\n\n")
	}

	if a.Timeout > 0 {
		fmt.Printf("⏱  Per-entry timeout: %s\n", a.Timeout)
	}

	var err error
	var skip map[resumeKey]struct{}
	if a.Resume {
		skip, err = loadResumeKeys(a.Summary)
		if err != nil {
			return err
		}
		fmt.Printf("⏭  Resume: skipping %d previously-recorded (agent,entry) rows\n", len(skip))
	}

	// --only-failing: re-run just the red items from the prior summary. Computed
	// here (not in runRealAgentTests) so the "no prior summary" error surfaces
	// before any work runs.
	var only map[resumeKey]struct{}
	if a.OnlyFailing && a.Providers != "" {
		only, err = loadFailedKeys(a.Summary)
		if err != nil {
			if errors.Is(err, errNoPriorSummary) {
				return fmt.Errorf("--only-failing: %w", err)
			}
			return err
		}
		if len(only) == 0 {
			fmt.Printf("✅ No FAIL/TIMEOUT rows in %s — nothing to re-run\n", a.Summary)
			return nil
		} else {
			fmt.Printf("🔁 Only-failing: re-running %d red (agent,entry) rows\n", len(only))
		}
	}
	// Open the writer only after validating resume/only-failing input.
	writer, err := openSummaryWriter(a.Summary, a.OutputDir)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, writer.Close()) }()
	fmt.Printf("📒 Summary: %s (per-row, append-on-write)\n", a.Summary)
	if a.OutputDir != "" {
		fmt.Printf("📁 Output: %s\n", a.OutputDir)
	} else {
		fmt.Printf("📁 Output: %s\n", DefaultOutputDir)
	}

	fmt.Println()

	opts := agentRunOpts{
		prompt:  prompt,
		timeout: a.Timeout,
		writer:  writer,
		skip:    skip,
		only:    only,
		filter:  a.Filter,
	}

	if strings.EqualFold(agentName, "batch") {
		return runBatchAgentTests(a.Mock, a.Providers, opts)
	}

	var results []*RealAgentTestResult
	if a.Providers != "" {
		results, runErr = runRealAgentTests(agentName, a.Providers, opts)
	} else {
		if len(a.Filter) > 0 {
			fmt.Printf("⚠️  --filter is ignored in --mock mode (no named entries)\n\n")
		}
		results, runErr = runVirtualAgentTest(agentName, opts)
	}
	if len(results) > 0 {
		printAgentSummary(results)
	}
	return runErr
}

// agentRunOpts is what every agent run path shares, so the runners take one
// value instead of a growing parameter list.
type agentRunOpts struct {
	prompt  string                 // CLI prompt override; empty = per-entry / agent default
	timeout time.Duration          // per-entry agent CLI timeout; 0 disables
	writer  *summaryWriter         // durable per-row summary; may be nil
	skip    map[resumeKey]struct{} // --resume: rows already recorded
	only    map[resumeKey]struct{} // --only-failing: the only rows to run (real mode)
	filter  []string               // --filter: provider names (real mode)
}

// Default test prompts for each profile type
var defaultPrompts = map[string]string{
	"claude":   "What is the capital of France?",
	"codex":    "What is 2+2?",
	"opencode": "Hello, world!",
}

// batchAgents is the ordered list of agents to run in batch mode.
var batchAgents = []string{"claude", "codex", "opencode"}

// parseAgentType converts a string to AgentType
func parseAgentType(s string) protocoltest.AgentType {
	switch strings.ToLower(s) {
	case "claude", "claude-code", "claudecode", "cc":
		return protocoltest.AgentTypeClaudeCode
	case "codex":
		return protocoltest.AgentTypeCodex
	case "opencode", "open-code", "oc":
		return protocoltest.AgentTypeOpenCode
	default:
		return ""
	}
}
