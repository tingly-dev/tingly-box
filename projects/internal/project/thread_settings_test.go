package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

type mcpProfiles struct{ profiles }

func (mcpProfiles) LaunchMCP(_ context.Context, profile string) (string, error) {
	return profile + "-mcp.json", nil
}

func TestProfileMCPJoinsProjectsToolsInWorkerAndFolderSessions(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	settings := filepath.Join(t.TempDir(), "settings.json")
	require.NoError(t, os.WriteFile(settings, []byte(`{}`), 0600))
	f.threads.env = mcpProfiles{profiles{settings: settings}}
	f.threads.SessionToolsConfig = func(string) (string, error) { return "projects-mcp.json", nil }
	f.project.ThreadProfile = "work"
	require.NoError(t, f.store.SaveProject(f.project))

	worker, err := f.threads.Start(t.Context(), f.project, StartSpec{Task: "review"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, worker.ID, db.ThreadIdle)

	folder, err := f.startFolder(realTempDir(t), FolderThreadSpec{Task: "review", Profile: "work"})
	require.NoError(t, err)
	waitStatus(t, f.store, folder.ID, db.ThreadIdle)

	launches := f.agent.Launches()
	require.Len(t, launches, 2)
	for _, launch := range launches {
		assert.Equal(t, "projects-mcp.json", launch.MCPConfigPath)
		assert.Equal(t, []string{"work-mcp.json"}, launch.AdditionalMCPConfigPaths)
		assert.False(t, launch.StrictMcpConfig)
	}
}

func TestWorkerLaunchKeepsDefaultsOfItsStartAfterWaitingForCapacity(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	const limit = 2
	f.project.MaxRunningThreads = limit
	require.NoError(t, f.store.SaveProject(f.project))
	slot := f.threads.slot(f.project)
	for range limit {
		require.NoError(t, slot.acquire(context.Background(), "", nil))
	}
	// Cleanup must release blocked launches even if an assertion fails.
	released := false
	release := func() {
		if !released {
			released = true
			for range limit {
				slot.release()
			}
		}
	}
	defer release()
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "queued"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		events, _ := f.store.ListThreadEvents(th.ID)
		for _, e := range events {
			if strings.HasPrefix(e.Content, "Queued:") {
				return true
			}
		}
		return false
	}, time.Second, time.Millisecond)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.ThreadModel, p.ThreadPermissionMode = "fresh-default", "default"
	require.NoError(t, f.store.SaveProject(p))
	release()
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	launches := f.agent.Launches()
	assert.Equal(t, "default-model", launches[0].Model, "the project's later default does not reach a thread that already started")
	assert.Equal(t, "auto", launches[0].PermissionMode)
}

func TestWorkerHandoffUsesConfiguredModelNotLastObservedModel(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Init("observed-model")
		turn.Say("done", 1, 1)
		return nil
	})
	f.project.ThreadModel = "project-default"
	require.NoError(t, f.store.SaveProject(f.project))
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "handoff"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	cmd, err := f.threads.Handoff(th.ID)
	require.NoError(t, err)
	assert.Contains(t, cmd, "--model project-default", "the thread's model was copied from the project when it started")

	_, err = f.threads.SetModel(context.Background(), th.ID, "chosen-override")
	require.NoError(t, err)
	cmd, err = f.threads.Handoff(th.ID)
	require.NoError(t, err)
	assert.Contains(t, cmd, "--model chosen-override")
	assert.NotContains(t, cmd, "observed-model")

	_, err = f.threads.SetModel(context.Background(), th.ID, "")
	require.NoError(t, err)
	cmd, err = f.threads.Handoff(th.ID)
	require.NoError(t, err)
	assert.NotContains(t, cmd, "--model", "empty is the profile's own default model")
	assert.NotContains(t, cmd, "observed-model")
}

