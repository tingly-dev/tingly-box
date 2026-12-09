package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// Claude Code started with --prompt-suggestions writes a prompt_suggestion
// line after a turn's result: the next prompt it predicts the user will type.
// The accumulator hands it on as a message instead of dropping it.
func TestAccumulator_PromptSuggestionBecomesAMessage(t *testing.T) {
	a := NewMessageAccumulator()
	msgs, hasResult, _ := a.AddEvent(protocol.Event{
		Type:      SDKPromptSuggestionMessage,
		Raw:       `{"type":"prompt_suggestion","suggestion":"run the tests","uuid":"u1","session_id":"s1"}`,
		Timestamp: time.Now(),
	})
	if hasResult {
		t.Fatal("a suggestion is not a turn's result")
	}
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	m, ok := msgs[0].(*PromptSuggestionMessage)
	if !ok {
		t.Fatalf("message = %T, want *PromptSuggestionMessage", msgs[0])
	}
	if m.Suggestion != "run the tests" || m.GetType() != SDKPromptSuggestionMessage {
		t.Fatalf("message = %+v", m)
	}
}

// An empty suggestion says nothing; it is not passed on.
func TestAccumulator_EmptyPromptSuggestionIsDropped(t *testing.T) {
	a := NewMessageAccumulator()
	msgs, _, _ := a.AddEvent(protocol.Event{Type: SDKPromptSuggestionMessage, Raw: `{"type":"prompt_suggestion","suggestion":"  "}`})
	if len(msgs) != 0 {
		t.Fatalf("messages = %v, want none", msgs)
	}
}

// fakeCLI writes a stand-in claude binary whose --help lists help, and which
// counts how often it was asked.
func fakeCLI(t *testing.T, help string) (path, calls string) {
	t.Helper()
	dir := t.TempDir()
	path, calls = filepath.Join(dir, "claude"), filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho x >> '" + calls + "'\ncat <<'EOF'\n" + help + "\nEOF\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, calls
}

func prepareArgs(t *testing.T, cli string, opts agentboot.ExecutionOptions) []string {
	t.Helper()
	d := NewDriver(Config{})
	d.SetCLIPath(cli)
	d.SetForceAvailable(true)
	spec, err := d.Prepare(context.Background(), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	return spec.Command
}

// The flag goes only to a CLI whose --help lists it: an older Claude Code
// rejects an unknown flag and the thread would not start at all.
func TestPrepare_PromptSuggestionsOnlyWhenTheCLISupportsIt(t *testing.T) {
	newer, _ := fakeCLI(t, "Options:\n  --prompt-suggestions [value]   Turn on prompt suggestions.")
	older, _ := fakeCLI(t, "Options:\n  --verbose")

	if args := prepareArgs(t, newer, agentboot.ExecutionOptions{PromptSuggestions: true}); !slices.Contains(args, "--prompt-suggestions") {
		t.Errorf("supported and asked for, but not passed: %v", args)
	}
	if args := prepareArgs(t, newer, agentboot.ExecutionOptions{}); slices.Contains(args, "--prompt-suggestions") {
		t.Errorf("passed without being asked for: %v", args)
	}
	if args := prepareArgs(t, older, agentboot.ExecutionOptions{PromptSuggestions: true}); slices.Contains(args, "--prompt-suggestions") {
		t.Errorf("passed to a CLI that does not list it: %v", args)
	}
	// Text output has no prompt_suggestion lines; the CLI refuses the flag there.
	d := NewDriver(Config{})
	d.SetCLIPath(newer)
	d.SetForceAvailable(true)
	spec, err := d.Prepare(context.Background(), "hi", agentboot.ExecutionOptions{PromptSuggestions: true, OutputFormat: agentboot.OutputFormatText})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(spec.Command, "--prompt-suggestions") {
		t.Errorf("passed in text mode: %v", spec.Command)
	}
}

// The CLI is asked once per binary, not on every launch.
func TestPrepare_PromptSuggestionsProbesTheCLIOnce(t *testing.T) {
	cli, calls := fakeCLI(t, "  --prompt-suggestions [value]")
	d := NewDriver(Config{})
	d.SetCLIPath(cli)
	d.SetForceAvailable(true)
	for i := 0; i < 3; i++ {
		if _, err := d.Prepare(context.Background(), "", agentboot.ExecutionOptions{PromptSuggestions: true}); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(calls)
	if n := strings.Count(string(b), "x"); n != 1 {
		t.Fatalf("--help ran %d times, want 1", n)
	}
}
