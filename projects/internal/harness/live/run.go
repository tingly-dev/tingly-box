package live

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Options say where the binaries are and where the run lives.
type Options struct {
	// TB is the tingly-box binary that serves the model (`tingly-box vmodel`).
	TB string
	// Projects is the tingly-project binary to run the server with.
	Projects string
	// WorkDir holds the run (repository, data, homes, logs, capture); empty
	// makes <Root>/<journey>-<time>.
	WorkDir string
	// Root holds the runs made without WorkDir; empty is DefaultRoot().
	Root string
	// Keep leaves the work directory after a passing run (a failing run is
	// always kept).
	Keep bool
	// Out receives progress; nil discards it.
	Out io.Writer
	// CoverDir, when set, is the server's GOCOVERDIR: a tingly-project built
	// with -cover writes its coverage there (see `harness run --cover-dir`).
	CoverDir string
}

// Result is the outcome of one journey.
type Result struct {
	Journey  string
	WorkDir  string
	Failures []string
	Script   *ScriptReport
}

func (r *Result) OK() bool { return len(r.Failures) == 0 }

func (r *Result) fail(format string, args ...any) {
	r.Failures = append(r.Failures, fmt.Sprintf(format, args...))
}

// Run plays a journey against the real server and CLI.
func Run(ctx context.Context, j *Journey, o Options) (res *Result, err error) {
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	timeout, err := j.timeout()
	if err != nil {
		return nil, err
	}
	dir, err := newRunDir(o, j.Name)
	if err != nil {
		return nil, err
	}
	res = &Result{Journey: j.Name, WorkDir: dir}
	defer func() {
		if err == nil && res.OK() && !o.Keep {
			_ = os.RemoveAll(dir)
		}
	}()
	for _, w := range dirtyAncestors(dir) {
		fmt.Fprintf(out, "warning: %s exists above the work directory; Claude Code will put it into every request (use --work-dir under a clean path such as /dev/shm)\n", w)
	}

	w, err := newWorld(dir, j)
	if err != nil {
		return nil, err
	}
	if o.CoverDir != "" {
		if w.coverDir, err = filepath.Abs(o.CoverDir); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(w.coverDir, 0o755); err != nil {
			return nil, err
		}
	}
	stopModel, modelURL, err := w.startModelFile(ctx, o.TB, filepath.Join(dir, "model.yaml"), j.ModelID(), filepath.Join(dir, "capture"))
	if err != nil {
		return nil, err
	}
	defer stopModel()
	stopProjects, projectsURL, err := w.startProjectsRetrying(ctx, o.Projects)
	if err != nil {
		return nil, err
	}
	defer stopProjects()
	fmt.Fprintf(out, "journey %s: model %s, projects %s, work dir %s\n", j.Name, modelURL, projectsURL, dir)

	m := &model{api: newAPI(modelURL), id: j.ModelID()}
	p := &projects{api: newAPI(projectsURL), claudeDir: filepath.Join(w.home, ".claude")}
	if err := p.setup(ctx, j, w.repo, modelURL); err != nil {
		return nil, err
	}
	if err := writeMeta(dir, RunMeta{Journey: j.Name, Started: time.Now().UTC(), ProjectID: p.project.ID}); err != nil {
		return nil, err
	}
	live := p.watch(ctx)

	var inv invariants
	for i, a := range j.Steps {
		stepCtx, cancel := context.WithTimeout(ctx, timeout)
		note, err := act(stepCtx, p, m, a, timeout)
		cancel()
		inv.check(ctx, p, fmt.Sprintf("step %d %s", i+1, a))
		if err != nil {
			fmt.Fprintf(out, "  ✗ %d %s: %v\n", i+1, a, err)
			res.fail("step %d %s: %v", i+1, a, err)
			break
		}
		if note != "" {
			note = " (" + note + ")"
		}
		fmt.Fprintf(out, "  ✓ %d %s%s\n", i+1, a, note)
	}
	if res.OK() {
		settleCtx, cancel := context.WithTimeout(ctx, timeout)
		if err := p.settle(settleCtx); err != nil {
			res.fail("%v", err)
		}
		cancel()
		for _, f := range expectations(ctx, p, j.Expect) {
			res.fail("expect: %s", f)
		}
		for _, f := range p.forkedSessionsUnchanged() {
			res.fail("expect: %s", f)
		}
	}
	for _, want := range j.Expect.NextPrompts {
		if !live.suggested(want) {
			res.fail("expect: no next-prompt suggestion contains %q (saw %q)", want, live.suggestions())
		}
	}
	inv.check(ctx, p, "the end")
	for _, f := range inv.fails {
		res.fail("%s", f)
	}
	report, err := m.finish(ctx)
	if err != nil {
		res.fail("finish script: %v", err)
	} else {
		res.Script = report
		for _, f := range report.Failures {
			where := strings.Trim(f.Track+"."+f.Step, ".")
			if f.Seq > 0 {
				where += fmt.Sprintf(" (request %d)", f.Seq)
			}
			res.fail("model %s %s: %s", f.Kind, where, f.Detail)
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(out, "  warn model %s %s: %s\n", w.Kind, w.Track, w.Detail)
		}
	}
	return res, nil
}

