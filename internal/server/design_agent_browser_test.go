package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

var firstHeading = regexp.MustCompile(`(<h1[^>]*>)[^<]*(</h1>)`)

// TestDesignAgentBrowserServer runs a whole Tingly Box whose Design agent is a
// scripted stand-in, for driving the editor in a real browser. It runs only
// with TB_DESIGN_AGENT_E2E_PORT and TB_DESIGN_AGENT_E2E_HOME set, and serves
// until the test binary is killed. No model is called.
//
// The agent rewrites the first <h1> of each HTML file in the project folder
// to "Edited by the agent" and says so (and whether the prompt carried the
// selected <h1>); a prompt containing "slow" waits 4 s.
func TestDesignAgentBrowserServer(t *testing.T) {
	port, home := os.Getenv("TB_DESIGN_AGENT_E2E_PORT"), os.Getenv("TB_DESIGN_AGENT_E2E_HOME")
	if port == "" || home == "" {
		t.Skip("browser e2e server: set TB_DESIGN_AGENT_E2E_PORT and TB_DESIGN_AGENT_E2E_HOME")
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	cfg, err := config.NewConfig(config.WithConfigDir(filepath.Join(home, ".tingly-box")))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []error{
		cfg.SetUserToken("tb-e2e-user"),
		cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign, true),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	fake := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		turn.Init("e2e-scripted")
		if strings.Contains(turn.Prompt, "slow") {
			select {
			case <-turn.Ctx.Done():
				return turn.Ctx.Err()
			case <-time.After(4 * time.Second):
			}
		}
		entries, err := os.ReadDir(turn.Opts.ProjectPath)
		if err != nil {
			return err
		}
		edited := []string{}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
				continue
			}
			path := filepath.Join(turn.Opts.ProjectPath, e.Name())
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if loc := firstHeading.FindSubmatchIndex(b); loc != nil {
				out := string(b[:loc[3]]) + "Edited by the agent" + string(b[loc[4]:])
				if err := os.WriteFile(path, []byte(out), 0600); err != nil {
					return err
				}
				edited = append(edited, e.Name())
			}
		}
		saw := "no selection"
		if strings.Contains(turn.Prompt, "<h1") {
			saw = "saw the selected <h1>"
		}
		turn.Say("Scripted reply in "+filepath.Base(turn.Opts.ProjectPath)+" ("+saw+"): updated "+strings.Join(edited, ", "), 1, 1)
		return nil
	}}
	s := NewServer(cfg, WithHost("127.0.0.1"), WithDesignAgents(fake.Service()), WithProjectsDir(filepath.Join(home, "projects-data")))
	t.Fatal(s.Start(n))
}
