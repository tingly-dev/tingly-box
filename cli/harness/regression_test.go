package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestResumeBooleanAndConflict(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"agent", "claude", "--mock", "--resume", "--only-failing"}); err != nil {
		t.Fatal(err)
	}
	if !cli.Agent.Resume {
		t.Fatal("resume was not enabled")
	}
	if err := cli.Agent.Run(); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyFailingMissingSummaryHasNoSideEffects(t *testing.T) {
	dir := t.TempDir()
	cmd := AgentCmd{AgentType: "codex", Providers: "unused.yaml", OnlyFailing: true, Summary: filepath.Join(dir, "summary.csv"), OutputDir: filepath.Join(dir, "output")}
	if err := cmd.Run(); !errors.Is(err, errNoPriorSummary) {
		t.Fatalf("got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("created files before validating prior summary: %v, %v", entries, err)
	}
}

func TestMockAgentFailureReturnsError(t *testing.T) {
	// No external CLI is required: a missing executable must produce a failed run.
	t.Setenv("PATH", t.TempDir())
	results, err := runVirtualAgentTest("CODEX", agentRunOpts{prompt: "hello"})
	if err == nil || len(results) != 1 || results[0].Success {
		t.Fatalf("results=%+v error=%v", results, err)
	}
	if results[0].Agent != "codex" {
		t.Fatalf("noncanonical agent: %q", results[0].Agent)
	}
}

func TestRecordAgentResultPropagatesPersistenceError(t *testing.T) {
	dir := t.TempDir()
	w, err := openSummaryWriter(filepath.Join(dir, "summary.csv"), filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := os.RemoveAll(w.ow.dir); err != nil {
		t.Fatal(err)
	}
	if err := recordAgentResult(w, &RealAgentTestResult{Success: true}); err == nil {
		t.Fatal("successful test hid an output write failure")
	}
}

func TestSummaryRoundTripAndIncompatibleHeader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "summary.csv")
	w, err := openSummaryWriter(path, filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	result := &RealAgentTestResult{Agent: "claude", EntryName: "provider,model", Prompt: strings.Repeat("中", 60), Output: "hello\nworld", Success: true}
	if err := w.Append(result); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][indexOf(rows[0], "status")] != "PASS" {
		t.Fatalf("bad rows: %v", rows)
	}
	summary := rows[1][indexOf(rows[0], "prompt_summary")]
	if !utf8.ValidString(summary) || utf8.RuneCountInString(summary) != 50 {
		t.Fatalf("bad prompt summary: %q", summary)
	}
	files, _ := os.ReadDir(w.ow.dir)
	id := rows[1][indexOf(rows[0], "output_id")]
	if len(files) != 1 || !strings.HasPrefix(files[0].Name(), id+"-") {
		t.Fatalf("output does not match id %q: %v", id, files)
	}
	keys, err := loadResumeKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys[resumeKey{"claude", result.EntryName}]; !ok {
		t.Fatalf("missing key: %v", keys)
	}
	old := writeSummary(t, "agent,entry,status", "claude,p,PASS")
	before, _ := os.ReadFile(old)
	if w, err := openSummaryWriter(old, filepath.Join(dir, "other")); err == nil {
		w.Close()
		t.Fatal("appended current schema under old header")
	}
	after, _ := os.ReadFile(old)
	if string(before) != string(after) {
		t.Fatal("old summary was modified")
	}
}

func TestResumeCanonicalizesOldAgentAliases(t *testing.T) {
	path := writeSummary(t, "agent,entry,status", "CC,provider,FAIL", "claude,provider,PASS", "OC,other,TIMEOUT")
	failed, err := loadFailedKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[resumeKey]struct{}{{"opencode", "other"}: {}}
	if !reflect.DeepEqual(failed, want) {
		t.Fatalf("got %v want %v", failed, want)
	}
}