func act(ctx context.Context, p *projects, m *model, a Action, timeout time.Duration) (string, error) {
	switch {
	case a.Say != "":
		_, err := p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+p.project.MainThreadID+"/messages", map[string]string{"content": a.Say}, nil)
		return "", err
	case a.Message != nil:
		t, err := p.thread(ctx, a.Message.Thread)
		if err != nil {
			return "", err
		}
		_, err = p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+t.ID+"/messages", map[string]string{"content": a.Message.Content, "mode": a.Message.Mode}, nil)
		return "", err
	case a.Approve != nil:
		return p.respond(ctx, a.Approve.Thread, "approval", map[string]any{"allow": true, "scope": scopeOr(a.Approve.Scope)})
	case a.Deny != nil:
		return p.respond(ctx, a.Deny.Thread, "approval", map[string]any{"allow": false, "scope": scopeOr(a.Deny.Scope)})
	case a.Answer != nil:
		return p.respond(ctx, a.Answer.Thread, "ask", map[string]any{"allow": true, "answer": a.Answer.Text})
	case a.Wait != nil:
		return "", p.waitStatus(ctx, a.Wait.Thread, a.Wait.Status)
	case a.Served != "":
		return "", m.wait(ctx, "served", a.Served, timeout)
	case a.Reached != "":
		return "", m.wait(ctx, "reached", a.Reached, timeout)
	case a.StartSuggestions != nil:
		return p.startSuggestions(ctx, a.StartSuggestions.Indexes)
	case a.Choose != nil:
		return p.choose(ctx, *a.Choose)
	case a.Settle:
		return "", p.settle(ctx)
	case a.RunSchedule:
		return p.runSchedule(ctx)
	case a.Stop != "":
		return "", p.threadAction(ctx, a.Stop, "stop")
	case a.Retry != "":
		return "", p.threadAction(ctx, a.Retry, "retry")
	case a.Fork != "":
		return p.fork(ctx, a.Fork)
	case a.Set != nil:
		return "", p.setThread(ctx, *a.Set)
	}
	return "", m.signal(ctx, a.Signal)
}

func expectations(ctx context.Context, p *projects, e Expect) []string {
	var fails []string
	ths, err := p.threads(ctx)
	if err != nil {
		return []string{err.Error()}
	}
	if e.Threads != nil && len(ths) != *e.Threads {
		fails = append(fails, fmt.Sprintf("%d threads, want %d", len(ths), *e.Threads))
	}
	for title, want := range e.Thread {
		var got *thread
		for i := range ths {
			if ths[i].Title == title {
				got = &ths[i]
			}
		}
		if got == nil {
			fails = append(fails, "no thread "+quote(title))
			continue
		}
		if want.Status != "" && got.Status != want.Status {
			fails = append(fails, fmt.Sprintf("%s is %s, want %s", quote(title), got.Status, want.Status))
		}
		if want.CommitsAhead != nil && got.CommitsAhead != *want.CommitsAhead {
			fails = append(fails, fmt.Sprintf("%s is %d commits ahead, want %d", quote(title), got.CommitsAhead, *want.CommitsAhead))
		}
		if want.BranchPrefix != "" && !strings.HasPrefix(got.Branch, want.BranchPrefix) {
			fails = append(fails, fmt.Sprintf("%s is on branch %q, want prefix %q", quote(title), got.Branch, want.BranchPrefix))
		}
		if len(want.Files) > 0 {
			fails = append(fails, p.filesShown(ctx, "/api/v1/projects/threads/"+got.ID+"/files", quote(title), want.Files)...)
		}
		if len(want.Events) > 0 {
			evs, err := p.events(ctx, got.ID)
			if err != nil {
				return append(fails, err.Error())
			}
			fails = append(fails, countEvents(quote(title), evs, want.Events)...)
		}
	}
	if len(e.ConversationEvents) > 0 {
		evs, err := p.events(ctx, p.project.MainThreadID)
		if err != nil {
			return append(fails, err.Error())
		}
		fails = append(fails, countEvents("the conversation", evs, e.ConversationEvents)...)
	}
	if len(e.Files) > 0 {
		fails = append(fails, p.filesShown(ctx, "/api/v1/projects/"+p.project.ID+"/files", "the project", e.Files)...)
	}
	if len(e.MemoryContains) > 0 {
		all, err := p.memory(ctx)
		if err != nil {
			return append(fails, err.Error())
		}
		for _, want := range e.MemoryContains {
			if !strings.Contains(all, want) {
				fails = append(fails, fmt.Sprintf("no memory file contains %q", want))
			}
		}
	}
	if len(e.ConversationContains) > 0 {
		evs, err := p.events(ctx, p.project.MainThreadID)
		if err != nil {
			return append(fails, err.Error())
		}
		var said []string
		for _, ev := range evs {
			if ev.Kind == "assistant" {
				said = append(said, ev.Content)
			}
		}
		all := strings.Join(said, "\n")
		for _, want := range e.ConversationContains {
			if !strings.Contains(all, want) {
				fails = append(fails, fmt.Sprintf("the coordinator never said %q", want))
			}
		}
	}
	return fails
}

