package infer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-infer/setup"
)

// JobState is the lifecycle of an install job.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobCanceled  JobState = "canceled"
)

func (s JobState) terminal() bool { return s == JobSucceeded || s == JobFailed || s == JobCanceled }

// InferJob is a snapshot of one install.
type InferJob struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	ModelID    string     `json:"model_id"`
	State      JobState   `json:"state"`
	BytesDone  int64      `json:"bytes_done"`
	BytesTotal int64      `json:"bytes_total"`
	Step       string     `json:"step,omitempty"`
	Error      *APIError  `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// InferJobEvent is one progress event. Done/Total are the current file's bytes;
// BytesDone/BytesTotal are the whole model's. The last event of a job has
// Final set and carries the terminal State (and Error when it failed).
type InferJobEvent struct {
	Seq        int64     `json:"seq"`
	Stage      string    `json:"stage,omitempty"`
	Action     string    `json:"action,omitempty"`
	File       string    `json:"file,omitempty"`
	Done       int64     `json:"done,omitempty"`
	Total      int64     `json:"total,omitempty"`
	FromCache  bool      `json:"from_cache,omitempty"`
	Message    string    `json:"message,omitempty"`
	BytesDone  int64     `json:"bytes_done"`
	BytesTotal int64     `json:"bytes_total"`
	State      JobState  `json:"state"`
	Final      bool      `json:"final,omitempty"`
	Error      *APIError `json:"error,omitempty"`
}

const (
	jobRing          = 256
	progressInterval = 100 * time.Millisecond
	maxRunningJobs   = 2
)

type job struct {
	mu      sync.Mutex
	snap    InferJob
	events  []InferJobEvent
	seq     int64
	subs    map[chan InferJobEvent]struct{}
	cancel  context.CancelFunc
	done    chan struct{}
	perFile map[string]int64
	lastPrg time.Time
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// record appends ev (assigning Seq and totals) and fans it out. Progress
// events are throttled; every other event is kept.
func (j *job) record(ev InferJobEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	model := ev.Stage == string(setup.StageModel)
	if ev.Action == string(setup.ActionProgress) && !ev.Final {
		if model && ev.File != "" {
			j.perFile[ev.File] = ev.Done
		}
		var sum int64
		for _, d := range j.perFile {
			sum += d
		}
		j.snap.BytesDone = sum
		if time.Since(j.lastPrg) < progressInterval {
			return
		}
		j.lastPrg = time.Now()
	}
	if model && ev.File != "" && (ev.Action == string(setup.ActionPresent) || ev.Action == string(setup.ActionFetched)) {
		j.perFile[ev.File] = ev.Total
		var sum int64
		for _, d := range j.perFile {
			sum += d
		}
		j.snap.BytesDone = sum
	}
	j.seq++
	ev.Seq = j.seq
	ev.BytesDone, ev.BytesTotal = j.snap.BytesDone, j.snap.BytesTotal
	if ev.State == "" {
		ev.State = j.snap.State
	}
	if ev.Message != "" || ev.Action != "" {
		j.snap.Step = stepText(ev)
	}
	j.events = append(j.events, ev)
	if len(j.events) > jobRing {
		j.events = j.events[len(j.events)-jobRing:]
	}
	for ch := range j.subs {
		select {
		case ch <- ev:
		default: // a slow reader catches up with ?after= on reconnect
		}
	}
	if ev.Final {
		for ch := range j.subs {
			close(ch)
		}
		j.subs = map[chan InferJobEvent]struct{}{}
	}
}

func stepText(ev InferJobEvent) string {
	if ev.Message != "" {
		return ev.Message
	}
	s := ev.Stage + " " + ev.Action
	if ev.File != "" {
		s += " " + ev.File
	}
	return s
}

func (j *job) snapshot() InferJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snap
}

// Subscribe returns the events after seq still in the ring and a channel of
// later ones, closed after the final event. A finished job returns a closed
// channel.
func (j *job) subscribe(after int64) ([]InferJobEvent, <-chan InferJobEvent, func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var replay []InferJobEvent
	for _, ev := range j.events {
		if ev.Seq > after {
			replay = append(replay, ev)
		}
	}
	ch := make(chan InferJobEvent, 64)
	if j.snap.State.terminal() {
		close(ch)
		return replay, ch, func() {}
	}
	j.subs[ch] = struct{}{}
	return replay, ch, func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if _, ok := j.subs[ch]; ok {
			delete(j.subs, ch)
			close(ch)
		}
	}
}

// InstallRequest starts installing a catalog model.
type InstallRequest struct {
	// ID is the model id requests will use; empty uses the catalog name.
	ID string `json:"id,omitempty"`
}

// Install starts (or joins) the install job for a catalog model. The job
// verifies or downloads the pinned files and runtime, then adds the model to
// the config and reloads the engine.
func (s *Service) Install(ctx context.Context, name string, req InstallRequest) (InferJob, error) {
	if err := s.requireEnabled(); err != nil {
		return InferJob{}, err
	}
	plan, _, err := s.plan(ctx, name)
	if err != nil {
		return InferJob{}, classify(err)
	}
	for _, r := range plan.Runtimes {
		if r.Required && !r.Supported {
			return InferJob{}, &APIError{Code: CodeUnsupported, Message: string(r.Runtime) + " has no build for this computer", Hint: r.Reason}
		}
	}
	id := req.ID
	if id == "" {
		id = name
	}
	s.jobsMu.Lock()
	if running, ok := s.byName[name]; ok {
		s.jobsMu.Unlock()
		return running.snapshot(), nil
	}
	for _, mc := range s.Config().Models {
		if mc.ID == id && mc.Catalog != name {
			s.jobsMu.Unlock()
			return InferJob{}, &APIError{Code: CodeConflict, Message: "model id " + id + " is already used", Hint: "Pick another id."}
		}
	}
	var total int64
	for _, f := range plan.Files {
		total += f.Size
	}
	jctx, cancel := context.WithCancel(s.baseCtx)
	j := &job{
		snap:    InferJob{ID: newJobID(), Name: name, ModelID: id, State: JobQueued, BytesTotal: total, StartedAt: time.Now()},
		subs:    map[chan InferJobEvent]struct{}{},
		cancel:  cancel,
		done:    make(chan struct{}),
		perFile: map[string]int64{},
	}
	s.jobs[j.snap.ID] = j
	s.byName[name] = j
	s.jobsMu.Unlock()

	go s.runJob(jctx, j, plan)
	return j.snapshot(), nil
}

func (s *Service) runJob(ctx context.Context, j *job, plan *setup.ModelPlan) {
	defer close(j.done)
	defer j.cancel()
	finish := func(state JobState, e *APIError) {
		j.mu.Lock()
		j.snap.State = state
		j.snap.Error = e
		now := time.Now()
		j.snap.EndedAt = &now
		j.mu.Unlock()
		j.record(InferJobEvent{State: state, Final: true, Error: e})
		s.jobsMu.Lock()
		if s.byName[j.snap.Name] == j {
			delete(s.byName, j.snap.Name)
		}
		s.jobsMu.Unlock()
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		finish(JobCanceled, classify(ctx.Err()))
		return
	}
	j.mu.Lock()
	j.snap.State = JobRunning
	j.mu.Unlock()
	j.record(InferJobEvent{State: JobRunning, Message: "starting"})

	cfg := s.Config()
	opts := s.setupOptions(cfg)
	opts.Progress = func(ev setup.Event) {
		j.record(InferJobEvent{Stage: string(ev.Stage), Action: string(ev.Action), File: ev.Path,
			Done: ev.Done, Total: ev.Total, FromCache: ev.FromCache, Message: ev.Message})
	}
	if _, err := s.installer.Ensure(ctx, plan, opts); err != nil {
		e := classify(err)
		if errors.Is(err, context.Canceled) {
			finish(JobCanceled, e)
		} else {
			finish(JobFailed, e)
		}
		return
	}
	if err := s.addCatalogModel(ctx, j.snap.ModelID, j.snap.Name); err != nil {
		finish(JobFailed, classify(err))
		return
	}
	finish(JobSucceeded, nil)
}

// addCatalogModel records an installed catalog model in the config (once)
// and reloads the engine.
func (s *Service) addCatalogModel(ctx context.Context, id, name string) error {
	return s.mutate(ctx, func(cfg *Config) error {
		for _, mc := range cfg.Models {
			if mc.ID == id {
				return nil // reinstall or repair: keep the operator's options
			}
		}
		cfg.Models = append(cfg.Models, ModelConfig{ID: id, Catalog: name, KeepAlive: "5m"})
		return nil
	})
}

// Job returns a snapshot of the job.
func (s *Service) Job(id string) (InferJob, bool) {
	s.jobsMu.Lock()
	j, ok := s.jobs[id]
	s.jobsMu.Unlock()
	if !ok {
		return InferJob{}, false
	}
	return j.snapshot(), true
}

// Jobs lists every job of this process, newest first.
func (s *Service) Jobs() []InferJob {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	out := make([]InferJob, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j.snapshot())
	}
	for i := 1; i < len(out); i++ {
		for k := i; k > 0 && out[k].StartedAt.After(out[k-1].StartedAt); k-- {
			out[k], out[k-1] = out[k-1], out[k]
		}
	}
	return out
}

// SubscribeJob streams a job's events after seq (see job.subscribe).
func (s *Service) SubscribeJob(id string, after int64) ([]InferJobEvent, <-chan InferJobEvent, func(), bool) {
	s.jobsMu.Lock()
	j, ok := s.jobs[id]
	s.jobsMu.Unlock()
	if !ok {
		return nil, nil, nil, false
	}
	replay, ch, stop := j.subscribe(after)
	return replay, ch, stop, true
}

// CancelJob pauses an install: the download stops and keeps its partial
// files, so installing again resumes.
func (s *Service) CancelJob(id string) (InferJob, bool) {
	s.jobsMu.Lock()
	j, ok := s.jobs[id]
	s.jobsMu.Unlock()
	if !ok {
		return InferJob{}, false
	}
	j.cancel()
	<-j.done
	return j.snapshot(), true
}

func (s *Service) runningJobsByName() map[string]string {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	out := make(map[string]string, len(s.byName))
	for name, j := range s.byName {
		out[name] = j.snap.ID
	}
	return out
}
