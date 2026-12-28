package benchmark

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// ModelPathFunc resolves an installed model path.
type ModelPathFunc func(ctx context.Context, modelID string) (string, error)

// StartModelFunc loads a model and returns a running instance.
type StartModelFunc func(ctx context.Context, modelID, modelPath string) (pluginapi.RunningModel, error)

// StopModelFunc unloads a running instance.
type StopModelFunc func(ctx context.Context, instanceID string) error

// ListRunningFunc lists loaded models.
type ListRunningFunc func(ctx context.Context) ([]pluginapi.RunningModel, error)

// ChatFunc streams a completion.
type ChatFunc func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error)

// Turn is a benchmark's time on this computer.
type Turn struct {
	// Release ends it.
	Release func()
	// Overtaken closes when more important work, such as a chat, starts
	// beside it; nil for never.
	Overtaken <-chan struct{}
}

func (t Turn) overtaken() bool {
	select {
	case <-t.Overtaken:
		return true
	default:
		return false
	}
}

func (t Turn) end() {
	if t.Release != nil {
		t.Release()
	}
}

// Runner executes multi-model workload benchmarks.
type Runner struct {
	ModelPath   ModelPathFunc
	StartModel  StartModelFunc
	StopModel   StopModelFunc
	ListRunning ListRunningFunc
	Chat        ChatFunc
	// Admit, when set, waits until no higher-priority work such as a chat
	// is using this computer (spec §60). Each model is admitted on its own,
	// because loading it unloads the others.
	Admit func(ctx context.Context, waiting func(reason string)) (Turn, error)
	// Measured, when set, gets every measured sample, so placement learns
	// this computer's speeds from benchmarks too (#836).
	Measured func(contracts.BenchmarkSample)
	// Done, when set, gets each job that ran to its end, so its results can
	// be shared when the person chose that (#964).
	Done func(contracts.BenchmarkJob)
	// StartSized starts a model for a sweep (#837), with a window for each
	// of the requests it takes at once.
	StartSized func(ctx context.Context, modelID, modelPath string, window, slots int) (pluginapi.RunningModel, error)
	// StartGuessing starts a model for one request at a time that guesses
	// ahead, or doesn't, whatever the person chose for it (#1337).
	StartGuessing func(ctx context.Context, modelID, modelPath string, window int, guess bool) (pluginapi.RunningModel, error)
	// StartSplit starts a model for one request at a time with that many of
	// its layers on the graphics card, as pluginapi.ModelStartConfig.GPULayers
	// counts them (#1337).
	StartSplit func(ctx context.Context, modelID, modelPath string, window, layers int) (pluginapi.RunningModel, error)
	// ToolsPrompt is what a chat tells a model about its tools, or "" for a
	// model that can't call any (#1337).
	ToolsPrompt func(ctx context.Context, modelID string) string
	// Shape makes a request as a chat would for a model: its chat template
	// may have no system role, or want the tools beside the messages.
	Shape func(ctx context.Context, modelID string, req pluginapi.ChatRequest) pluginapi.ChatRequest
	// CardWatts, when set, is what this computer's graphics cards draw now,
	// or false when none says (#1337).
	CardWatts func(ctx context.Context) (float64, bool)
	// Computers are this computer, first, and the paired ones that can answer
	// with a model now (#1337).
	Computers func(ctx context.Context, modelID string) []Computer
	// MaxSlots is the most requests a model takes at once; 0 for no limit.
	MaxSlots int
	// ModelWindow is the longest window a model has, or 0 when unknown.
	ModelWindow func(ctx context.Context, modelID string) int
	// Fingerprint describes the setup a model runs with; the runner fills
	// in its ID.
	Fingerprint func(ctx context.Context, modelID string, running pluginapi.RunningModel) contracts.BenchmarkFingerprint

	// prompts counts a sweep's prompts, so that none is the same.
	prompts atomic.Int64

	mu   sync.Mutex
	jobs map[string]*contracts.BenchmarkJob
	canc map[string]context.CancelFunc
}

// NewRunner creates an empty job registry.
func NewRunner() *Runner {
	return &Runner{
		jobs: make(map[string]*contracts.BenchmarkJob),
		canc: make(map[string]context.CancelFunc),
	}
}

// ListWorkloads returns the catalog.
func (r *Runner) ListWorkloads() []contracts.BenchmarkWorkload {
	return Workloads()
}

