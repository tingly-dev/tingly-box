package project

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func (g *gatedFixture) coordinator() *Coordinator {
	return &Coordinator{store: g.store, layout: g.threads.layout, hub: g.threads.hub, threads: g.threads}
}

func (g *gatedFixture) startThreadTool(t *testing.T, c *Coordinator, task string) (string, startThreadResult) {
	t.Helper()
	p, err := g.store.GetProject(g.project.ID)
	require.NoError(t, err)
	in, _ := json.Marshal(map[string]string{"title": "Do " + task, "task": task})
	res, err := c.startThreadTool(context.Background(), ToolCall{Project: p, Input: in})
	require.NoError(t, err)
	require.False(t, res.IsError)
	return res.Content[0].(*mcp.TextContent).Text, res.StructuredContent.(startThreadResult)
}

// start_thread says whether the thread started or waits for the project's
// thread concurrency limit, and where it stands; the coordinator's views of
// the thread say queued with its place until it starts by itself.
func TestStartThreadReportsQueuedPastTheLimitAndTheThreadStartsByItself(t *testing.T) {
	g := newGatedFixture(t)
	g.setLimit(t, 1)
	c := g.coordinator()

	text, res := g.startThreadTool(t, c, "a")
	assert.Equal(t, "started", res.State)
	assert.True(t, strings.HasPrefix(text, "started thread #1"), text)
	g.expectStarted(t, "a")

	text, res = g.startThreadTool(t, c, "b")
	assert.Equal(t, "queued", res.State)
	assert.Equal(t, 1, res.Position)
	assert.Contains(t, text, "queued thread #2")
	assert.Contains(t, text, "it has not started")
	assert.Contains(t, text, "1/1 threads running in this project (its thread concurrency limit), position 1 of 1 in line")
	assert.Contains(t, text, "starts on its own")

	_, res = g.startThreadTool(t, c, "c")
	assert.Equal(t, "queued", res.State)
	assert.Equal(t, 2, res.Position)

	p, _ := g.store.GetProject(g.project.ID)
	list, err := c.listThreads(p, "queued", "", 0)
	require.NoError(t, err)
	assert.Contains(t, list, `"Do b" status=queued(position 1 of 2 in line, 1/1 threads running; starts on its own)`)
	assert.Contains(t, list, `"Do c" status=queued(position 2 of 2 in line`)
	assert.NotContains(t, list, `"Do a"`, "a running thread is not queued")

	threads, _ := g.store.ListThreads(p.ID)
	g.threads.Annotate(threads)
	prompt := coordinatorSystemPrompt(g.threads.layout, p, threads, threads[0].CreatedAt)
	assert.Contains(t, prompt, "status=queued: the thread has not started because the project's thread concurrency limit is reached")
	for _, th := range threads {
		if th.Title == "Do c" {
			require.NotNil(t, th.Queue, "the API shows where the thread waits")
			assert.Equal(t, db.ThreadQueue{Position: 2, Waiting: 2, Running: 1, Limit: 1}, *th.Queue)
		}
	}

	g.finish("a")
	g.expectStarted(t, "b")
	list, _ = c.listThreads(p, "", "Do c", 0)
	assert.Contains(t, list, "status=queued(position 1 of 1 in line", "c moved up")
	g.finish("b")
	g.expectStarted(t, "c")
	g.finish("c")
}

// A turn whose Claude Code process exits says so with the exit code and what
// it printed, in the failed card and the coordinator's report.
func TestFailedTurnShowsTheCrashReason(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		return &agentboot.ProcessError{AgentType: agentboot.AgentTypeClaude, ExitCode: 1, Err: errors.New("exit status 1"),
			Stderr: "Error: Session ID 8889b3fb is already in use.\n"}
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "crash"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)
	got, _ := f.store.GetThread(th.ID)
	assert.Equal(t, "Failed: Claude Code exited with code 1: Error: Session ID 8889b3fb is already in use.", got.WaitReason)
	r := <-f.reports
	assert.Equal(t, ReportFailed, r.Kind)
	assert.Equal(t, "Claude Code exited with code 1: Error: Session ID 8889b3fb is already in use.", r.Text)
}

func TestCrashTextWithoutStderrSaysSo(t *testing.T) {
	assert.Equal(t, "Claude Code exited with code 1 and printed no reason",
		crashText(&agentboot.ProcessError{ExitCode: 1, Err: errors.New("exit status 1")}))
	assert.Equal(t, "Claude Code stopped before the turn finished (process exited: exit status 2; stderr: boom)",
		crashText(&agentboot.SessionTerminatedError{Reason: "process exited: exit status 2; stderr: boom", ProcessFailure: true}))
	assert.Equal(t, "other", crashText(errors.New("other")))
}