func TestRewriteModelPreservesPayload(t *testing.T) {
	body := []byte(`{"model":"old","seed":9007199254740993,"nested":{"decimal":1.234567890123456789},"messages":[{"content":"你好"}]}`)
	rewritten, err := rewriteModel(body, "new")
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(body, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rewritten, &after); err != nil {
		t.Fatal(err)
	}
	delete(before, "model")
	delete(after, "model")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("payload changed: %s", rewritten)
	}
	for _, bad := range []string{"null", "[]", "123", "{"} {
		if _, err := rewriteModel([]byte(bad), "new"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestTruncateStringUnicodeAndSmallLimits(t *testing.T) {
	for _, tc := range []struct {
		s    string
		max  int
		want string
	}{
		{"中文测试", 4, "中文测试"}, {"中文测试五六", 5, "中文..."}, {"abcdef", 3, "..."}, {"abc", 1, "."}, {"abc", 0, ""}, {"abc", -1, ""},
	} {
		if got := truncateString(tc.s, tc.max); got != tc.want {
			t.Errorf("truncate(%q,%d)=%q want %q", tc.s, tc.max, got, tc.want)
		}
	}
	name := sanitizeFilename(strings.Repeat("中", 30) + "/x\n")
	if len(name) > 50 || !utf8.ValidString(name) {
		t.Fatalf("invalid filename %q", name)
	}
	if got := sanitizeFilename("a/b\\c\nd"); got != "a_b_c_d" {
		t.Fatalf("got %q", got)
	}
}

func TestLBAttemptsWithoutRequestsReturnsError(t *testing.T) {
	scn := &lbScenario{Expect: &lbExpect{AttemptsContain: []string{"provider/model"}}}
	if err := scn.Expect.check(lbOutcome{}); err == nil {
		t.Fatal("expected assertion failure")
	}
}

func TestLBRejectsAmbiguousProgram(t *testing.T) {
	for _, step := range []string{"{}", `{request: "", advance: 1s}`, "{advance: -1s}", "{advance: bad}"} {
		t.Run(step, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "scenario.yaml")
			if err := os.WriteFile(path, []byte("services: [{provider: p, model: m}]\nprogram: ["+step+"]\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := (&LbCmd{File: path}).runOne(); err == nil || !strings.Contains(err.Error(), "program step") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestDuoRejectsInvalidParametersBeforeBoot(t *testing.T) {
	for _, cmd := range []DuoCmd{
		{SkipFunc: true, SkipMemory: true, SkipUsage: true}, {BodyMB: math.NaN()}, {BodyMB: math.Inf(1)}, {BodyMB: 1, MaxSlopeKB: math.NaN()},
		{BodyMB: 1, Batch: -1}, {BodyMB: 1, SkipMemory: true, StreamMS: -1},
	} {
		if err := cmd.Run(); err == nil {
			t.Fatalf("accepted %+v", cmd)
		}
	}
}

func TestMatrixRejectsInvalidBatch(t *testing.T) {
	if err := (&MatrixCmd{BatchCount: -1}).Run(); err == nil {
		t.Fatal("accepted negative batch count")
	}
}

func TestInitConfigDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "providers.yaml")
	if err := os.WriteFile(path, []byte("existing credentials"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runInitConfig(path); err == nil {
		t.Fatal("overwrote existing file")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "existing credentials" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// A test subprocess keeps these checks independent of installed agent CLIs.
func TestAgentCommandHelper(t *testing.T) {
	switch os.Getenv("HARNESS_TEST_COMMAND") {
	case "success":
		os.Stdout.WriteString("hello")
		os.Exit(0)
	case "wait":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
}

func TestAgentCommandTimeout(t *testing.T) {
	for _, tc := range []struct {
		mode        string
		timeout     time.Duration
		wantTimeout bool
	}{
		{"success", 0, false}, {"success", 5 * time.Second, false}, {"wait", 20 * time.Millisecond, true},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAgentCommandHelper$")
		cmd.Env = append(os.Environ(), "HARNESS_TEST_COMMAND="+tc.mode)
		out, timedOut, err := runAgentCmdWithTimeout(cmd, tc.timeout)
		if timedOut != tc.wantTimeout || (err != nil) != tc.wantTimeout {
			t.Fatalf("%s: timeout=%v err=%v", tc.mode, timedOut, err)
		}
		if !timedOut && string(out) != "hello" {
			t.Fatalf("output=%q", out)
		}
	}
}

func TestOnlyFailingAllGreenDoesNotLoadConfig(t *testing.T) {
	path := writeSummary(t, "agent,entry,status", "codex,provider,PASS")
	cmd := AgentCmd{AgentType: "codex", Providers: "nonexistent-config.yaml", OnlyFailing: true, Summary: path}
	if err := cmd.Run(); err != nil {
		t.Fatalf("nothing to retry: %v", err)
	}
}

func TestMatrixEmptySelectionFails(t *testing.T) {
	cmd := &MatrixCmd{Mode: "single", Client: "http", BatchCount: 1, Sources: []string{"nonexistent"}}
	if err := cmd.Run(); err == nil || !strings.Contains(err.Error(), "no matrix tests") {
		t.Fatalf("got %v", err)
	}
}

func TestSummaryRejectsIncompleteFinalLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "summary.csv")
	content := strings.Join(summaryCSVColumns, ",") + "\n2026,codex,partial"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if w, err := openSummaryWriter(path, t.TempDir()); err == nil {
		w.Close()
		t.Fatal("appended to an incomplete row")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != content {
		t.Fatalf("summary modified: %q, %v", got, err)
	}
}