// Start validates and launches a benchmark job.
func (r *Runner) Start(parent context.Context, req contracts.BenchmarkRequest) (*contracts.BenchmarkJob, error) {
	if len(req.ModelIDs) < 1 {
		return nil, fmt.Errorf("select at least one model")
	}
	if len(req.ModelIDs) > 6 {
		return nil, fmt.Errorf("select at most 6 models")
	}
	if req.Sweep != nil {
		if r.StartSized == nil {
			return nil, fmt.Errorf("this computer can't measure several requests at once")
		}
		sweep, err := sweepOf(*req.Sweep)
		if err != nil {
			return nil, err
		}
		req.Sweep = sweep
	}
	if req.Session != nil {
		if r.StartSized == nil {
			return nil, fmt.Errorf("this computer can't measure a long chat")
		}
		session, err := sessionOf(*req.Session)
		if err != nil {
			return nil, err
		}
		req.Session = session
	}
	if req.Guessing && r.StartGuessing == nil {
		return nil, fmt.Errorf("this computer can't measure guessing ahead")
	}
	if req.Offload && r.StartSplit == nil {
		return nil, fmt.Errorf("this computer can't measure a model partly on a graphics card")
	}
	if req.Extras && r.StartSized == nil {
		return nil, fmt.Errorf("this computer can't measure tools and pictures")
	}
	if req.Answers && r.StartSized == nil {
		return nil, fmt.Errorf("this computer can't check a model's answers")
	}
	if req.Together && (r.StartSized == nil || r.Computers == nil) {
		return nil, fmt.Errorf("this computer can't measure several computers together")
	}
	if len(req.WorkloadIDs) == 0 && req.Sweep == nil && req.Session == nil && !req.Guessing && !req.Offload && !req.Extras && !req.Answers && !req.Together {
		for _, w := range Workloads() {
			req.WorkloadIDs = append(req.WorkloadIDs, w.ID)
		}
	}
	var workloads []contracts.BenchmarkWorkload
	for _, id := range req.WorkloadIDs {
		w, ok := WorkloadByID(id)
		if !ok {
			return nil, fmt.Errorf("unknown workload %q", id)
		}
		workloads = append(workloads, w)
	}
	runs := req.Runs
	if runs <= 0 {
		runs = 2
	}
	if runs > 5 {
		runs = 5
	}
	req.Runs = runs

	promptCount := 0
	for _, w := range workloads {
		promptCount += len(w.Prompts)
	}
	// warm-up + measured runs per prompt per model
	stepsPerModel := promptCount*(1+runs) + sweepSteps(req.Sweep, runs) + sessionSteps(req.Session) + guessingSteps(req.Guessing, runs) + offloadSteps(req.Offload, runs) + extrasSteps(req.Extras, runs) + answersSteps(req.Answers) + computersStepsOf(req.Together)
	totalSteps := stepsPerModel * len(req.ModelIDs)

	job := &contracts.BenchmarkJob{
		ID:      uuid.NewString(),
		Status:  contracts.BenchmarkPending,
		Request: req,
		Progress: contracts.BenchmarkProgress{
			Phase:      "queued",
			TotalSteps: totalSteps,
			Message:    "Waiting to start…",
		},
		Samples:   []contracts.BenchmarkSample{},
		Summaries: []contracts.BenchmarkModelSummary{},
		Winners:   map[string]string{},
		CreatedAt: time.Now().UTC(),
	}

	ctx, cancel := context.WithCancel(parent)
	r.mu.Lock()
	r.jobs[job.ID] = job
	r.canc[job.ID] = cancel
	r.mu.Unlock()

	started := cloneJob(job)
	go r.execute(ctx, job, workloads)
	return started, nil
}

// Get returns a job snapshot.
func (r *Runner) Get(id string) (*contracts.BenchmarkJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	job, ok := r.jobs[id]
	if !ok {
		return nil, fmt.Errorf("benchmark %q not found", id)
	}
	return cloneJob(job), nil
}

// List returns recent jobs newest first.
func (r *Runner) List() []contracts.BenchmarkJob {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]contracts.BenchmarkJob, 0, len(r.jobs))
	for _, j := range r.jobs {
		out = append(out, *cloneJob(j))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Measuring reports whether a benchmark is measuring modelID now. Its
// requests go straight to the runtime, so nothing else sees the model in use.
func (r *Runner) Measuring(modelID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.Status == contracts.BenchmarkRunning && j.Progress.CurrentModel == modelID {
			return true
		}
	}
	return false
}