func (p *projects) waitHealthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return poll(ctx, "the projects server", func() (bool, string, error) {
		_, err := p.do(ctx, http.MethodGet, "/api/v1/health", nil, nil)
		return err == nil, fmt.Sprint(err), nil
	})
}

// connection is the Projects model setting for a model server: a fake key.
func connection(modelURL string) map[string]string {
	return map[string]string{"api_style": "anthropic", "base_url": modelURL, "api_key": "sk-ant-harness-fake", "default_model": "harness-model"}
}

func scopeOr(scope string) string {
	if scope == "" {
		return "once"
	}
	return scope
}

// countEvents checks the least numbers of events by kind.
func countEvents(where string, evs []event, want map[string]int) []string {
	got := map[string]int{}
	for _, ev := range evs {
		got[ev.Kind]++
	}
	var fails []string
	for kind, n := range want {
		if got[kind] < n {
			fails = append(fails, fmt.Sprintf("%s has %d %s events, want at least %d", where, got[kind], kind, n))
		}
	}
	sort.Strings(fails)
	return fails
}

// setup points Projects at the model and creates the journey's project.
func (p *projects) setup(ctx context.Context, j *Journey, repo, modelURL string) error {
	if err := p.waitHealthy(ctx); err != nil {
		return err
	}
	if _, err := p.do(ctx, http.MethodPut, "/api/v1/settings", connection(modelURL), nil); err != nil {
		return err
	}
	if _, err := p.do(ctx, http.MethodPost, "/api/v1/projects", map[string]any{"name": j.Project.Name, "goal": j.Project.Goal, "repos": []string{repo}}, &p.project); err != nil {
		return err
	}
	if j.Project.PromptSuggestions {
		if _, err := p.do(ctx, http.MethodPatch, "/api/v1/projects/"+p.project.ID, map[string]bool{"prompt_suggestions": true}, nil); err != nil {
			return err
		}
	}
	if j.Project.Instructions != "" {
		if _, err := p.do(ctx, http.MethodPatch, "/api/v1/projects/"+p.project.ID, map[string]string{"instructions": j.Project.Instructions}, nil); err != nil {
			return err
		}
	}
	return nil
}

// world is the run's directory: homes, repository, data, logs.
type world struct {
	dir, home, repo, data string
	// coverDir is the server's GOCOVERDIR (empty: none).
	coverDir string
}

func worldAt(dir string) *world {
	return &world{dir: dir, home: filepath.Join(dir, "home"), repo: filepath.Join(dir, "repo"), data: filepath.Join(dir, "data")}
}