func TestWorkerModelOverrideIsIndependentAndSurvivesSettlement(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Init("actual-reported-model")
		turn.Say("done", 1, 1)
		return nil
	})
	f.project.ThreadModel = "project-model"
	f.project.ThreadPermissionMode = "auto"
	require.NoError(t, f.store.SaveProject(f.project))
	first, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, first.ID, db.ThreadIdle)
	second, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "second"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, second.ID, db.ThreadIdle)

	_, err = f.threads.SetModel(context.Background(), first.ID, " custom-model ")
	require.NoError(t, err, "workers must support independent model selection")
	_, err = f.threads.SetPermissionMode(first.ID, "plan")
	require.NoError(t, err)
	_, err = f.threads.Send(context.Background(), first.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	f.report(t)
	got := waitStatus(t, f.store, first.ID, db.ThreadIdle)
	assert.Equal(t, "custom-model", got.ModelOverride)
	assert.Equal(t, "actual-reported-model", got.Model)
	assert.Equal(t, "actual-reported-model", got.ReportedModel)
	launches := f.agent.Launches()
	assert.Equal(t, "custom-model", launches[len(launches)-1].Model)
	assert.Equal(t, "plan", launches[len(launches)-1].PermissionMode)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	assert.Equal(t, "project-model", p.ThreadModel)
	assert.Equal(t, "auto", p.ThreadPermissionMode)
	sibling, err := f.store.GetThread(second.ID)
	require.NoError(t, err)
	assert.Equal(t, "project-model", sibling.ModelOverride, "a thread's settings are its own copy of the defaults")
	assert.Equal(t, "auto", sibling.PermissionMode)

	// An observed model is history, not a request for the next turn.
	got.Model = "observed-provider-model"
	require.NoError(t, f.store.SaveThread(got))
	_, err = f.threads.SetModel(context.Background(), first.ID, "")
	require.NoError(t, err)
	p.ThreadModel = "new-project-model"
	p.ThreadPermissionMode = "default"
	require.NoError(t, f.store.SaveProject(p))
	// Resetting the mode copies the project's current one; it does not link to it.
	_, err = f.threads.SetPermissionMode(first.ID, "")
	require.NoError(t, err)
	_, err = f.threads.Send(context.Background(), first.ID, "inherit again", Source{}, nil)
	require.NoError(t, err)
	f.report(t)
	got = waitStatus(t, f.store, first.ID, db.ThreadIdle)
	assert.Empty(t, got.ModelOverride)
	assert.Equal(t, "default", got.PermissionMode)
	launches = f.agent.Launches()
	assert.Equal(t, "default-model", launches[len(launches)-1].Model, "empty is the connection's default, not the project's")
	assert.Equal(t, "default", launches[len(launches)-1].PermissionMode)
}

func TestWorkerReportedModelDoesNotUseLaunchFallback(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("done", 1, 1)
		return nil
	})
	f.project.ThreadModel = "configured-alias"
	require.NoError(t, f.store.SaveProject(f.project))
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "check model"})
	require.NoError(t, err)
	f.report(t)
	got := waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Equal(t, "configured-alias", got.Model)
	assert.Empty(t, got.ReportedModel)
}

