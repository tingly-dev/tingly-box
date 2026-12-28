package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/agentboot/claude"
	anthropicvm "github.com/tingly-dev/tingly-box/vmodel/anthropic"
	"github.com/tingly-dev/tingly-box/vmodel/virtualserver"
)

// AutomodeCmd checks the wire contract of Claude Code's auto-mode server-side
// review: the real `claude` CLI is pointed straight at the virtual server
// (no gateway) and must act on the `safeguard_results` it receives. It guards
// the response shape against a Claude Code upgrade; the tool call is a
// harmless `echo`. Needs a `claude` binary; skipped (exit 0) without one.
type AutomodeCmd struct {
	Timeout time.Duration `kong:"name='timeout',short='t',default='45s',help='Per-case timeout for the claude CLI'"`
	JSON    bool          `kong:"name='json',help='Emit JSON results'"`
}

// Help returns the long usage for `harness automode --help`.
func (*AutomodeCmd) Help() string {
	return `Runs claude (-p, --permission-mode auto, CLAUDE_CODE_AUTO_MODE_SERVER=1,
dummy key, empty config dir) against the vmodel auto-mode fixtures
(anthropic.RegisterAutoModeMocks) and checks what the client did with the tool:

  virtual-auto-review-allow        not_flagged   -> the tool ran
  virtual-auto-review-flag         flagged       -> denied, with the explanation
  virtual-auto-review-unavailable  unavailable   -> denied, "gave no verdict"

No credential is used and nothing leaves the machine.`
}

type automodeCase struct {
	Model string
	Want  string // substring expected in the tool_result
}

var automodeCases = []automodeCase{
	{"virtual-auto-review-allow", "hello-from-vmodel"},
	{"virtual-auto-review-flag", "flagged by the virtual reviewer"},
	{"virtual-auto-review-unavailable", "gave no verdict"},
}

type automodeResult struct {
	Model      string `json:"model"`
	Pass       bool   `json:"pass"`
	ToolResult string `json:"tool_result,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Run executes the automode subcommand.
func (a *AutomodeCmd) Run() error {
	variant, err := claude.FindClaudeCLI(context.Background())
	if err != nil {
		fmt.Printf("⏭  automode skipped: claude CLI not found (%v)\n", err)
		return nil
	}

	gin.SetMode(gin.ReleaseMode)
	svc := virtualserver.NewService()
	anthropicvm.RegisterAutoModeMocks(svc.GetAnthropicRegistry())
	engine := gin.New()
	svc.SetupAnthropicRoutes(engine.Group(""))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: engine}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	baseURL := "http://" + ln.Addr().String()

	cfgDir, err := os.MkdirTemp("", "harness-automode-cfg-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cfgDir)
	workDir, err := os.MkdirTemp("", "harness-automode-work-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	var results []automodeResult
	failed := 0
	for _, c := range automodeCases {
		r := automodeResult{Model: c.Model}
		out, runErr := runAutomodeClaude(variant.Path, baseURL, cfgDir, workDir, c.Model, a.Timeout)
		r.ToolResult = firstToolResult(out)
		switch {
		case r.ToolResult == "":
			r.Error = "no tool_result in the CLI output"
			if runErr != nil {
				r.Error += ": " + runErr.Error()
			}
		case !strings.Contains(r.ToolResult, c.Want):
			r.Error = fmt.Sprintf("tool_result lacks %q", c.Want)
		default:
			r.Pass = true
		}
		if !r.Pass {
			failed++
		}
		results = append(results, r)
		if !a.JSON {
			mark := "✅"
			if !r.Pass {
				mark = "❌"
			}
			fmt.Printf("%s %-34s %s\n", mark, c.Model, strings.TrimSpace(firstN(r.ToolResult, 90)+" "+r.Error))
		}
	}
	if a.JSON {
		_ = json.NewEncoder(os.Stdout).Encode(results)
	}
	if failed > 0 {
		return fmt.Errorf("automode: %d of %d cases failed", failed, len(results))
	}
	return nil
}

func runAutomodeClaude(bin, baseURL, cfgDir, workDir, model string, timeout time.Duration) ([]byte, error) {
	cmd := exec.Command(bin, "-p", "run echo", "--model", model, "--permission-mode", "auto",
		"--max-turns", "2", "--output-format", "stream-json", "--verbose")
	cmd.Dir = workDir
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(),
		"CLAUDE_CONFIG_DIR="+cfgDir,
		"CLAUDE_CODE_AUTO_MODE_SERVER=1",
		"ANTHROPIC_BASE_URL="+baseURL,
		"ANTHROPIC_API_KEY=sk-ant-dummy-harness-automode-0000",
		"ANTHROPIC_AUTH_TOKEN=", // never forward an ambient credential
	)
	out, _, err := runAgentCmdWithTimeout(cmd, timeout)
	return out, err
}

// firstToolResult returns the text of the first tool_result in a stream-json run.
func firstToolResult(out []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var ev struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil || len(ev.Message.Content) == 0 || ev.Message.Content[0] != '[' {
			continue
		}
		var blocks []struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(ev.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type != "tool_result" {
				continue
			}
			var s string
			if json.Unmarshal(b.Content, &s) == nil {
				return s
			}
			return string(b.Content)
		}
	}
	return ""
}

func firstN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