func newWorld(dir string, j *Journey) (*world, error) {
	w := worldAt(dir)
	if err := w.ensure(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(w.repo, 0o755); err != nil {
		return nil, err
	}
	files := j.Project.Files
	if len(files) == 0 {
		files = map[string]string{"README.md": j.Project.Name + "\n"}
	}
	for name, body := range files {
		path := filepath.Join(w.repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return nil, err
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = w.repo, w.env()
		if b, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("git %s: %v: %s", args[0], err, b)
		}
	}
	model, err := yaml.Marshal(j.modelWithDefaults())
	if err != nil {
		return nil, err
	}
	return w, os.WriteFile(filepath.Join(dir, "model.yaml"), model, 0o644)
}

// ensure makes the directories the environment points at.
func (w *world) ensure() error {
	for _, d := range []string{filepath.Join(w.home, ".claude"), w.data, filepath.Join(w.dir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(w.dir, "run"), 0o700); err != nil {
		return err
	}
	onboarding := filepath.Join(w.home, ".claude.json")
	if _, err := os.Stat(onboarding); os.IsNotExist(err) {
		return os.WriteFile(onboarding, []byte(`{"hasCompletedOnboarding":true}`), 0o644)
	}
	return nil
}

// env is a fresh environment: nothing of the user's HOME, Claude Code config
// or credentials reaches the server or the CLIs it starts, and everything
// they write (Claude Code's config, sessions and sockets, temp files, the
// Projects database, worktrees) stays in the run directory.
func (w *world) env() []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + w.home,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(w.home, ".claude"),
		"TINGLY_PROJECT_HOME=" + w.data,
		"TMPDIR=" + filepath.Join(w.dir, "tmp"),
		// Claude Code binds its peer socket under $XDG_RUNTIME_DIR/cc-socks
		// (else /tmp/cc-socks, shared with the user's own sessions).
		"XDG_RUNTIME_DIR=" + filepath.Join(w.dir, "run"),
		"XDG_CONFIG_HOME=" + filepath.Join(w.home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(w.home, ".cache"),
		"XDG_DATA_HOME=" + filepath.Join(w.home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(w.home, ".local", "state"),
		"LANG=C.UTF-8", "NO_PROXY=*", "no_proxy=*",
		"GIT_AUTHOR_NAME=harness", "GIT_AUTHOR_EMAIL=harness@example.com",
		"GIT_COMMITTER_NAME=harness", "GIT_COMMITTER_EMAIL=harness@example.com",
		"DISABLE_TELEMETRY=1", "DISABLE_AUTOUPDATER=1", "DISABLE_ERROR_REPORTING=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	}
}

func (w *world) log(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(w.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// startModelFile runs `tingly-box vmodel` on a definition file, every model
// id answered by definition id, and returns its URL from the readiness line.
func (w *world) startModelFile(ctx context.Context, tb, file, id, captureDir string) (func(), string, error) {
	logf, err := w.log("vmodel.log")
	if err != nil {
		return nil, "", err
	}
	args := []string{"vmodel", "--config", file, "--fallback", id, "--json"}
	if captureDir != "" {
		args = append(args, "--capture", captureDir)
	}
	cmd := exec.CommandContext(ctx, tb, args...)
	ownGroup(cmd)
	cmd.Env, cmd.Stderr = w.env(), logf
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, "", fmt.Errorf("start %s vmodel: %w", tb, err)
	}
	stop := func() { terminate(cmd); logf.Close() }
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
		_, _ = io.Copy(logf, stdout)
	}()
	select {
	case line := <-ready:
		var r struct {
			URL     string   `json:"url"`
			Scripts []string `json:"scripts"`
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil || r.URL == "" {
			stop()
			return nil, "", fmt.Errorf("%s vmodel did not start (is it a tingly-box with kind: script? see %s): %q", tb, filepath.Join(w.dir, "vmodel.log"), strings.TrimSpace(line))
		}
		return stop, r.URL, nil
	case <-time.After(30 * time.Second):
		stop()
		return nil, "", errors.New("tingly-box vmodel did not report ready in 30s")
	}
}

// startProjectsRetrying starts the server on a free port and waits until it
// answers. The port is free when picked but another process can take it
// before the server binds it (parallel runs, a CI check); that start is
// retried on a new port.
func (w *world) startProjectsRetrying(ctx context.Context, bin string) (func(), string, error) {
	for attempt := 1; ; attempt++ {
		stop, url, err := w.startProjects(ctx, bin, 0)
		if err != nil {
			return nil, "", err
		}
		err = (&projects{api: newAPI(url)}).waitHealthy(ctx)
		if err == nil {
			return stop, url, nil
		}
		stop()
		log, _ := os.ReadFile(filepath.Join(w.dir, "server.log"))
		if attempt == 3 || !strings.Contains(string(log), "address already in use") {
			return nil, "", err
		}
	}
}

// startProjects runs `tingly-project serve` on port (0: a free one).
func (w *world) startProjects(ctx context.Context, bin string, port int) (func(), string, error) {
	if port == 0 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, "", err
		}
		port = l.Addr().(*net.TCPAddr).Port
		l.Close()
	}
	logf, err := w.log("server.log")
	if err != nil {
		return nil, "", err
	}
	cmd := exec.CommandContext(ctx, bin, "serve", "--port", strconv.Itoa(port), "--data-dir", w.data)
	ownGroup(cmd)
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.Dir = w.env(), logf, logf, w.dir
	if w.coverDir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+w.coverDir)
	}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, "", fmt.Errorf("start %s: %w", bin, err)
	}
	return func() { terminate(cmd); logf.Close() }, "http://127.0.0.1:" + strconv.Itoa(port), nil
}

// dirtyAncestors are the CLAUDE.md files and .claude directories above dir:
// Claude Code walks up from its working directory and embeds them.
func dirtyAncestors(dir string) []string {
	var found []string
	for d := filepath.Dir(dir); ; d = filepath.Dir(d) {
		for _, name := range []string{"CLAUDE.md", ".claude"} {
			if _, err := os.Stat(filepath.Join(d, name)); err == nil {
				found = append(found, filepath.Join(d, name))
			}
		}
		if parent := filepath.Dir(d); parent == d {
			return found
		}
	}
}
