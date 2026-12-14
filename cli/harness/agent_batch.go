package main

import (
	"errors"
	"fmt"
)

// runBatchAgentTests runs every supported agent in sequence. All agents run
// regardless of earlier failures; the command returns an error iff any agent
// failed. In virtual mode each agent uses its own default prompt unless
// `prompt` is non-empty. In real mode the same providers file is reused across
// agents. If filter is non-empty, only config entries whose name matches (case-
// insensitive) are run; ignored in virtual mode.
func runBatchAgentTests(useMock bool, providersFile string, opts agentRunOpts) error {
	prompt, writer, filter := opts.prompt, opts.writer, opts.filter
	fmt.Printf("🧪 Batch agent test: %v\n", batchAgents)
	if providersFile != "" {
		fmt.Printf("📋 Providers: %s\n", providersFile)
	} else {
		fmt.Printf("📋 Mode: virtual upstream (--mock)\n")
	}
	if len(filter) > 0 {
		fmt.Printf("🔍 Filter: %v\n", filter)
	}
	if prompt != "" {
		fmt.Printf("📝 Prompt: %s\n", prompt)
	} else {
		fmt.Printf("📝 Prompt: <per-agent default>\n")
	}
	fmt.Println()

	// Collect all per-entry results across all agents so we can render a single
	// unified detail table at the end. Fatal per-agent errors (e.g. bad config,
	// no runnable entries) are captured as synthetic failed result rows so they
	// still show up in the summary rather than vanishing into a log line.
	allResults := make([]*RealAgentTestResult, 0, len(batchAgents))
	var runErrors []error

	for i, agentName := range batchAgents {
		fmt.Printf("══ [%d/%d] agent=%s ══\n", i+1, len(batchAgents), agentName)

		var results []*RealAgentTestResult
		var err error
		switch {
		case providersFile != "":
			results, err = runRealAgentTests(agentName, providersFile, opts)
		case useMock:
			results, err = runVirtualAgentTest(agentName, opts)
		default:
			err = fmt.Errorf("internal: batch invoked without mode")
		}

		if err != nil {
			runErrors = append(runErrors, fmt.Errorf("%s: %w", agentName, err))
		}
		if len(results) > 0 {
			allResults = append(allResults, results...)
		} else if err != nil {
			// No per-entry results produced (e.g. config load failure). Emit a
			// synthetic row so the unified report still lists this agent.
			synthetic := &RealAgentTestResult{
				EntryName: "-",
				Agent:     agentName,
				APIStyle:  virtualAPIStyle(parseAgentType(agentName)),
				Error:     err.Error(),
			}
			allResults = append(allResults, synthetic)
			if err := writer.Append(synthetic); err != nil {
				runErrors = append(runErrors, err)
			}
		}
		fmt.Println()
	}

	// Unified summary: same shape as the single-agent path.
	printAgentSummary(allResults)

	failCount := 0
	for _, r := range allResults {
		if !r.Success {
			failCount++
		}
	}
	if failCount > 0 {
		runErrors = append(runErrors, fmt.Errorf("%d of %d agent runs failed in batch", failCount, len(allResults)))
	}
	return errors.Join(runErrors...)
}
