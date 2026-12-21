package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/tingly-dev/tingly-box/ai/oauth"
	"github.com/tingly-dev/tingly-box/internal/protocoltest"
)

// RealAgentTestResult holds the result of one real-model Agent run.
type RealAgentTestResult struct {
	EntryName    string
	Agent        string
	APIStyle     string
	Prompt       string
	Model        string // upstream model name (entry.Model in real mode, builtin RequestModel in mock mode)
	RequestModel string // gateway-facing rule RequestModel (tingly/cc, tingly-codex, tingly-opencode)
	BaseURL      string // upstream base URL (real mode); empty for mock mode
	Success      bool
	TimedOut     bool // true if the agent CLI was killed by the per-entry timeout
	Duration     time.Duration
	Output       string
	Error        string
	ExitCode     int
}

// missingFields returns the names of fields required to run a test that are missing or placeholder.
func missingFields(entry protocoltest.RealModelEntry) []string {
	var miss []string
	if strings.TrimSpace(entry.BaseURL) == "" {
		miss = append(miss, "baseurl")
	}
	// An oauth_token stands in for apikey.
	apiKey := strings.TrimSpace(entry.APIKey)
	token := strings.TrimSpace(entry.OAuthToken)
	switch {
	case token != "" && looksLikeUnexpandedEnvRef(token):
		miss = append(miss, "oauth_token")
	case token != "": // OAuth entry; no apikey needed
	case apiKey == "" || apiKey == "YOUR_API_KEY" || looksLikeUnexpandedEnvRef(apiKey):
		miss = append(miss, "apikey")
	}
	model := strings.TrimSpace(entry.Model)
	if model == "" || model == "MODEL_NAME" {
		miss = append(miss, "model")
	}
	// api_style is now required
	if strings.TrimSpace(entry.APIStyle) == "" {
		miss = append(miss, "api_style")
	}
	return miss
}

// looksLikeUnexpandedEnvRef reports whether s is a leftover ${VAR} or $VAR
// reference whose environment variable was unset at config-load time (the
// loader leaves such refs as-is). We treat these as missing so the entry is
// skipped rather than sent upstream with a literal "${...}" token.
var (
	unexpandedBraced = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)
	unexpandedBare   = regexp.MustCompile(`^\$[A-Za-z_][A-Za-z0-9_]*$`)
)

func looksLikeUnexpandedEnvRef(s string) bool {
	return unexpandedBraced.MatchString(s) || unexpandedBare.MatchString(s)
}

// setupRealUpstream binds the built-in rule to the entry's live provider,
// via Claude Code OAuth when the entry has an oauth_token.
func setupRealUpstream(env *protocoltest.AgentTestEnv, agentType protocoltest.AgentType, providerName string, entry protocoltest.RealModelEntry, apiStyle string) error {
	if entry.IsOAuth() {
		if apiStyle != "anthropic" {
			return fmt.Errorf("oauth_token requires api_style: anthropic (entry %q has %q)", entry.Name, apiStyle)
		}
		token := strings.TrimSpace(entry.OAuthToken)
		return env.SetupRealOAuthAgent(agentType, providerName, entry.Model, entry.BaseURL, token, claudeOAuthAccountID(token))
	}
	return env.SetupRealAgent(agentType, providerName, entry.Model, entry.BaseURL, entry.APIKey, apiStyle)
}

// claudeOAuthAccountID resolves the token's account uuid like a login does;
// "" when the lookup fails (the env then uses a random uuid).
func claudeOAuthAccountID(token string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	meta, err := (&oauth.AnthropicHook{}).AfterToken(ctx, token, &http.Client{Timeout: 10 * time.Second})
	if err != nil || meta == nil {
		fmt.Printf("⚠️  Claude OAuth account id unavailable; using a random uuid (as a login without account info would)\n")
		return ""
	}
	id, _ := meta["account_id"].(string)
	if strings.TrimSpace(id) == "" {
		fmt.Printf("⚠️  Claude OAuth account id unavailable; using a random uuid (as a login without account info would)\n")
	}
	return strings.TrimSpace(id)
}