func TestThreadEffortIsItsOwnAndOverridesPerTurn(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	f.project.ThreadEffort = "medium"
	require.NoError(t, f.store.SaveProject(f.project))
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "work"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Equal(t, "medium", f.agent.Launches()[0].Effort)
	_, err = f.threads.SetEffort(th.ID, "high")
	require.NoError(t, err)
	_, err = f.threads.Send(context.Background(), th.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Equal(t, "high", f.agent.Launches()[1].Effort)
	_, err = f.threads.SetEffort(th.ID, "")
	require.NoError(t, err)
	_, err = f.threads.Send(context.Background(), th.ID, "inherit", Source{}, nil)
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Empty(t, f.agent.Launches()[2].Effort, "empty is the endpoint's default, not the project's")
	_, err = f.threads.SetEffort(th.ID, "invalid")
	require.Error(t, err)
}

func TestWorkerProfileIsPinnedAtStartAndResetCopiesTheProjects(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	work := filepath.Join(t.TempDir(), "work.json")
	require.NoError(t, os.WriteFile(work, []byte(`{"env":{"X":"profile"},"permissions":{"allow":["Read"],"additionalDirectories":["/data"]}}`), 0600))
	f.threads.env = profiles{settings: work}
	f.project.ThreadProfile = "work"
	require.NoError(t, f.store.SaveProject(f.project))
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "profile"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	spec := f.agent.Launches()[0]
	data, err := os.ReadFile(spec.SettingsPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"X":"profile"`)
	assert.Contains(t, string(data), `"allow":["Read","Read(//`)
	assert.Contains(t, string(data), `/data`)
	assert.Contains(t, string(data), f.threads.layout.MemoryDir(f.project.ID))
	require.NotNil(t, th.ProfileOverride)
	assert.Equal(t, "work", *th.ProfileOverride)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.ThreadProfile, p.ThreadModel = "other", "other-model"
	require.NoError(t, f.store.SaveProject(p))
	cmd, err := f.threads.Handoff(th.ID)
	require.NoError(t, err)
	assert.Contains(t, cmd, "tb profile work", "a later project default does not move the thread")
	saved, err := f.threads.SetWorkerProfile(context.Background(), th.ID, "", false)
	require.NoError(t, err)
	require.NotNil(t, saved.ProfileOverride)
	assert.Empty(t, *saved.ProfileOverride)
	cmd, err = f.threads.Handoff(th.ID)
	require.NoError(t, err)
	assert.Contains(t, cmd, "tb profile default")
	saved, err = f.threads.SetWorkerProfile(context.Background(), th.ID, "", true)
	require.NoError(t, err)
	require.NotNil(t, saved.ProfileOverride)
	assert.Equal(t, "other", *saved.ProfileOverride, "reset copies the project's current profile")
	assert.Equal(t, "other-model", saved.ModelOverride)
	_, err = f.threads.SetWorkerProfile(context.Background(), th.ID, "missing", false)
	assert.Error(t, err)
}

func TestWorkerCanLeaveUnavailableProfileWithoutLauncher(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "work"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	f.project.ThreadProfile = "tb-only"
	require.NoError(t, f.store.SaveProject(f.project))
	_, err = f.threads.SetWorkerProfile(context.Background(), th.ID, "other", false)
	require.ErrorIs(t, err, ErrNoProfiles)
	got, err := f.threads.SetWorkerProfile(context.Background(), th.ID, "", false)
	require.NoError(t, err)
	require.NotNil(t, got.ProfileOverride)
	assert.Empty(t, *got.ProfileOverride)
	_, err = f.threads.Send(context.Background(), th.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}

// Claude Code loads the skills of a project's other directories only when it
// is launched with --add-dir; the settings' additionalDirectories just widen
// the file tools (script/probe/cc-skill-dirs.sh, Claude Code 2.1.337).
func TestWorkerLaunchAddsTheProjectsOtherDirectories(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	other := realTempDir(t)
	f.project.Repos = append(f.project.Repos, db.Repo{Path: other})
	require.NoError(t, f.store.SaveProject(f.project))

	worker, err := f.threads.Start(t.Context(), f.project, StartSpec{Task: "review"})
	require.NoError(t, err)
	f.report(t)
	waitStatus(t, f.store, worker.ID, db.ThreadIdle)

	launches := f.agent.Launches()
	require.Len(t, launches, 1)
	assert.Equal(t, []string{other}, launches[0].AddDirs, "the other directory, not the thread's own")
	settings, err := os.ReadFile(launches[0].SettingsPath)
	require.NoError(t, err)
	assert.Contains(t, string(settings), `"additionalDirectories"`)
	assert.Contains(t, string(settings), other, "the settings still grant it")

	folder, err := f.startFolder(realTempDir(t), FolderThreadSpec{Task: "review"})
	require.NoError(t, err)
	waitStatus(t, f.store, folder.ID, db.ThreadIdle)
	launches = f.agent.Launches()
	require.Len(t, launches, 2)
	assert.Empty(t, launches[1].AddDirs, "a folder session belongs to no project directories")
}