// Cancel requests cancellation of a running job.
func (r *Runner) Cancel(id string) error {
	r.mu.Lock()
	cancel, ok := r.canc[id]
	job := r.jobs[id]
	r.mu.Unlock()
	if !ok || job == nil {
		return fmt.Errorf("benchmark %q not found", id)
	}
	cancel()
	return nil
}

func (r *Runner) execute(ctx context.Context, job *contracts.BenchmarkJob, workloads []contracts.BenchmarkWorkload) {
	now := time.Now().UTC()
	r.patch(job.ID, func(j *contracts.BenchmarkJob) {
		j.Status = contracts.BenchmarkRunning
		j.StartedAt = &now
		j.Progress.Phase = "running"
		j.Progress.Message = "Starting benchmark…"
	})

	defer func() {
		r.mu.Lock()
		delete(r.canc, job.ID)
		r.mu.Unlock()
	}()

	for _, modelID := range job.Request.ModelIDs {
		if ctx.Err() != nil {
			r.failOrCancel(job.ID, ctx.Err())
			return
		}
		if err := r.benchmarkModel(ctx, job, modelID, workloads); err != nil {
			if ctx.Err() != nil {
				r.failOrCancel(job.ID, ctx.Err())
				return
			}
			r.patch(job.ID, func(j *contracts.BenchmarkJob) {
				j.Status = contracts.BenchmarkFailed
				j.Error = err.Error()
				j.Progress.Phase = "failed"
				j.Progress.Message = err.Error()
				done := time.Now().UTC()
				j.CompletedAt = &done
			})
			return
		}
	}

	r.patch(job.ID, func(j *contracts.BenchmarkJob) {
		j.Summaries = summarize(j.Samples)
		j.Winners = pickWinners(j.Summaries)
		j.Status = contracts.BenchmarkCompleted
		j.Progress.Phase = "completed"
		j.Progress.Percent = 100
		j.Progress.Message = "Benchmark complete"
		j.Progress.CompletedSteps = j.Progress.TotalSteps
		done := time.Now().UTC()
		j.CompletedAt = &done
	})
	if r.Done != nil {
		if done, err := r.Get(job.ID); err == nil {
			r.Done(*done)
		}
	}
}