// selectRunnableEntries applies --filter (by provider name, case-insensitive)
// and drops entries with missing or placeholder fields, printing what was
// skipped and why. It errors when nothing is left to run.
func selectRunnableEntries(entries []protocoltest.RealModelEntry, modelsFile string, filter []string) ([]protocoltest.RealModelEntry, error) {
	// Build a case-insensitive lookup of filter names, if any.
	var wanted map[string]struct{}
	if len(filter) > 0 {
		wanted = make(map[string]struct{}, len(filter))
		for _, name := range filter {
			n := strings.ToLower(strings.TrimSpace(name))
			if n != "" {
				wanted[n] = struct{}{}
			}
		}
	}
	matched := make(map[string]struct{}, len(wanted))

	// Separate runnable entries from incomplete ones.
	var runnable []protocoltest.RealModelEntry
	var skipped []string
	for _, entry := range entries {
		if wanted != nil {
			// --filter matches by provider name (case-insensitive), so one filter
			// value selects every model under that provider regardless of how many
			// models it has (entry.Name would force provider-shortmodel for
			// multi-model providers, which is unintuitive).
			if _, ok := wanted[strings.ToLower(strings.TrimSpace(entry.Provider))]; !ok {
				continue
			}
			matched[strings.ToLower(strings.TrimSpace(entry.Provider))] = struct{}{}
		}
		miss := missingFields(entry)
		if len(miss) > 0 {
			skipped = append(skipped, fmt.Sprintf("%s (missing: %s)", entry.Name, strings.Join(miss, ", ")))
		} else {
			runnable = append(runnable, entry)
		}
	}

	// Warn about filter names that didn't match any config entry.
	if wanted != nil {
		var unknown []string
		for name := range wanted {
			if _, ok := matched[name]; !ok {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			fmt.Printf("⚠️  --filter names not found in config: %s\n\n", strings.Join(unknown, ", "))
		}
	}

	if len(skipped) > 0 {
		fmt.Printf("⚠️  Skipping %d incomplete entries:\n", len(skipped))
		for _, s := range skipped {
			fmt.Printf("   • %s\n", s)
		}
		fmt.Println()
	}

	if len(runnable) == 0 {
		if wanted != nil {
			return nil, fmt.Errorf("no runnable entries in %s matched --filter %v", modelsFile, filter)
		}
		return nil, fmt.Errorf("no runnable entries in %s — fill in apikey, baseurl, and model fields", modelsFile)
	}
	return runnable, nil
}

// runRealAgentTests iterates over all model entries and runs the agent against each.
// It returns the per-entry results and a terminal error if the entire run could
// not proceed (e.g., bad config, no runnable entries). A non-nil results slice
// with failed entries returns a non-nil error summarising the failure count, so
// callers can still render the detailed report.
//
// If writer is non-nil, each per-entry result is appended durably as soon as
// it completes. Any (agent, entry) key already present in skip is bypassed so
// --resume can pick up where a previous run left off. If filter is non-empty,
// only entries whose name matches (case-insensitive) are considered; unknown
// filter names are warned about but do not fail the run.
func runRealAgentTests(agentName string, modelsFile string, opts agentRunOpts) ([]*RealAgentTestResult, error) {
	prompt, writer, skip, only, filter := opts.prompt, opts.writer, opts.skip, opts.only, opts.filter
	profileType := parseAgentType(agentName)
	if profileType == "" {
		return nil, fmt.Errorf("unknown agent: %q (available: claude, codex, opencode)", agentName)
	}

	agentName = string(profileType)

	// Prompt priority: a non-empty CLI/positional `prompt` overrides everything
	// (applies to all entries). Otherwise each entry's yaml `prompt` field is
	// used, falling back to the agent default. The CLI override is captured here;
	// the per-entry fallback is resolved in the loop.
	cliPrompt := prompt
	defaultPrompt := "What is the capital of France?"
	if p, ok := defaultPrompts[agentName]; ok {
		defaultPrompt = p
	}

	entries, err := protocoltest.LoadProvidersConfig(modelsFile)
	if err != nil {
		return nil, err
	}

	runnable, err := selectRunnableEntries(entries, modelsFile, filter)
	if err != nil {
		return nil, err
	}

	fmt.Printf("🧪 Real Agent test: %s\n", agentName)
	if cliPrompt != "" {
		fmt.Printf("📝 Prompt: %s  (CLI override — applies to all entries)\n", cliPrompt)
	} else {
		fmt.Printf("📝 Prompt: <per-entry from yaml `prompt`, else default %q>\n", defaultPrompt)
	}
	fmt.Printf("📋 Models: %d runnable entries from %s\n\n", len(runnable), modelsFile)

	results := make([]*RealAgentTestResult, 0, len(runnable))
	for i, entry := range runnable {
		if _, ok := skip[resumeKey{Agent: agentName, Entry: entry.Name}]; ok {
			fmt.Printf("⏭  [%d/%d] %s — skip (resume)\n\n", i+1, len(runnable), entry.Name)
			continue
		}
		// --only-failing: skip anything that isn't in the red set.
		if only != nil {
			if _, ok := only[resumeKey{Agent: agentName, Entry: entry.Name}]; !ok {
				fmt.Printf("⏭  [%d/%d] %s — skip (only-failing)\n\n", i+1, len(runnable), entry.Name)
				continue
			}
		}
		// Resolve this entry's prompt: CLI override > yaml `prompt` > agent default.
		entryPrompt := cliPrompt
		if entryPrompt == "" {
			if entry.Prompt != "" {
				entryPrompt = entry.Prompt
			} else {
				entryPrompt = defaultPrompt
			}
		}
		fmt.Printf("── [%d/%d] %s ──\n", i+1, len(runnable), entry.Name)
		r := runOneRealAgentTest(profileType, entry, entryPrompt, opts.timeout)
		results = append(results, r)
		printRealAgentTestResult(r)
		if err := writer.Append(r); err != nil {
			return results, fmt.Errorf("persist %s: %w", entry.Name, err)
		}
		fmt.Println()
	}

	failed := 0
	for _, r := range results {
		if !r.Success {
			failed++
		}
	}
	if failed > 0 {
		return results, fmt.Errorf("%d of %d real Agent tests failed", failed, len(results))
	}
	return results, nil
}

// runOneRealAgentTest runs the agent CLI for a single model entry.
func runOneRealAgentTest(agentType protocoltest.AgentType, entry protocoltest.RealModelEntry, prompt string, timeout time.Duration) *RealAgentTestResult {
	result := &RealAgentTestResult{
		EntryName: entry.Name,
		Agent:     string(agentType),
		Prompt:    prompt,
		Model:     entry.Model,
		BaseURL:   entry.BaseURL,
	}
	start := time.Now()

	// Start isolated gateway (virtual server is also started but unused here)
	env, err := protocoltest.NewAgentTestEnv(agentType)
	if err != nil {
		result.Error = fmt.Sprintf("create test env: %v", err)
		result.Duration = time.Since(start)
		return result
	}
	defer env.Close(false)

	apiStyle, err := protocoltest.ResolveAPIStyle(entry)
	if err != nil {
		result.Error = fmt.Sprintf("resolve api_style: %v", err)
		result.Duration = time.Since(start)
		return result
	}
	result.APIStyle = apiStyle
	providerName := entry.Name

	if err := setupRealUpstream(env, agentType, providerName, entry, apiStyle); err != nil {
		result.Error = fmt.Sprintf("setup real Agent: %v", err)
		result.Duration = time.Since(start)
		return result
	}

	// The client CLI must send the gateway rule's RequestModel (the fixed
	// tingly/* name), not entry.Model. The gateway matches the built-in-<agent>
	// rule by RequestModel, then forwards upstream via Service{Provider, Model=entry.Model}.
	// Sending entry.Model directly bypasses rule matching and breaks the
	// provider → rule → service routing contract.
	requestModel := protocoltest.BuiltinRequestModel(agentType)
	if requestModel == "" {
		result.Error = fmt.Sprintf("unsupported Agent type: %s", agentType)
		result.Duration = time.Since(start)
		return result
	}
	result.RequestModel = requestModel

	var agentResult *AgentTestResult
	switch agentType {
	case protocoltest.AgentTypeClaudeCode:
		agentResult, err = executeClaudeWithEnv(env, prompt, timeout)
	case protocoltest.AgentTypeCodex:
		agentResult, err = executeCodexWithEnv(env, requestModel, prompt, timeout)
	case protocoltest.AgentTypeOpenCode:
		agentResult, err = executeOpenCodeWithEnv(env, requestModel, prompt, timeout)
	}

	result.Duration = time.Since(start)

	if err != nil {
		result.Error = err.Error()
		return result
	}

	applyAgentResult(result, agentResult)

	// Real upstreams aren't test-controlled, so exit 0 alone is a "fake green":
	// a CLI may print an upstream error yet exit cleanly. Apply the content
	// assertion on top of exit status — mirroring the mock path's
	// VirtualMockAnswerMarker check. Timeouts skip this (their error is the
	// timeout, already recorded).
	if result.Success && !result.TimedOut {
		if ok, rule := assertRealAgentContent(result.Output); !ok {
			result.Success = false
			if result.Error != "" {
				result.Error = fmt.Sprintf("content assertion (%s); prior error: %s", rule, result.Error)
			} else {
				result.Error = fmt.Sprintf("content assertion: %s", rule)
			}
		}
	}
	return result
}

// printRealAgentTestResult prints the result of one model entry.
func printRealAgentTestResult(r *RealAgentTestResult) {
	duration := fmt.Sprintf("%dms", r.Duration.Milliseconds())
	switch {
	case r.Success:
		fmt.Printf("✅ PASS  [%s]  model=%s  duration=%s\n", r.EntryName, r.Model, duration)
		if r.Output != "" {
			lines := strings.Split(strings.TrimSpace(r.Output), "\n")
			limit := 10
			if len(lines) < limit {
				limit = len(lines)
			}
			for _, line := range lines[:limit] {
				fmt.Printf("  %s\n", line)
			}
			if len(lines) > 10 {
				fmt.Printf("  ... (%d more lines)\n", len(lines)-10)
			}
		}
	case r.TimedOut:
		fmt.Printf("⏱  TIMEOUT  [%s]  model=%s  duration=%s\n", r.EntryName, r.Model, duration)
		if r.Error != "" {
			fmt.Printf("  %s\n", r.Error)
		}
	default:
		fmt.Printf("❌ FAIL  [%s]  model=%s  duration=%s\n", r.EntryName, r.Model, duration)
		if r.Error != "" {
			fmt.Printf("  Error: %s\n", r.Error)
		}
		if r.Output != "" {
			lines := strings.Split(strings.TrimSpace(r.Output), "\n")
			limit := 5
			if len(lines) < limit {
				limit = len(lines)
			}
			for _, line := range lines[:limit] {
				fmt.Printf("  %s\n", line)
			}
		}
	}
}

// printAgentSummary prints the unified Agent-test summary table. It is shared
// by every path — mock, real, and batch — so the report shape is identical
// regardless of mode or single-vs-batch invocation.
func printAgentSummary(results []*RealAgentTestResult) {
	pass, fail, timedOut := 0, 0, 0
	for _, r := range results {
		switch {
		case r.Success:
			pass++
		case r.TimedOut:
			timedOut++
		default:
			fail++
		}
	}

	fmt.Printf("📊 Agent Test Summary\n")
	fmt.Printf("Total: %d | ✓ Pass: %d | ✗ Fail: %d | ⏱ Timeout: %d\n\n", len(results), pass, fail, timedOut)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Agent\tEntry\tModel\tStatus\tDuration\tAPI Style")
	fmt.Fprintln(w, "-----\t-----\t-----\t------\t--------\t---------")
	for _, r := range results {
		var status string
		switch {
		case r.Success:
			status = "✓ PASS"
		case r.TimedOut:
			status = "⏱ TIMEOUT"
		default:
			status = "✗ FAIL"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Agent,
			r.EntryName,
			r.Model,
			status,
			r.Duration.Round(time.Millisecond),
			r.APIStyle,
		)
	}
	w.Flush()
	fmt.Println()
}

// recordAgentResult preserves the result even when persistence fails, and makes
// the command's exit status reflect both execution and reporting failures.
func recordAgentResult(writer *summaryWriter, r *RealAgentTestResult) error {
	var runErr error
	if !r.Success {
		runErr = fmt.Errorf("%s / %s: %s", r.Agent, r.EntryName, getStatus(r))
	}
	return errors.Join(runErr, writer.Append(r))
}
