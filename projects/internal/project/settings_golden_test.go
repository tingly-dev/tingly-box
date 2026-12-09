package project

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

var updateSettingsGolden = flag.Bool("update-settings", false, "rewrite the session settings golden files")

// settingsFixture is a project and thread that exercise every rule a session's
// settings carry: other repositories, the library, auto mode's git rules,
// the Projects tools, the closed native channel, live and expired grants.
func settingsFixture(t *testing.T) (Layout, *db.Project, *db.Thread, string) {
	t.Helper()
	root := t.TempDir()
	l := Layout{Root: filepath.Join(root, "data")}
	p := &db.Project{ID: "p1", Repos: []db.Repo{{Path: "/repo/a"}, {Path: "/repo/b"}}}
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	th := &db.Thread{
		ID: "t1", ProjectID: "p1", RepoPath: "/repo/a", Branch: "tp/x", BaseBranch: "develop",
		PermissionMode: permissionModeAuto,
		Grants: []db.ThreadGrant{
			{ID: "g1", Command: "npm test", Scope: "thread"},
			{ID: "g2", Rule: "Bash(make lint:*)", Scope: "thread", ExpiresAt: &future},
			{ID: "g3", Rule: "Bash(rm -rf:*)", Scope: "thread", ExpiresAt: &past},
		},
	}
	profile := filepath.Join(root, "profile.settings.json")
	if err := os.WriteFile(profile, []byte(`{"env":{"ANTHROPIC_BASE_URL":"http://gw"},"permissions":{"allow":["Bash(ls)"],"additionalDirectories":["/extra"]},"autoMode":{"environment":["the profile's note"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return l, p, th, root
}

func checkSettingsGolden(t *testing.T, name, path, root string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got = append(bytes.ReplaceAll(got, []byte(root), []byte("<root>")), '\n')
	golden := filepath.Join("testdata", "settings", name+".golden.json")
	if *updateSettingsGolden {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update-settings to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from %s:\n%s", name, golden, got)
	}
}

// TestSessionSettingsGolden pins the settings files Projects gives its Claude
// Code sessions, byte for byte, so moving where they are written
// (.design/agentboot-primitives.md, P3b) can be checked to change nothing.
func TestSessionSettingsGolden(t *testing.T) {
	t.Run("thread", func(t *testing.T) {
		l, p, th, root := settingsFixture(t)
		m := &Threads{layout: l, engine: renderEngine()}
		if err := m.writeSettings(p, th); err != nil {
			t.Fatal(err)
		}
		checkSettingsGolden(t, "thread", l.SettingsFile(p.ID, th.ID), root)
	})
	t.Run("thread-default-mode", func(t *testing.T) {
		l, p, th, root := settingsFixture(t)
		th.PermissionMode = "default"
		m := &Threads{layout: l, engine: renderEngine()}
		if err := m.writeSettings(p, th); err != nil {
			t.Fatal(err)
		}
		checkSettingsGolden(t, "thread-default-mode", l.SettingsFile(p.ID, th.ID), root)
	})
	t.Run("thread-with-profile", func(t *testing.T) {
		l, p, th, root := settingsFixture(t)
		m := &Threads{layout: l, engine: renderEngine()}
		path, err := m.workerSettings(p, th, filepath.Join(root, "profile.settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		checkSettingsGolden(t, "thread-with-profile", path, root)
	})
	for _, withHost := range []bool{false, true} {
		name := "folder-session"
		if withHost {
			name += "-with-profile"
		}
		t.Run(name, func(t *testing.T) {
			l, p, th, root := settingsFixture(t)
			// Uploads from before they were shared per folder.
			if err := os.MkdirAll(l.LibraryDir(SessionOwner(th.ID)), 0o755); err != nil {
				t.Fatal(err)
			}
			host := ""
			if withHost {
				host = filepath.Join(root, "profile.settings.json")
			}
			m := &Threads{layout: l, engine: renderEngine()}
			path, err := m.sessionSettings(p, th, host)
			if err != nil {
				t.Fatal(err)
			}
			checkSettingsGolden(t, name, path, root)
		})
	}
	for _, profile := range []bool{false, true} {
		name := "coordinator"
		if profile {
			name += "-with-profile"
		}
		t.Run(name, func(t *testing.T) {
			l, p, _, root := settingsFixture(t)
			host := ""
			if profile {
				host = filepath.Join(root, "profile.settings.json")
			}
			path, err := l.coordinatorSettings(renderEngine().RenderSessionConfig, p, host)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(path, "profile.settings.json") {
				t.Fatal("the coordinator got the bare profile")
			}
			checkSettingsGolden(t, name, path, root)
		})
	}
}

// TestCoordinatorLaunchGolden pins the Claude Code command line and the
// Claude-specific environment of a coordinator turn: the tools it may not
// use, the Projects tools it may, and tool search off.
func TestCoordinatorLaunchGolden(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	agent := &enginetest.Agent{Script: func(turn *enginetest.Turn) error { turn.Init("default-model"); turn.Say("done", 1, 1); return nil }}
	root := t.TempDir()
	svc := NewService(store, Layout{Root: root}, Agents{Service: agent.Service()}, testHost{})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		svc.Threads.Shutdown(ctx)
		_ = svc.CloseTools(ctx)
	})
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Coordinator.Post(p.ID, "hello", nil, Source{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for (len(agent.Launches()) == 0 || svc.Coordinator.Busy(p.ID)) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(agent.Launches()) == 0 {
		t.Fatal("the coordinator never launched")
	}
	opts := agent.Launches()[0]

	d := claude.NewDriver(claude.Config{})
	d.SetCLIPath("/bin/true")
	d.SetForceAvailable(true)
	spec, err := d.Prepare(context.Background(), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("argv:\n")
	args := spec.Command[1:]
	for i, a := range args {
		if i > 0 && (args[i-1] == "--mcp-config" || args[i-1] == "--session-id") {
			a = "<random>" // a temp file, a fresh session id
		}
		b.WriteString("  " + strings.ReplaceAll(strings.ReplaceAll(a, root, "<root>"), p.ID, "<project>") + "\n")
	}
	b.WriteString("env:\n")
	for _, kv := range spec.Env {
		if strings.HasPrefix(kv, "ENABLE_TOOL_SEARCH=") {
			b.WriteString("  " + kv + "\n")
		}
	}
	got := []byte(b.String())
	golden := filepath.Join("testdata", "settings", "coordinator-launch.golden.txt")
	if *updateSettingsGolden {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update-settings to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("coordinator launch differs from %s:\n%s", golden, got)
	}
}

// renderEngine is an engine whose agent renders session configs as the
// production Claude Code agent does.
func renderEngine() *engine.Engine {
	return engine.New(engine.Config{Agent: (&enginetest.Agent{}).Service()})
}