func (r *Runner) benchmarkModel(
	ctx context.Context,
	job *contracts.BenchmarkJob,
	modelID string,
	workloads []contracts.BenchmarkWorkload,
) error {
	turn, err := r.admit(ctx, job.ID, modelID)
	if err != nil {
		return err
	}
	// A sweep may give its turn up for a chat, and take another.
	defer func() { turn.end() }()
	r.patch(job.ID, func(j *contracts.BenchmarkJob) {
		j.Progress.CurrentModel = modelID
		j.Progress.Phase = "loading"
		j.Progress.Message = "Loading " + modelID
	})

	path, err := r.ModelPath(ctx, modelID)
	if err != nil {
		return fmt.Errorf("model %q: %w", modelID, err)
	}

	if len(workloads) > 0 {
		if err := r.runWorkloads(ctx, job, modelID, path, workloads); err != nil {
			return err
		}
	}
	if job.Request.Sweep != nil {
		if err := r.sweepModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Session != nil {
		if err := r.sessionModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Guessing {
		if err := r.guessingModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Offload {
		if err := r.offloadModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Extras {
		if err := r.extrasModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Answers {
		if err := r.answersModel(ctx, job, modelID, path, &turn); err != nil {
			return err
		}
	}
	if job.Request.Together {
		return r.computersModel(ctx, job, modelID, path, &turn)
	}
	return nil
}

// admit waits for a benchmark's turn on this computer.
func (r *Runner) admit(ctx context.Context, jobID, modelID string) (Turn, error) {
	if r.Admit == nil {
		return Turn{}, nil
	}
	return r.Admit(ctx, func(reason string) { r.say(jobID, modelID, "waiting", reason) })
}

// runWorkloads measures a model's answers to each workload, one at a time.
func (r *Runner) runWorkloads(
	ctx context.Context,
	job *contracts.BenchmarkJob,
	modelID, path string,
	workloads []contracts.BenchmarkWorkload,
) error {
	// Free VRAM/RAM between models for fairer comparisons.
	r.stopOthers(ctx, modelID)

	loadStart := time.Now()
	running, err := r.StartModel(ctx, modelID, path)
	if err != nil {
		return fmt.Errorf("start %q: %w", modelID, err)
	}
	loadMs := time.Since(loadStart).Seconds() * 1000
	// Every sample says where the model ran (#317).
	backend, device := "", ""
	if acc := running.Acceleration; acc != nil {
		backend, device = acc.Backend, strings.Join(acc.Devices, ", ")
	}
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)

	for _, workload := range workloads {
		for _, prompt := range workload.Prompts {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.patch(job.ID, func(j *contracts.BenchmarkJob) {
				j.Progress.CurrentWorkload = workload.ID
				j.Progress.CurrentPrompt = prompt.ID
				j.Progress.Phase = "warmup"
				j.Progress.Message = fmt.Sprintf("Warm-up %s / %s", modelID, prompt.Label)
			})
			warmup, err := r.runOnce(ctx, running.Endpoint, modelID, workload.ID, prompt.ID, 0, true, loadMs)
			if err != nil {
				warmup.Error = err.Error()
			}
			warmup.Backend, warmup.Device, warmup.Fingerprint, warmup.MemoryBytes = backend, device, fingerprint, running.MemoryBytes()
			r.appendSample(job.ID, warmup)

			for i := 1; i <= job.Request.Runs; i++ {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.patch(job.ID, func(j *contracts.BenchmarkJob) {
					j.Progress.Phase = "measuring"
					j.Progress.Message = fmt.Sprintf("Measuring %s / %s (run %d/%d)", modelID, prompt.Label, i, job.Request.Runs)
				})
				sample, err := r.runOnce(ctx, running.Endpoint, modelID, workload.ID, prompt.ID, i, false, loadMs)
				if err != nil {
					sample.Error = err.Error()
				}
				sample.Backend, sample.Device, sample.Fingerprint, sample.MemoryBytes = backend, device, fingerprint, running.MemoryBytes()
				r.appendSample(job.ID, sample)
			}
		}
	}
	return nil
}

func (r *Runner) runOnce(
	ctx context.Context,
	endpoint, modelID, workloadID, promptID string,
	runIndex int,
	warmup bool,
	loadMs float64,
) (contracts.BenchmarkSample, error) {
	sample := contracts.BenchmarkSample{
		ModelID:    modelID,
		WorkloadID: workloadID,
		PromptID:   promptID,
		RunIndex:   runIndex,
		Warmup:     warmup,
		LoadMs:     loadMs,
	}
	w, ok := WorkloadByID(workloadID)
	if !ok {
		return sample, fmt.Errorf("workload missing")
	}
	var text string
	for _, p := range w.Prompts {
		if p.ID == promptID {
			text = p.Text
			break
		}
	}
	if text == "" {
		return sample, fmt.Errorf("prompt missing")
	}
	// A prompt the model has just read comes from its cache in no time, which
	// is the very thing this workload is there to measure.
	if IsLongPrompt(workloadID) {
		text = fmt.Sprintf("Log %d of %s.\n", runIndex, time.Now().Format(time.RFC3339Nano)) + text
	}

	ch, err := r.Chat(ctx, pluginapi.ChatRequest{
		ModelEndpoint: endpoint,
		Messages:      []pluginapi.ChatMessage{{Role: "user", Content: text}},
		Stream:        true,
		MaxTokens:     192,
		Temperature:   0.2,
	})
	if err != nil {
		return sample, err
	}
	var metrics *pluginapi.GenerationMetrics
	for chunk := range ch {
		if chunk.Error != "" {
			return sample, fmt.Errorf("%s", chunk.Error)
		}
		if chunk.Metrics != nil {
			metrics = chunk.Metrics
		}
	}
	if metrics != nil {
		sample.TTFTMs = metrics.TTFTMs
		sample.PromptMs = metrics.PromptMs
		sample.EvalMs = metrics.EvalMs
		sample.TotalMs = metrics.TotalMs
		sample.PromptTokPerSec = metrics.PromptTokPerSec
		sample.EvalTokPerSec = metrics.EvalTokPerSec
		sample.PromptTokens = metrics.PromptTokens
		sample.CompletionTokens = metrics.CompletionTokens
		sample.DraftTokens, sample.DraftAccepted = metrics.DraftTokens, metrics.DraftAccepted
	}
	return sample, nil
}

func (r *Runner) appendSample(jobID string, sample contracts.BenchmarkSample) {
	if r.Measured != nil && !sample.Warmup && sample.Error == "" {
		r.Measured(sample)
	}
	r.patch(jobID, func(j *contracts.BenchmarkJob) {
		j.Samples = append(j.Samples, sample)
		j.Summaries = summarize(j.Samples)
		j.Winners = pickWinners(j.Summaries)
		advance(j, 1)
	})
}

func (r *Runner) failOrCancel(jobID string, err error) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) {
		done := time.Now().UTC()
		j.CompletedAt = &done
		j.Summaries = summarize(j.Samples)
		j.Winners = pickWinners(j.Summaries)
		if err == context.Canceled {
			j.Status = contracts.BenchmarkCancelled
			j.Progress.Phase = "cancelled"
			j.Progress.Message = "Cancelled"
			return
		}
		j.Status = contracts.BenchmarkFailed
		j.Error = err.Error()
		j.Progress.Phase = "failed"
		j.Progress.Message = err.Error()
	})
}

func (r *Runner) patch(id string, fn func(*contracts.BenchmarkJob)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if job, ok := r.jobs[id]; ok {
		fn(job)
	}
}

func cloneJob(j *contracts.BenchmarkJob) *contracts.BenchmarkJob {
	cp := *j
	cp.Samples = append([]contracts.BenchmarkSample(nil), j.Samples...)
	cp.Summaries = append([]contracts.BenchmarkModelSummary(nil), j.Summaries...)
	cp.Winners = map[string]string{}
	for k, v := range j.Winners {
		cp.Winners[k] = v
	}
	cp.Points = slices.Clone(j.Points)
	cp.Turns = slices.Clone(j.Turns)
	cp.Guesses = slices.Clone(j.Guesses)
	cp.Offloads = slices.Clone(j.Offloads)
	cp.Extras = slices.Clone(j.Extras)
	cp.Together = slices.Clone(j.Together)
	cp.Fingerprints = maps.Clone(j.Fingerprints)
	cp.Request.ModelIDs = append([]string(nil), j.Request.ModelIDs...)
	cp.Request.WorkloadIDs = append([]string(nil), j.Request.WorkloadIDs...)
	if j.StartedAt != nil {
		t := *j.StartedAt
		cp.StartedAt = &t
	}
	if j.CompletedAt != nil {
		t := *j.CompletedAt
		cp.CompletedAt = &t
	}
	return &cp
}

func summarize(samples []contracts.BenchmarkSample) []contracts.BenchmarkModelSummary {
	type key struct{ model, workload string }
	type agg struct {
		n                         int
		ttft, prompt, eval, total float64
		pTps, eTps, load          float64
		memory                    uint64
	}
	acc := map[key]*agg{}
	for _, s := range samples {
		if s.Warmup || s.Error != "" {
			continue
		}
		k := key{s.ModelID, s.WorkloadID}
		a := acc[k]
		if a == nil {
			a = &agg{}
			acc[k] = a
		}
		a.n++
		a.ttft += s.TTFTMs
		a.prompt += s.PromptMs
		a.eval += s.EvalMs
		a.total += s.TotalMs
		a.pTps += s.PromptTokPerSec
		a.eTps += s.EvalTokPerSec
		a.memory = max(a.memory, s.MemoryBytes)
		if s.LoadMs > a.load {
			a.load = s.LoadMs
		}
	}
	out := make([]contracts.BenchmarkModelSummary, 0, len(acc))
	for k, a := range acc {
		if a.n == 0 {
			continue
		}
		n := float64(a.n)
		avgEval := a.eTps / n
		avgTtft := a.ttft / n
		// Prefer high decode speed; lightly penalize slow first token.
		score := avgEval
		if avgTtft > 0 {
			score = avgEval - (avgTtft / 5000)
		}
		out = append(out, contracts.BenchmarkModelSummary{
			ModelID:            k.model,
			WorkloadID:         k.workload,
			Samples:            a.n,
			AvgTTFTMs:          avgTtft,
			AvgPromptMs:        a.prompt / n,
			AvgEvalMs:          a.eval / n,
			AvgTotalMs:         a.total / n,
			AvgPromptTokPerSec: a.pTps / n,
			AvgEvalTokPerSec:   avgEval,
			LoadMs:             a.load,
			MemoryBytes:        a.memory,
			WinnerScore:        score,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkloadID != out[j].WorkloadID {
			return out[i].WorkloadID < out[j].WorkloadID
		}
		return out[i].WinnerScore > out[j].WinnerScore
	})
	return out
}

func pickWinners(summaries []contracts.BenchmarkModelSummary) map[string]string {
	winners := map[string]string{}
	best := map[string]float64{}
	for _, s := range summaries {
		if cur, ok := best[s.WorkloadID]; !ok || s.WinnerScore > cur {
			best[s.WorkloadID] = s.WinnerScore
			winners[s.WorkloadID] = s.ModelID
		}
	}
	return winners
}
