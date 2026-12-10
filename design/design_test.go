package design

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

func newTestApp(t *testing.T, opts Options) *App {
	t.Helper()
	app, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	return app
}

func evaluation(source string) EvaluateRequest {
	return EvaluateRequest{Target: "canvas", Key: "edit-1", Source: source, Input: json.RawMessage(`{"title":"before"}`)}
}

func TestEvaluateThenCommit(t *testing.T) {
	app := newTestApp(t, Options{})
	result, err := app.Evaluate(context.Background(), evaluation(`input.title = "after"; design.writeback(input); return {title: input.title};`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Writeback == nil || string(result.Output) != `{"title":"after"}` {
		t.Fatalf("result: %+v", result)
	}
	if _, err := app.Read(context.Background(), "canvas"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("evaluation wrote data: %v", err)
	}
	d, err := app.Commit(context.Background(), *result.Writeback)
	if err != nil || d.Revision != 1 || string(d.Payload) != `{"title":"after"}` {
		t.Fatalf("commit: %+v %v", d, err)
	}
}

func TestEvaluationFailureNeverReturnsWriteback(t *testing.T) {
	app := newTestApp(t, Options{ScriptTimeout: 20 * time.Millisecond})
	for _, source := range []string{
		`design.writeback(input); throw new Error("failed");`,
		`design.writeback(input); while (true) {}`,
		`design.writeback(input); design.writeback(input);`,
		`design.writeback(input); const x = {}; x.self = x; return x;`,
		`design.writeback(undefined);`,
		`design.writeback(input); return Promise.resolve(input);`,
		`return {toJSON() { while (true) {} }};`,
		`return { title: ;`,
		`}); 42; //`,
	} {
		t.Run(source, func(t *testing.T) {
			result, err := app.Evaluate(context.Background(), evaluation(source))
			if err == nil || result.Writeback != nil {
				t.Fatalf("failure leaked proposal: %+v %v", result, err)
			}
			if _, err := app.Read(context.Background(), "canvas"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("failure wrote data: %v", err)
			}
		})
	}
}

func TestEvaluationCancellationAndIsolation(t *testing.T) {
	app := newTestApp(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.Evaluate(ctx, evaluation(`while (true) {}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
	if _, err := app.Evaluate(context.Background(), evaluation(`globalThis.leaked = true; return 1;`)); err != nil {
		t.Fatal(err)
	}
	result, err := app.Evaluate(context.Background(), evaluation(`return {leaked: typeof leaked, require: typeof require, process: typeof process};`))
	if err != nil || string(result.Output) != `{"leaked":"undefined","require":"undefined","process":"undefined"}` {
		t.Fatalf("isolation: %s %v", result.Output, err)
	}
	req := evaluation(`return input;`)
	req.Source = strings.Repeat(" ", MaxScriptBytes+1)
	if _, err := app.Evaluate(context.Background(), req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("size: %v", err)
	}
}

type recordingRunner struct {
	req      agentboot.RunRequest
	prompter agentboot.Prompter
	sink     agentboot.MessageSink
}

func (r *recordingRunner) Run(_ context.Context, req agentboot.RunRequest, p agentboot.Prompter, sink agentboot.MessageSink) (*agentboot.Result, error) {
	r.req, r.prompter, r.sink = req, p, sink
	if sink != nil {
		sink("from shared runner")
	}
	return &agentboot.Result{Output: "done"}, nil
}

type testPrompter struct{ denyPrompter }

func TestRunAgentUsesSharedRunnerAndPerCallPrompter(t *testing.T) {
	ctx := context.Background()
	if _, err := newTestApp(t, Options{}).RunAgent(ctx, agentboot.RunRequest{}, nil, nil); !errors.Is(err, ErrAgentUnavailable) {
		t.Fatal(err)
	}
	runner := &recordingRunner{}
	app := newTestApp(t, Options{Agents: runner})
	req := agentboot.RunRequest{ProjectPath: "/host/worktree", Prompt: "make a proposal", Opts: agentboot.ExecutionOptions{SessionID: "existing", Resume: true}}
	p := &testPrompter{}
	var message any
	result, err := app.RunAgent(ctx, req, p, func(v any) { message = v })
	if err != nil || result.Output != "done" || runner.req.Opts.SessionID != "existing" || runner.req.ProjectPath != req.ProjectPath || runner.prompter != p || message != "from shared runner" {
		t.Fatalf("delegation: %+v %v", runner, err)
	}
	if _, err := app.RunAgent(ctx, req, nil, nil); err != nil {
		t.Fatal(err)
	}
	approval, err := runner.prompter.OnApproval(ctx, agentboot.ApprovalRequestEvent{})
	if err != nil || approval.Approved {
		t.Fatalf("missing prompter must deny: %+v %v", approval, err)
	}
	if _, err := app.Read(ctx, "canvas"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("agent output wrote data: %v", err)
	}
}
